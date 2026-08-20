package segment

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
)

// customSpec is a custom row with a deliberately generous timeout: every test
// below except the timeout ones is about what a command *produces*, and 50 ms
// is a budget a loaded CI box can miss just spawning a shell. The tests that
// are about the timeout set their own.
func customSpec(command string) Spec {
	s := DefaultSpecFor(KindCustom, "")
	s.Command = command
	s.TimeoutMS = 10_000
	return s
}

func requireShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("these fixtures are POSIX shell")
	}
}

// The headline sandbox guarantee: a command that does not come back is killed
// at its timeout, and the renderer is not still waiting for it.
func TestCommandIsHardKilledAtItsTimeout(t *testing.T) {
	requireShell(t)
	spec := customSpec("sleep 5")
	spec.TimeoutMS = 50

	start := time.Now()
	res := Runner{}.Run(spec)
	elapsed := time.Since(start)

	if !res.TimedOut {
		t.Errorf("Result = %+v, want TimedOut", res)
	}
	if res.Text != "" {
		t.Errorf("Text = %q; a killed command contributes nothing", res.Text)
	}
	// Generous: the assertion is "at its timeout, not at the command's".
	if elapsed > 2*time.Second {
		t.Errorf("Run took %v for a 50 ms timeout", elapsed)
	}
}

// Killing the shell is not enough. A command that backgrounds work leaves a
// grandchild holding our stdout; the whole process group has to go, or the
// timeout is advisory.
func TestTimeoutKillsBackgroundedChildren(t *testing.T) {
	requireShell(t)
	if testing.Short() {
		t.Skip("waits for a process that should never write")
	}
	marker := filepath.Join(t.TempDir(), "late.txt")
	spec := customSpec(fmt.Sprintf("(sleep 1; echo late > %q) & wait", marker))
	spec.TimeoutMS = 50

	if res := (Runner{}).Run(spec); !res.TimedOut {
		t.Fatalf("Result = %+v, want TimedOut", res)
	}
	time.Sleep(1500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Error("a backgrounded child outlived the timeout and wrote after the kill")
	}
}

// runCounter is a command that records every run, so "did it run again?" is a
// question the test can actually answer.
func runCounter(t *testing.T) (command, log string) {
	t.Helper()
	log = filepath.Join(t.TempDir(), "runs")
	return fmt.Sprintf("echo run >> %q; echo hello", log), log
}

func runsIn(t *testing.T, log string) int {
	t.Helper()
	b, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(b), "run\n")
}

// cache_ttl_s is the other half of the sandbox: inside it, the command does
// not run at all.
func TestCacheHitDoesNotRerunTheCommand(t *testing.T) {
	requireShell(t)
	command, log := runCounter(t)
	spec := customSpec(command)
	spec.CacheTTLS = 60
	r := Runner{Cache: cache.NewDir(t.TempDir())}

	first := r.Run(spec)
	second := r.Run(spec)

	if first.Text != "hello" || second.Text != "hello" {
		t.Fatalf("Text = %q then %q, want hello", first.Text, second.Text)
	}
	if n := runsIn(t, log); n != 1 {
		t.Errorf("the command ran %d times; cache_ttl_s = 60 means once", n)
	}
}

// cache_ttl_s = 0 is a legitimate choice — a command whose answer is different
// every second — and it means "run it every time".
func TestZeroTTLAlwaysRuns(t *testing.T) {
	requireShell(t)
	command, log := runCounter(t)
	spec := customSpec(command)
	spec.CacheTTLS = 0
	r := Runner{Cache: cache.NewDir(t.TempDir())}

	r.Run(spec)
	r.Run(spec)
	if n := runsIn(t, log); n != 2 {
		t.Errorf("the command ran %d times; cache_ttl_s = 0 means every time", n)
	}
}

// A command that always times out must not cost its full timeout on every
// render — that is the stall the sandbox exists to prevent — so the failure is
// cached like any other answer.
func TestTimeoutIsCached(t *testing.T) {
	requireShell(t)
	spec := customSpec("sleep 5")
	spec.TimeoutMS = 50
	spec.CacheTTLS = 60
	r := Runner{Cache: cache.NewDir(t.TempDir())}

	r.Run(spec)
	start := time.Now()
	res := r.Run(spec)
	if elapsed := time.Since(start); elapsed > 20*time.Millisecond {
		t.Errorf("the second run took %v; the timeout should have been cached", elapsed)
	}
	if !res.TimedOut {
		t.Errorf("Result = %+v, want the cached TimedOut", res)
	}
}

// What doctor reads. §8 promises it reports any custom segment that exceeds
// its budget, and it cannot re-run the command to find out.
func TestCacheEntryRecordsWhatItCost(t *testing.T) {
	requireShell(t)
	spec := customSpec("sleep 5")
	spec.TimeoutMS = 50
	spec.CacheTTLS = 60
	store := cache.NewDir(t.TempDir())

	(Runner{Cache: store}).Run(spec)

	data, ok := store.Get(CustomCacheKey(spec.Command), time.Minute)
	if !ok {
		t.Fatal("nothing was cached")
	}
	entry := string(data)
	if !strings.Contains(entry, `"timed_out":true`) || !strings.Contains(entry, `"err":"timed out"`) {
		t.Errorf("cache entry = %s; doctor cannot diagnose from that", entry)
	}
	if !strings.Contains(entry, `"ms":`) {
		t.Errorf("cache entry = %s; want the duration", entry)
	}
}

