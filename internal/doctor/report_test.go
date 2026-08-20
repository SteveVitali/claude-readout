package doctor_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/corpus"
	"github.com/SteveVitali/claude-readout/internal/doctor"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

var update = flag.Bool("update", false, "regenerate testdata/golden/doctor")

// The four machines the report is pinned against.
//
// They are chosen so that between them every finding this package can produce
// is produced at least once — the healthy install, §7.2's multiplexer, §7.1's
// Git Bash trap, and a config with real problems in it. A report is prose, and
// prose regresses silently; a golden is the only thing that notices when a
// sentence stops matching the machine it describes.
func machines() []machine {
	return []machine{{
		// Everything as it should be: the F1 terminal, the F2 font, a probe
		// that answers, and a width pinned in config. It is the report §10
		// prints, and the only one here with nothing wrong in it.
		name: "mac-iterm-monaco",
		goos: "darwin",
		home: "/home/mac",
		env: map[string]string{
			"TERM_PROGRAM":         "iTerm.app",
			"TERM_PROGRAM_VERSION": "3.6.5",
			"TERM":                 "xterm-256color",
			"COLORTERM":            "truecolor",
		},
		files: map[string]string{
			"~/Library/Preferences/com.googlecode.iterm2.plist": itermPlist,
			"/System/Library/Fonts/Monaco.ttf":                  monacoFont,
			"~/.claude/settings.json": `{"statusLine":{"type":"command",` +
				`"command":"/opt/bin/claude-readout render","padding":1,"refreshInterval":30}}`,
		},
		dirs:          map[string][]string{"/System/Library/Fonts": {"Monaco.ttf"}},
		probe:         &paint.RGB{R: 0x14, G: 0x19, B: 0x1E},
		ttyWidth:      120,
		claudeVersion: "2.1.228",
		config: `[layout]
width = 120
`,
	}, {
		// §7.2's known-hard case, on a machine where nothing else answers
		// either: no probe, no font, no status line configured yet.
		name: "linux-tmux-unresolved",
		goos: "linux",
		home: "/home/tux",
		env: map[string]string{
			"TERM": "screen-256color",
			"TMUX": "/tmp/tmux-1000/default,3423,0",
		},
	}, {
		// §7.1's trap: a Windows path written with backslashes, which Git Bash
		// eats. Also the TERM-unset case, which is the likeliest live surprise
		// on any platform.
		name: "windows-backslash-path",
		goos: "windows",
		home: "C:/Users/me",
		env:  map[string]string{},
		files: map[string]string{
			"C:/Users/me/.claude/settings.json": `{"statusLine":{"type":"command",` +
				`"command":"C:\\Users\\me\\bin\\claude-readout.exe render","padding":0}}`,
		},
		claudeVersion: "2.1.228",
	}, {
		// A config with real problems in it, a custom segment whose last run
		// timed out, NO_COLOR, and a payload carrying a field this build has
		// never heard of.
		name: "config-problems",
		goos: "linux",
		home: "/home/bare",
		env: map[string]string{
			"TERM":     "xterm-256color",
			"NO_COLOR": "1",
			"COLUMNS":  "80",
		},
		files: map[string]string{
			"~/.claude/settings.json": `{"statusLine":{"type":"command",` +
				`"command":"/opt/bin/claude-readout render","padding":6,"refreshInterval":30}}`,
		},
		claudeVersion: "2.1.228",
		config: `[theme]
palette = "nord"

[layout]
zone_divider = true
mystery = 3

[[segment]]
kind = "model"

[[segment]]
kind = "custom"
command = "tmux display-message -p '#S'"
timeout_ms = 50
cache_ttl_s = 5
`,
		cached: map[string]segment.Result{
			"tmux display-message -p '#S'": {Millis: 50, TimedOut: true},
		},
		payload: `{"session_id":"abc","version":"2.1.228",` +
			`"model":{"id":"claude-opus-5","display_name":"Opus 5"},` +
			`"workspace":{"current_dir":"/home/bare/src"},"cost":{"total_cost_usd":1.5},` +
			`"context_window":{"used_percentage":42.0},"agent_mode":"plan"}`,
	}}
}

// TestReportGoldens pins the whole report, byte for byte, for each machine.
func TestReportGoldens(t *testing.T) {
	for _, m := range machines() {
		t.Run(m.name, func(t *testing.T) {
			got := textReport(t, m)
			golden := filepath.Join(goldenDir(), m.name+".txt")
			if *update {
				if err := os.MkdirAll(goldenDir(), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run `go test ./internal/doctor -update`)", err)
			}
			if got != string(want) {
				t.Errorf("report differs from %s\n--- got ---\n%s\n--- want ---\n%s",
					golden, got, want)
			}
		})
	}
}

func goldenDir() string { return filepath.Join(corpus.Root(), "testdata", "golden", "doctor") }

// textReport renders one machine's report.
func textReport(t *testing.T, m machine) string {
	t.Helper()
	d, _ := m.deps(t)
	var buf bytes.Buffer
	doctor.WriteText(&buf, doctor.Diagnose(d))
	return buf.String()
}

// The two measurements only `doctor` and `init` can take, written where
// `render` will find them (§6.1 rung 2, §6.3).
//
// Nothing else in the shipped binary calls them, so if this stops happening
// every machine reports the default appearance and the default glyph tier
// forever — correct, documented, and not what the product promises.
func TestDiagnoseCachesTheProbeAndTheMeasurement(t *testing.T) {
	m := machines()[0] // the machine with a terminal that answers and a font
	d, store := m.deps(t)

	report := doctor.Diagnose(d)

	if _, ok := store.Peek(caps.BackgroundKey(d.Env)); !ok {
		t.Error("the probe's answer was not cached")
	}
	if _, ok := store.Peek(caps.TierKey(d.Env)); !ok {
		t.Error("the font measurement was not cached")
	}
	// And the report says so, rather than caching silently.
	if !strings.Contains(renderReport(report), "font measurement (cached)") {
		t.Error("the report does not say the tier came from a measurement")
	}

	// A second command in this terminal now gets both from the cache, which is
	// the whole point: `render` has no tty to probe with and no time to parse
	// a cmap.
	detected := caps.Detect(caps.Options{Env: d.Env, Home: d.Home, Cache: store})
	if detected.AppearanceSource != caps.AppearanceFromOSC11 {
		t.Errorf("appearance came from %q, not the cached probe", detected.AppearanceSource)
	}
	if detected.TierSource != caps.TierFromFont {
		t.Errorf("tier came from %q, not the cached measurement", detected.TierSource)
	}
}

// A scratch cache is created inside this program's own cache directory and
// removed with the command: measuring the cold path may not disturb the warm
// one, and may not write anywhere this program does not own.
func TestDiagnoseLeavesNoScratchBehind(t *testing.T) {
	m := machines()[0]
	d, store := m.deps(t)
	d.Pipeline = nil // the real pipeline, which is what needs a scratch cache

	doctor.Diagnose(d)

	entries, err := os.ReadDir(store.Root())
	if err != nil {
		t.Fatalf("read cache dir: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			t.Errorf("a scratch directory was left behind: %s", e.Name())
		}
	}
}

func renderReport(r doctor.Report) string {
	var buf bytes.Buffer
	doctor.WriteText(&buf, r)
	return buf.String()
}
