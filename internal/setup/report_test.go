package setup_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/doctor"
	"github.com/SteveVitali/claude-readout/internal/setup"
)

var update = flag.Bool("update", false, "regenerate testdata/golden/init")

// What `init` says it did, pinned.
//
// The Install section is prose, and prose regresses silently: a sentence stops
// matching what the code does and nothing fails. These are the six outcomes
// this command has — the first install, the second one, the refusal, the
// override, the dry run and the uninstall — and between them every line the
// section can print is printed at least once.
//
// Only the Install section is pinned here. The diagnosis below it is
// `doctor`'s and is already pinned against four whole machines in that
// package; repeating it would be pinning somebody else's work twice.
func TestInstallSectionGoldens(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings string
		options  setup.Options
		// twice runs the command once before the run that is recorded, which
		// is how the idempotent case is reached.
		twice bool
	}{
		{name: "first-install"},
		{name: "second-install", twice: true},
		{name: "dry-run", options: setup.Options{DryRun: true}},
		{name: "foreign-status-line",
			settings: `{"statusLine":{"type":"command","command":"~/.claude/statusline.py"}}`},
		{name: "foreign-status-line-forced",
			settings: `{"statusLine":{"type":"command","command":"~/.claude/statusline.py"}}`,
			options:  setup.Options{Force: true}},
		{name: "uninstall", options: setup.Options{Uninstall: true}, twice: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMachine(t)
			if tc.settings != "" {
				m.settings(tc.settings)
			}
			if tc.twice {
				m.run(setup.Options{})
			}
			r, _ := setup.Run(m.deps(), tc.options)

			// Anonymised before it is rendered, not after: the value column
			// is padded to the width of what is in it, so a golden made from
			// a rendered temporary path would record this run's tmpdir length
			// in its whitespace.
			var buf bytes.Buffer
			section := doctor.Report{Sections: []doctor.Section{m.anonymiseSection(r.Sections[0])}}
			section.Summarise()
			doctor.WriteText(&buf, section)

			got := buf.String()
			path := filepath.Join("testdata", "golden", "init", tc.name+".txt")
			if *update {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run `go test ./internal/setup -update`)", err)
			}
			if got != string(want) {
				t.Errorf("report differs from %s:\n--- got ---\n%s\n--- want ---\n%s",
					path, got, want)
			}
		})
	}
}

// anonymise replaces this run's temporary directories with fixed names, so a
// golden records what the command said rather than where the test put it.
//
// Each directory is replaced in both spellings, because the report contains
// both: §7.1 makes `init` write the status line command with forward slashes
// while the machine names the same directory with the host's separator. On
// Linux and macOS the two spellings are the same string and the second pass
// does nothing; on Windows it is what keeps one golden true on all three of
// §12.1's runners.
func (m *machine) anonymise(s string) string {
	for _, sub := range []struct{ from, to string }{
		// Longest first: m.self and the config directory both live under
		// m.root, and replacing the root first would leave neither.
		{m.self, "/opt/bin/claude-readout"},
		{filepath.Join(m.root, "config"), "/home/me/.config"},
		{m.home, "/home/me"},
		{m.root, "/tmp/machine"},
	} {
		s = strings.ReplaceAll(s, sub.from, sub.to)
		s = strings.ReplaceAll(s, filepath.ToSlash(sub.from), sub.to)
	}
	return s
}

func (m *machine) anonymiseSection(sec doctor.Section) doctor.Section {
	out := sec
	out.Findings = nil
	for _, f := range sec.Findings {
		f.Value, f.Evidence = m.anonymise(f.Value), m.anonymise(f.Evidence)
		details := make([]doctor.Detail, 0, len(f.Details))
		for _, d := range f.Details {
			d.Text = m.anonymise(d.Text)
			details = append(details, d)
		}
		f.Details = details
		if f.Fix != nil {
			fix := *f.Fix
			fix.Instruction, fix.Target = m.anonymise(fix.Instruction), m.anonymise(fix.Target)
			fix.Outcome = m.anonymise(fix.Outcome)
			f.Fix = &fix
		}
		out.Findings = append(out.Findings, f)
	}
	return out
}
