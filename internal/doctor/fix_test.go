package doctor_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/doctor"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// `--fix` writes two kinds of thing and nothing else: a capability pin into
// the user's own config, and the removal of a cached failure. Both live inside
// directories this program owns, and both are things `doctor` measured rather
// than guessed.
//
// The rule these tests exist to hold is the one that makes `--fix` safe to
// suggest: it must be idempotent, it must not lose what the user wrote, and
// `--dry-run` must write nothing at all.

// A machine whose terminal was measured but whose config pins nothing: the
// case `--fix` exists for.
func unpinned() machine {
	return machine{
		name:          "unpinned",
		goos:          "linux",
		home:          "/home/pin",
		env:           map[string]string{"TERM": "xterm-256color"},
		ttyWidth:      142,
		claudeVersion: "2.1.228",
		config:        "# a config the user wrote\n",
	}
}

func TestFixPinsTheMeasuredWidth(t *testing.T) {
	m := unpinned()
	d, _ := m.deps(t)
	report := doctor.Diagnose(d)
	report.Apply(false)

	path := configPath(m)
	after := readFile(t, path)
	if !strings.Contains(after, "width = 142") {
		t.Errorf("the measured width was not pinned:\n%s", after)
	}
	// What the user wrote is still there. A remediation that reformats a
	// hand-written file is worse than the warning it silenced.
	if !strings.Contains(after, "# a config the user wrote") {
		t.Errorf("the user's own file was lost:\n%s", after)
	}
	if backup := readFile(t, path+".bak"); backup != "# a config the user wrote\n" {
		t.Errorf("backup = %q, want the file as it was", backup)
	}
	if !strings.Contains(fixOutcome(report, "terminal.width.pin"), "layout.width = 142") {
		t.Errorf("the report does not say what was written: %q",
			fixOutcome(report, "terminal.width.pin"))
	}
}

// Idempotence, by construction rather than by care: the second run diagnoses a
// machine where the pin is in place, so there is no warning and nothing to
// apply.
func TestFixIsIdempotent(t *testing.T) {
	m := unpinned()
	d, _ := m.deps(t)
	first := doctor.Diagnose(d)
	first.Apply(false)
	after := readFile(t, configPath(m))

	second := doctor.Diagnose(d)
	second.Apply(false)
	if got := readFile(t, configPath(m)); got != after {
		t.Errorf("the second --fix changed the file:\n--- first ---\n%s\n--- second ---\n%s",
			after, got)
	}
	for _, f := range second.Findings() {
		if f.ID == "terminal.width" && f.Status != doctor.OK {
			t.Errorf("width is still %q after being pinned", f.Status)
		}
		if f.Fix != nil && f.Fix.Applied {
			t.Errorf("%s applied a fix on a machine with nothing left to fix", f.ID)
		}
	}
}

// --dry-run says what it would do and writes nothing. It is the flag that
// makes the other one safe to try.
func TestFixDryRunWritesNothing(t *testing.T) {
	m := unpinned()
	d, _ := m.deps(t)
	report := doctor.Diagnose(d)
	before := readFile(t, configPath(m))

	report.Apply(true)

	if got := readFile(t, configPath(m)); got != before {
		t.Errorf("--dry-run wrote to the config:\n%s", got)
	}
	if _, err := os.Stat(configPath(m) + ".bak"); err == nil {
		t.Error("--dry-run wrote a backup")
	}
	outcome := fixOutcome(report, "terminal.width.pin")
	if !strings.HasPrefix(outcome, "would ") || !strings.Contains(outcome, "142") {
		t.Errorf("outcome = %q, want a description of what would happen", outcome)
	}
	for _, f := range report.Findings() {
		if f.Fix != nil && f.Fix.Applied {
			t.Errorf("%s reports a fix as applied after a dry run", f.ID)
		}
	}
}