// A command that fails costs its segment and nothing else, and says why for
// doctor's benefit.
func TestFailingCommandRendersNothing(t *testing.T) {
	requireShell(t)
	for _, tc := range []struct {
		name    string
		command string
		wantErr string
	}{
		{"non-zero exit", "echo out; echo boom >&2; exit 3", "boom"},
		{"no such command", "definitely-not-a-command-9d3f", "not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := Runner{}.Run(customSpec(tc.command))
			if res.Text != "" {
				t.Errorf("Text = %q; a failed command contributes nothing", res.Text)
			}
			if !strings.Contains(res.Err, tc.wantErr) {
				t.Errorf("Err = %q, want something containing %q", res.Err, tc.wantErr)
			}
		})
	}
}

// The fitter measures width from uncoloured text and the line must never wrap,
// so whatever a command prints is reduced to one plain line.
func TestOutputIsSanitised(t *testing.T) {
	requireShell(t)
	for _, tc := range []struct {
		name    string
		command string
		want    string
	}{
		{"plain", `echo session-1`, "session-1"},
		{"only the first line", "printf 'one\\ntwo\\n'", "one"},
		{"trailing whitespace", "printf '  spaced   \\n'", "spaced"},
		{"tabs become spaces", "printf 'a\\tb\\n'", "a b"},
		{"runs of space collapse", "printf 'a     b\\n'", "a b"},
		{"colour is stripped", "printf '\\033[31mred\\033[0m\\n'", "red"},
		{"an OSC sequence is stripped", "printf '\\033]0;title\\007ok\\n'", "ok"},
		{"a bare escape is stripped", "printf '\\033Xok\\n'", "ok"},
		{"carriage returns end the line", "printf 'first\\rsecond\\n'", "first"},
		{"nothing at all", "true", ""},
		{"unicode survives", "printf '◆ ok\\n'", "◆ ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := (Runner{}).Run(customSpec(tc.command)).Text; got != tc.want {
				t.Errorf("Text = %q, want %q", got, tc.want)
			}
		})
	}
}

// A command that prints a megabyte cannot make the renderer hold one.
func TestOutputIsBounded(t *testing.T) {
	requireShell(t)
	res := Runner{}.Run(customSpec(`head -c 200000 /dev/zero | tr '\0' 'x'`))
	if len(res.Text) > maxOutput {
		t.Errorf("kept %d bytes of output; the cap is %d", len(res.Text), maxOutput)
	}
	if len(res.Text) == 0 {
		t.Error("kept nothing at all; the cap should truncate, not discard")
	}
}

// The segment itself: what the fitter sees.
func TestBuildCustomSegment(t *testing.T) {
	spec := customSpec("whatever")
	spec.Rank = RankCustom
	s := richSources()
	s.Commands = fixedCommands{"session-1"}

	segs := Build(s, plainStyle(), []Spec{spec})
	if len(segs) != 1 {
		t.Fatalf("got %d segments, want 1", len(segs))
	}
	got := segs[0]
	if got.Plain != "session-1" || got.Text != "session-1" {
		t.Errorf("segment = %+v, want the command's output", got)
	}
	if got.Kind != KindCustom || got.Zone != ZoneRight || got.Rank != RankCustom {
		t.Errorf("segment = %+v, want a right-zone custom segment at rank 95", got)
	}
	if got.Cost() != len("session-1") {
		t.Errorf("Cost = %d, want %d", got.Cost(), len("session-1"))
	}
}

// The fitter keys segments by name, so two custom rows must not collide.
func TestTwoCustomSegmentsGetDistinctKeys(t *testing.T) {
	s := richSources()
	s.Commands = echoCommands{}

	segs := Build(s, plainStyle(), []Spec{customSpec("one"), customSpec("two")})
	if len(segs) != 2 {
		t.Fatalf("got %d segments, want 2", len(segs))
	}
	if segs[0].Key == segs[1].Key {
		t.Errorf("both custom segments are keyed %q", segs[0].Key)
	}
	if segs[0].Group == segs[1].Group {
		t.Errorf("both custom segments are grouped %q; they are two groups", segs[0].Group)
	}
}

// Without a runner the package shells out to nothing at all. That is what the
// corpus, the property sweep and the benchmarks run with.
func TestCustomIsInertWithoutARunner(t *testing.T) {
	s := richSources()
	s.Commands = nil
	if segs := Build(s, plainStyle(), []Spec{customSpec("echo hello")}); segs != nil {
		t.Errorf("got %+v, want nothing without a runner", segs)
	}
}

// Empty output is not an empty segment: it is no segment.
func TestEmptyOutputRendersNothing(t *testing.T) {
	s := richSources()
	s.Commands = fixedCommands{""}
	if segs := Build(s, plainStyle(), []Spec{customSpec("true")}); segs != nil {
		t.Errorf("got %+v, want nothing", segs)
	}
}

// A row with no command is a config error, reported by `config validate`;
// render neither runs anything nor draws anything.
func TestNoCommandRunsNothing(t *testing.T) {
	s := richSources()
	counted := &countingCommands{}
	s.Commands = counted
	spec := DefaultSpecFor(KindCustom, "")
	if segs := Build(s, plainStyle(), []Spec{spec}); segs != nil {
		t.Errorf("got %+v, want nothing", segs)
	}
	if counted.n != 0 {
		t.Errorf("the runner was called %d times for a row with no command", counted.n)
	}
	if res := (Runner{}).Run(spec); res != (Result{}) {
		t.Errorf("Run with no command = %+v, want the zero result", res)
	}
}

type fixedCommands struct{ text string }

func (f fixedCommands) Run(Spec) Result { return Result{Text: f.text} }

type echoCommands struct{}

func (echoCommands) Run(s Spec) Result { return Result{Text: s.Command} }

type countingCommands struct{ n int }

func (c *countingCommands) Run(Spec) Result { c.n++; return Result{} }
