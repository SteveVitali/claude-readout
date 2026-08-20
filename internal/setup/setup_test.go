package setup_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/doctor"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/setup"
)

// Every test in this file runs against a machine made of temporary
// directories. The developer's real ~/.claude is never read and never
// written — invariant, not preference: it is the file keeping their current
// status line alive, and this is the one package in the program that writes
// it at all.
type machine struct {
	t    *testing.T
	root string
	home string
	self string
	env  map[string]string
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	root := t.TempDir()
	m := &machine{
		t:    t,
		root: root,
		home: filepath.Join(root, "home"),
		self: filepath.Join(root, "bin", "claude-readout"),
		env: map[string]string{
			"TERM":            "xterm-256color",
			"COLORTERM":       "truecolor",
			"COLUMNS":         "120",
			"XDG_CONFIG_HOME": filepath.Join(root, "config"),
			"XDG_CACHE_HOME":  filepath.Join(root, "cache"),
		},
	}
	// A real file where the status line command will point, because "the
	// binary is not there" is one of the things the report checks.
	m.write(m.self, "#!/bin/sh\n")
	return m
}

// command is what this machine's `init` writes into settings.json: this
// program's path with forward slashes, whatever separator the host uses to
// name it (§7.1 — Claude Code hands the command to Git Bash, which eats
// backslashes). Assertions compare against this rather than against m.self,
// which is the host's spelling of the same file.
func (m *machine) command() string { return setup.StatusLineCommand(m.self) }

// self is the program, spelled the way the command spells it.
func (m *machine) slashSelf() string { return filepath.ToSlash(m.self) }

func (m *machine) write(path, contents string) {
	m.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) settingsPath() string {
	return filepath.Join(m.home, ".claude", "settings.json")
}

func (m *machine) settings(contents string) *machine {
	m.write(m.settingsPath(), contents)
	return m
}