// A cached failure keeps a segment blank for its whole TTL. Dropping the entry
// is the whole fix, and it stays inside the cache directory.
func TestFixForgetsACachedFailure(t *testing.T) {
	m := machine{
		name: "stuck-segment",
		goos: "linux",
		home: "/home/stuck",
		env:  map[string]string{"TERM": "xterm-256color"},
		config: `[[segment]]
kind = "custom"
command = "false"
timeout_ms = 20
`,
		cached: map[string]segment.Result{"false": {Millis: 20, TimedOut: true}},
	}
	d, store := m.deps(t)
	key := segment.CustomCacheKey("false")
	if _, ok := store.Peek(key); !ok {
		t.Fatal("the cached failure was not seeded")
	}

	report := doctor.Diagnose(d)
	report.Apply(true)
	if _, ok := store.Peek(key); !ok {
		t.Error("--dry-run removed the cache entry")
	}

	report.Apply(false)
	if _, ok := store.Peek(key); ok {
		t.Error("the cached failure survived --fix")
	}
}

// A config this program cannot parse is a config it will not write to. The
// edited text goes back through the real loader before anything is written,
// so a bad edit costs the user their warning and not their file.
func TestFixRefusesToWriteAnUnparseableConfig(t *testing.T) {
	m := unpinned()
	m.config = "[layout\nthis is not toml\n"
	d, _ := m.deps(t)
	before := readFile(t, configPath(m))

	report := doctor.Diagnose(d)
	report.Apply(false)

	if got := readFile(t, configPath(m)); got != before {
		t.Errorf("wrote to a file it could not parse:\n%s", got)
	}
	if outcome := fixOutcome(report, "terminal.width.pin"); !strings.HasPrefix(outcome, "not applied") {
		t.Errorf("outcome = %q, want a refusal", outcome)
	}
}

// Writing into a table that already exists puts the key inside it rather than
// declaring the table twice, which TOML rejects outright.
func TestFixPinsIntoAnExistingTable(t *testing.T) {
	m := unpinned()
	m.config = "[layout]\nzone_divider = false\n\n[[segment]]\nkind = \"model\"\n"
	d, _ := m.deps(t)
	report := doctor.Diagnose(d)
	report.Apply(false)

	after := readFile(t, configPath(m))
	if strings.Count(after, "[layout]") != 1 {
		t.Errorf("the table was declared twice:\n%s", after)
	}
	if !strings.Contains(after, "zone_divider = false") || !strings.Contains(after, "width = 142") {
		t.Errorf("both keys should be in one table:\n%s", after)
	}
	// And the segment row below it is untouched, which is what proves the
	// insertion knew where the table ended.
	if !strings.Contains(after, "[[segment]]\nkind = \"model\"") {
		t.Errorf("the segment row was disturbed:\n%s", after)
	}
}

// A fix that this program will not perform still carries the exact edit, so a
// user can make it themselves. §7.1 requires precisely this for a backslash
// path — and Claude Code's settings.json is a file `doctor` reads and never
// writes.
func TestManualFixesAreNeverApplied(t *testing.T) {
	for _, m := range machines() {
		m := m
		t.Run(m.name, func(t *testing.T) {
			report := diagnose(t, &m)
			report.Apply(false)
			for _, f := range report.Findings() {
				fix := f.Fix
				if fix == nil || fix.Automatic {
					continue
				}
				if fix.Applied {
					t.Errorf("%s applied a manual fix", f.ID)
				}
				if fix.Outcome != "" {
					t.Errorf("%s is manual but reports an outcome %q", f.ID, fix.Outcome)
				}
			}
		})
	}
}

func configPath(m machine) string {
	return filepath.Join(m.home, ".config", "claude-readout", "config.toml")
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func fixOutcome(r doctor.Report, id string) string {
	for _, f := range r.Findings() {
		if f.Fix != nil && f.Fix.ID == id {
			return f.Fix.Outcome
		}
	}
	return ""
}
