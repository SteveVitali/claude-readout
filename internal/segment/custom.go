package segment

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SteveVitali/claude-readout/internal/cache"
)

// A `custom` segment is §8's hackability contract: the thing that replaces
// "edit the script". It shells out, which on a hot path invoked on every UI
// event is a loaded gun, so it is sandboxed by exactly the two mechanisms §8
// names — a hard timeout and a cache — and by two this file adds:
//
//   - **Bounded output.** At most maxOutput bytes are read. A command that
//     prints a megabyte cannot make the renderer allocate one.
//   - **Sanitised output.** Escape sequences and control characters are
//     stripped, and only the first line survives. The fitter measures width
//     from uncoloured text (§13.1) and the line must never wrap (§5.1); a
//     command that emitted its own colour, a tab or a newline would break
//     both.
//
// The no-network promise (§4) is about what this program does on its own
// account. A custom segment runs exactly what the user's own config told it to
// run; if that command talks to the network, that is the user's decision, made
// in their own file, and not something the renderer does behind their back.
//
// The runner is injected through Sources rather than reached for directly, so
// that everything else in this package stays pure: the golden corpus, the
// property sweep and the benchmarks all build segments with no Commands at
// all, and a `custom` row then renders nothing instead of shelling out inside
// a test.

// Commands runs a custom segment's command. Sources carries one; nil means
// custom segments render nothing.
type Commands interface {
	Run(spec Spec) Result
}

// Result is one run of a custom command — the text for the line, plus what it
// cost. The cost is recorded because §8 promises `doctor` reports any custom
// segment that exceeds its budget, and doctor cannot re-run the command to
// find out: it reads the same cache entry the renderer wrote.
type Result struct {
	// Text is the sanitised first line of stdout. Empty means the segment
	// renders nothing, which is also what a failure looks like.
	Text string `json:"text,omitempty"`
	// Millis is how long the command took, in milliseconds.
	Millis int64 `json:"ms"`
	// TimedOut records that the command was killed at its timeout_ms.
	TimedOut bool `json:"timed_out,omitempty"`
	// Err is the first line of stderr, or the failure to start, kept so
	// doctor can say *why* a segment is blank. It never reaches the line.
	Err string `json:"err,omitempty"`
}

// DecodeResult reads a cached run back.
//
// It is exported for `doctor`, which reports what each custom segment cost
// without re-running it: §8 promises the report, and a diagnostic that shelled
// out to the user's own commands to produce it would be measuring a run it had
// caused rather than the runs the status line actually makes.
func DecodeResult(data []byte) (Result, bool) {
	var r Result
	if json.Unmarshal(data, &r) != nil {
		return Result{}, false
	}
	return r, true
}

// Budget limits. maxOutput bounds what a command can make us read; maxErr
// bounds what we keep to explain a failure.
const (
	maxOutput = 4096
	maxErr    = 256
)

// killGrace is how long Wait is given after the kill signal before the pipes
// are closed regardless. A grandchild that inherited stdout can hold it open
// after its parent dies; without this the read outlives the timeout it was
// supposed to enforce.
const killGrace = 100 * time.Millisecond

// Runner runs custom commands, through a cache.
//
// The zero Runner works and is uncached, which is what a test wants; `render`
// builds one with a cache.
type Runner struct {
	// Cache is where results are kept, for cache_ttl_s.
	Cache *cache.Store
	// Exec runs one command line with a hard deadline. nil means the real
	// shell. Injected so the timeout and cache behaviour can be tested without
	// depending on what a shell happens to do.
	Exec func(command string, timeout time.Duration) Result
}

// Run returns the segment text for spec, from the cache when it is fresh and
// by running the command otherwise.
//
// A failed or timed-out run is cached like any other, and deliberately: a
// command that always times out would otherwise cost its full timeout_ms on
// every single render, which is precisely the stall the sandbox exists to
// prevent. `doctor` is where that shows up as a diagnosis.
func (r Runner) Run(spec Spec) Result {
	if spec.Command == "" {
		return Result{}
	}
	key := CustomCacheKey(spec.Command)
	ttl := time.Duration(spec.CacheTTLS) * time.Second
	if data, ok := r.Cache.Get(key, ttl); ok {
		var res Result
		if json.Unmarshal(data, &res) == nil {
			return res
		}
		// A corrupt entry is a miss, and one that is about to be overwritten.
	}

	timeout := time.Duration(spec.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = DefaultTimeoutMS * time.Millisecond
	}
	run := r.Exec
	if run == nil {
		run = runCommand
	}
	res := run(spec.Command, timeout)

	if data, err := json.Marshal(res); err == nil {
		_ = r.Cache.Put(key, data)
	}
	return res
}