// read returns a file's contents, or "" when it is not there.
func (m *machine) read(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

func (m *machine) deps() setup.Deps {
	return setup.Deps{
		Env:      func(k string) (string, bool) { v, ok := m.env[k]; return v, ok },
		Home:     m.home,
		Dir:      m.home,
		Cache:    cache.NewDir(filepath.Join(m.root, "cache", "claude-readout")),
		Probe:    func(time.Duration) (paint.RGB, error) { return paint.RGB{R: 0x14, G: 0x19, B: 0x1e}, nil },
		TTYWidth: func() (int, bool) { return 0, false },
		Self:     m.self,
		Version:  "test",
		Now:      func() time.Time { return time.Unix(1_787_200_000, 0).UTC() },
	}
}

func (m *machine) run(o setup.Options) doctor.Report {
	m.t.Helper()
	return mustRun(m.t, m.deps(), o)
}

// mustRun runs the command and returns the report, failing the test on an
// error the case did not ask for. The cases that expect a refusal read the
// finding instead, because the row is where the reason is.
func mustRun(t *testing.T, d setup.Deps, o setup.Options) doctor.Report {
	t.Helper()
	r, _ := setup.Run(d, o)
	return r
}

// finding pulls one row out of the report by id.
func finding(t *testing.T, r doctor.Report, id string) doctor.Finding {
	t.Helper()
	for _, f := range r.Findings() {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("no finding %q in the report", id)
	return doctor.Finding{}
}

func details(f doctor.Finding) string {
	var b strings.Builder
	for _, d := range f.Details {
		b.WriteString(d.Text)
		b.WriteString("\n")
	}
	return b.String()
}

// tree is every file under a directory with its contents, which is how these
// tests assert that something was — or was not — written.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out[rel] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameTree(a, b map[string]string) (string, bool) {
	for k, v := range a {
		if w, ok := b[k]; !ok {
			return k + " disappeared", false
		} else if v != w {
			return k + " changed", false
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			return k + " appeared", false
		}
	}
	return "", true
}

// The first install on a machine that has never had a status line.
func TestInitInstallsTheStatusLine(t *testing.T) {
	m := newMachine(t)
	r := m.run(setup.Options{})

	f := finding(t, r, "init.status-line")
	if f.Status != doctor.OK {
		t.Errorf("status = %q: %s", f.Status, details(f))
	}
	got := m.read(m.settingsPath())
	for _, want := range []string{`"type": "command"`, m.command()} {
		if !strings.Contains(got, want) {
			t.Errorf("settings.json = %q, want it to contain %q", got, want)
		}
	}
	// Nothing to back up: the file did not exist.
	if m.read(m.settingsPath()+".bak") != "" {
		t.Error("a backup was written for a file that was not there")
	}
	// And a config file exists afterwards, which is what makes "now edit
	// your config" a sentence that works.
	if cfg := m.read(filepath.Join(m.root, "config", "claude-readout", "config.toml")); cfg == "" {
		t.Error("no config file after init")
	}
}

// The second run is the one that matters: §9 says idempotent, and §14 sells
// this command on being safe to re-run.
func TestInitIsIdempotent(t *testing.T) {
	m := newMachine(t)
	m.run(setup.Options{})
	before := tree(t, m.root)

	r := m.run(setup.Options{})
	if diff, ok := sameTree(before, tree(t, m.root)); !ok {
		t.Errorf("the second run changed the machine: %s", diff)
	}
	if f := finding(t, r, "init.status-line"); !strings.Contains(details(f), "already configured") {
		t.Errorf("the second run did not report itself as a no-op: %s", details(f))
	}
	if r.Summary.Errors != 0 {
		t.Errorf("%d error(s) on the second run", r.Summary.Errors)
	}
}

// Everything else in the file survives, and what was there before is kept.
func TestInitPreservesTheRestOfSettings(t *testing.T) {
	m := newMachine(t).settings(`{
  "model": "opus",
  "statusLine": {
    "type": "command",
    "command": "` + filepath.ToSlash(t.TempDir()) + `/old/claude-readout render",
    "padding": 3
  },
  "permissions": {
    "allow": ["Bash(git status:*)"]
  }
}
`)
	before := m.read(m.settingsPath())
	m.run(setup.Options{})
	after := m.read(m.settingsPath())

	for _, want := range []string{`"model": "opus"`, `"allow": ["Bash(git status:*)"]`, `"padding": 3`} {
		if !strings.Contains(after, want) {
			t.Errorf("settings.json lost %s:\n%s", want, after)
		}
	}
	if !strings.Contains(after, m.command()) {
		t.Errorf("the command was not updated:\n%s", after)
	}
	if got := m.read(m.settingsPath() + ".bak"); got != before {
		t.Errorf("backup =\n%s\nwant\n%s", got, before)
	}
}

// The refusal that makes this command safe to run on a machine that already
// has a working status line.
func TestInitWillNotReplaceSomebodyElsesStatusLine(t *testing.T) {
	const theirs = `{"statusLine":{"type":"command","command":"~/.claude/statusline.py"}}`
	m := newMachine(t).settings(theirs)

	r := m.run(setup.Options{})
	f := finding(t, r, "init.status-line")
	if f.Status != doctor.Error {
		t.Errorf("status = %q, want an error", f.Status)
	}
	if !strings.Contains(details(f), "--force") {
		t.Errorf("the refusal does not say how to proceed: %s", details(f))
	}
	if got := m.read(m.settingsPath()); got != theirs {
		t.Errorf("their settings were changed:\n%s", got)
	}
	if m.read(m.settingsPath()+".bak") != "" {
		t.Error("a refusal wrote a backup")
	}

	// --force is being told twice, which is the point of it.
	if r := m.run(setup.Options{Force: true}); finding(t, r, "init.status-line").Status != doctor.OK {
		t.Error("--force did not replace it")
	}
	if got := m.read(m.settingsPath()); !strings.Contains(got, m.slashSelf()) {
		t.Errorf("after --force: %s", got)
	}
	if got := m.read(m.settingsPath() + ".bak"); got != theirs {
		t.Errorf("--force did not keep their file: %s", got)
	}
}

// §14: "--dry-run". Not "writes almost nothing" — nothing, including the
// capability caches, so that the promise can be tested rather than argued
// about.
func TestDryRunWritesNothing(t *testing.T) {
	for _, name := range []string{"fresh machine", "installed machine"} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			if name == "installed machine" {
				m.run(setup.Options{})
			}
			before := tree(t, m.root)

			r := m.run(setup.Options{DryRun: true})
			if diff, ok := sameTree(before, tree(t, m.root)); !ok {
				t.Errorf("--dry-run wrote something: %s", diff)
			}
			// It still has to say what it would do.
			if f := finding(t, r, "init.status-line"); f.Status == doctor.OK &&
				!strings.Contains(details(f), "would") && !strings.Contains(details(f), "already") {
				t.Errorf("--dry-run did not describe the change: %s", details(f))
			}
		})
	}
}

// §14's "clean uninstall": the entry goes, and nothing else does.
func TestUninstallRemovesOnlyOurEntry(t *testing.T) {
	m := newMachine(t)
	m.settings(`{
  "model": "opus",
  "statusLine": {"type": "command", "command": "` + m.slashSelf() + ` render"}
}
`)
	r := m.run(setup.Options{Uninstall: true})

	f := finding(t, r, "init.status-line")
	if f.Status != doctor.OK {
		t.Errorf("status = %q: %s", f.Status, details(f))
	}
	after := m.read(m.settingsPath())
	if strings.Contains(after, "statusLine") {
		t.Errorf("the entry is still there:\n%s", after)
	}
	if !strings.Contains(after, `"model": "opus"`) {
		t.Errorf("uninstall took something else with it:\n%s", after)
	}
	if !strings.Contains(m.read(m.settingsPath()+".bak"), "statusLine") {
		t.Error("uninstall did not keep a backup")
	}

	// Idempotent in this direction too.
	before := tree(t, m.root)
	m.run(setup.Options{Uninstall: true})
	if diff, ok := sameTree(before, tree(t, m.root)); !ok {
		t.Errorf("the second uninstall changed the machine: %s", diff)
	}
}

// Uninstall leaves somebody else's status line exactly as it found it.
func TestUninstallLeavesSomebodyElsesStatusLine(t *testing.T) {
	const theirs = `{"statusLine":{"type":"command","command":"~/.claude/statusline.py"}}`
	m := newMachine(t).settings(theirs)

	r := m.run(setup.Options{Uninstall: true})
	if finding(t, r, "init.status-line").Status != doctor.Error {
		t.Error("uninstall did not refuse")
	}
	if got := m.read(m.settingsPath()); got != theirs {
		t.Errorf("their settings were changed: %s", got)
	}
}

// A file Claude Code cannot read is a file this command will not rewrite: the
// user has an edit in there somewhere, and the honest move is to say so.
func TestInitRefusesMalformedSettings(t *testing.T) {
	const broken = `{"statusLine": {"command": "x",}`
	m := newMachine(t).settings(broken)

	r := m.run(setup.Options{})
	f := finding(t, r, "init.status-line")
	if f.Status != doctor.Error || !strings.Contains(details(f), "not valid JSON") {
		t.Errorf("status = %q: %s", f.Status, details(f))
	}
	if got := m.read(m.settingsPath()); got != broken {
		t.Errorf("the broken file was rewritten: %s", got)
	}
}

// The measurements this command exists to make: the OSC 11 answer and the
// glyph tier, written where `render` — which has no terminal — will find them
// (§6.1 rung 2, §6.3).
func TestInitFillsTheCapabilityCaches(t *testing.T) {
	m := newMachine(t)
	d := m.deps()
	mustRun(t, d, setup.Options{})

	if _, ok := d.Cache.Peek(caps.BackgroundKey(d.Env)); !ok {
		t.Error("no background entry in the cache")
	}
	if _, ok := d.Cache.Peek(caps.TierKey(d.Env)); !ok {
		t.Error("no glyph tier entry in the cache")
	}
}