// CustomCacheKey names the cache entry for a command. The command is hashed
// rather than spelled out: it is arbitrary user text, and a hash keeps the key
// one bounded, harmless token. Two segments running the same command share the
// entry, which is the right answer — it is the same question.
func CustomCacheKey(command string) string {
	sum := sha256.Sum256([]byte(command))
	return cache.Key("custom", hex.EncodeToString(sum[:8]))
}

// runCommand is the real executor: the command line, through the platform's
// shell, hard-killed at the deadline.
//
// The shell is deliberate. §8's own example is
// `tmux display-message -p '#S'` — quoting, and therefore a shell, is part of
// the contract. The command comes from the user's own config file, which they
// already own; there is no privilege boundary here to cross.
func runCommand(command string, timeout time.Duration) Result {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := shellCommand(ctx, command)
	// Killing the child alone is not enough: `sh -c 'thing & wait'` leaves the
	// grandchild running with our stdout in its hands. The whole process group
	// goes.
	cmd.Cancel = func() error { return killGroup(cmd) }
	cmd.WaitDelay = killGrace

	var out, errOut bytes.Buffer
	cmd.Stdout = &limitWriter{W: &out, N: maxOutput}
	cmd.Stderr = &limitWriter{W: &errOut, N: maxErr}
	cmd.Stdin = nil // a custom segment has no input; do not inherit ours

	err := cmd.Run()
	res := Result{Millis: time.Since(start).Milliseconds()}
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		// Whatever it managed to print before the kill is not a complete
		// answer, and a half-written line is worse than none.
		res.TimedOut = true
		res.Err = "timed out"
	case err != nil:
		res.Err = firstLine(errOut.String())
		if res.Err == "" {
			res.Err = err.Error()
		}
	default:
		res.Text = sanitise(out.String())
	}
	return res
}

// sanitise turns whatever a command printed into something that can safely sit
// on a line whose width is measured in columns: the first line only, escape
// sequences removed, control characters folded to spaces, runs of whitespace
// collapsed, and the whole thing trimmed.
func sanitise(s string) string {
	s = firstLine(s)
	s = stripEscapes(s)

	var b strings.Builder
	b.Grow(len(s))
	space := false
	for _, r := range s {
		switch {
		case r == utf8.RuneError, r < 0x20, r == 0x7f:
			// Control characters have no width the fitter could account for.
			r = ' '
			fallthrough
		case r == ' ':
			if !space && b.Len() > 0 {
				b.WriteRune(' ')
			}
			space = true
		default:
			b.WriteRune(r)
			space = false
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// stripEscapes removes ANSI escape sequences. A custom segment may not paint
// itself: the painter is the only stage that emits ANSI (§5.2), and colour a
// segment adds behind the fitter's back is width the fitter never counted.
func stripEscapes(s string) string {
	if !strings.ContainsRune(s, 0x1b) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			b.WriteByte(s[i])
			i++
			continue
		}
		i++
		if i < len(s) && (s[i] == '[' || s[i] == ']') {
			// CSI and OSC: run to the first terminator.
			opener := s[i]
			i++
			for i < len(s) {
				c := s[i]
				i++
				if opener == '[' && c >= 0x40 && c <= 0x7e {
					break
				}
				if opener == ']' && (c == 0x07 || c == 0x1b) {
					break
				}
			}
			continue
		}
		// A bare escape, or a two-character sequence: drop the next byte too.
		if i < len(s) {
			i++
		}
	}
	return b.String()
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// limitWriter caps what a command can make us hold in memory. Past the cap the
// bytes are read and dropped, so the command still runs to completion rather
// than dying on a broken pipe — a status line is not a reason to break
// someone's script.
type limitWriter struct {
	W io.Writer
	N int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.N > 0 {
		n := min(l.N, len(p))
		if _, err := l.W.Write(p[:n]); err != nil {
			return 0, err
		}
		l.N -= n
	}
	return len(p), nil
}

// buildCustom is §8's escape hatch: whatever the built-ins do not cover.
//
// It renders nothing at all unless a runner was supplied, which is what keeps
// every pure consumer of this package — the corpus, the property sweep, the
// benchmarks — from shelling out.
func buildCustom(s Sources, st Style, spec Spec) []Seg {
	if s.Commands == nil || spec.Command == "" {
		return nil
	}
	text := s.Commands.Run(spec).Text
	if text == "" {
		// A command that printed nothing, failed, or ran out of time costs its
		// segment and nothing else. Never fail loudly (§5.1).
		return nil
	}
	// Keyed by the command, because the fitter keys segments by name and two
	// custom rows must not collide. The group follows the key so that two
	// custom segments are spaced as two groups, which is what they are.
	key := "custom:" + shortHash(spec.Command)
	return []Seg{{
		Key: key, Kind: KindCustom, Text: st.secondary(text), Plain: text,
		Rank: spec.Rank, Zone: zoneOf(spec, ZoneRight), Group: key,
	}}
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:4])
}