// §7.1's trap, closed rather than reported: whatever separators this program
// is invoked with, the command it writes uses forward slashes, because Claude
// Code routes it through Git Bash and Git Bash eats backslashes.
func TestWindowsPathsAreWrittenWithForwardSlashes(t *testing.T) {
	got := setup.StatusLineCommand(`C:\Users\me\bin\claude-readout.exe`)
	if strings.Contains(got, `\`) {
		t.Errorf("StatusLineCommand = %q, still has a backslash", got)
	}
	if got != "C:/Users/me/bin/claude-readout.exe render" {
		t.Errorf("StatusLineCommand = %q", got)
	}
	// And a path with a space is quoted, because Claude Code hands the whole
	// string to a shell.
	if got := setup.StatusLineCommand(`C:\Program Files\claude-readout.exe`); got !=
		`"C:/Program Files/claude-readout.exe" render` {
		t.Errorf("a path with a space: %q", got)
	}
}

// The whole report is D7's model, so `init` prints through the same renderer
// `doctor` does — and the Install section is first, because it is what this
// command did.
func TestReportIsADoctorReportWithTheInstallFirst(t *testing.T) {
	r := newMachine(t).run(setup.Options{})
	if len(r.Sections) < 2 || r.Sections[0].Title != "Install" {
		t.Fatalf("sections = %v", titles(r))
	}
	for _, want := range []string{"Claude Code", "Terminal", "Font", "Config", "Render"} {
		if !contains(titles(r), want) {
			t.Errorf("no %q section: %v", want, titles(r))
		}
	}
	// The report describes the machine this command has just left behind: it
	// has already installed the status line, so the diagnosis of it is green.
	if f := finding(t, r, "claude-code.status-line"); f.Status != doctor.OK {
		t.Errorf("the diagnosis still complains about the status line: %s", details(f))
	}
}

func titles(r doctor.Report) []string {
	var out []string
	for _, s := range r.Sections {
		out = append(out, s.Title)
	}
	return out
}

func contains(hay []string, needle string) bool {
	for _, s := range hay {
		if s == needle {
			return true
		}
	}
	return false
}

// §10's two rules, enforced over this command's own findings rather than
// trusted.
//
// The Install section deliberately produces no warnings — an action either
// happened or it is an error with an instruction attached — so the first rule
// holds vacuously today and this is what will notice if that ever stops being
// true. The second is the one that carries weight: an error a user cannot act
// on is a dead end, and every one of these is reachable from an ordinary
// machine.
func TestEveryInstallErrorNamesItsFix(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings string
		options  setup.Options
	}{
		{name: "first install"},
		{name: "dry run", options: setup.Options{DryRun: true}},
		{name: "foreign status line",
			settings: `{"statusLine":{"type":"command","command":"~/.claude/statusline.py"}}`},
		{name: "malformed settings", settings: `{"statusLine": }`},
		{name: "uninstall with nothing to remove", options: setup.Options{Uninstall: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMachine(t)
			if tc.settings != "" {
				m.settings(tc.settings)
			}
			r, err := setup.Run(m.deps(), tc.options)

			install := r.Sections[0]
			failed := false
			for _, f := range install.Findings {
				switch f.Status {
				case doctor.Warn:
					if f.Silence == "" {
						t.Errorf("%s warns without naming the config key that silences it", f.ID)
					}
				case doctor.Error:
					failed = true
					if f.Fix == nil || f.Fix.Instruction == "" {
						t.Errorf("%s is an error with no fix", f.ID)
					}
					if f.Fix != nil && f.Fix.Automatic {
						t.Errorf("%s claims `doctor --fix` would apply it; nothing in this "+
							"section is applied by that command", f.ID)
					}
				}
				if f.ID == "" || f.Label == "" {
					t.Errorf("a finding with no id or label: %+v", f)
				}
			}
			// The exit status and the report agree with each other.
			if failed != (err != nil) {
				t.Errorf("error = %v, but the section %s an error", err,
					map[bool]string{true: "contains", false: "does not contain"}[failed])
			}
		})
	}
}

// The backup is the file the user had, and an uninstall must not replace it
// with the state this program installed. Install and uninstall share one write
// path, so an unconditional copy makes the second call clobber the first — and
// the configuration the user actually started with becomes unrecoverable from
// disk. Reverting fileedit.Backup to an unconditional write fails this test.
func TestUninstallDoesNotOverwriteThePreInstallBackup(t *testing.T) {
	const theirs = `{"model":"opus","statusLine":{"type":"command","command":"~/.claude/statusline.py"}}`
	m := newMachine(t)
	m.settings(theirs + "\n")

	// Force, because init declines to replace somebody else's line otherwise.
	m.run(setup.Options{Force: true})
	if bak := m.read(m.settingsPath() + ".bak"); !strings.Contains(bak, "statusline.py") {
		t.Fatalf("install did not keep the original:\n%s", bak)
	}
	if now := m.read(m.settingsPath()); !strings.Contains(now, "claude-readout") {
		t.Fatalf("install did not take effect:\n%s", now)
	}

	m.run(setup.Options{Uninstall: true})

	bak := m.read(m.settingsPath() + ".bak")
	if !strings.Contains(bak, "statusline.py") {
		t.Errorf("uninstall overwrote the pre-install backup; it now holds:\n%s", bak)
	}
	if strings.Contains(bak, "claude-readout") {
		t.Errorf("the backup holds the installed state rather than the original:\n%s", bak)
	}
}
