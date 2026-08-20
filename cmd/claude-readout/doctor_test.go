package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/doctor"
	"github.com/SteveVitali/claude-readout/internal/paint"
)

// §10's command, driven end to end.
//
// Every one of these runs against a temporary HOME, a temporary config
// directory and a temporary cache. The developer's own `~/.claude` is never
// read from or written to — and one of the tests below is precisely that
// nothing under it is created, because Claude Code's settings.json belongs to
// Claude Code and this command only ever reads it.

func testDoctorDeps(t *testing.T) doctor.Deps {
	t.Helper()
	home := t.TempDir()
	// A binary where the status line command says it is, because "the file
	// Claude Code was told to run is not there" is one of the errors this
	// command exists to find, and a test whose paths are all imaginary would
	// find it every time.
	self := filepath.Join(home, "bin", "claude-readout")
	write(t, self, "#!/bin/sh\n")
	// The command is written the way `init` writes it, with forward slashes
	// (§7.1). On Windows the host's spelling would not even be valid JSON —
	// `\U` is not an escape — and the report would be diagnosing the fixture.
	write(t, filepath.Join(home, ".claude", "settings.json"),
		`{"statusLine":{"type":"command","command":"`+filepath.ToSlash(self)+` render",`+
			`"padding":1,"refreshInterval":30}}`)
	env := map[string]string{
		"TERM":            "xterm-256color",
		"COLORTERM":       "truecolor",
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"COLUMNS":         "120",
	}
	return doctor.Deps{
		Env:      func(k string) (string, bool) { v, ok := env[k]; return v, ok },
		Home:     home,
		Dir:      home,
		Cache:    cache.NewDir(filepath.Join(home, ".cache", "claude-readout")),
		Probe:    func(time.Duration) (paint.RGB, error) { return paint.RGB{R: 0x14, G: 0x19, B: 0x1e}, nil },
		TTYWidth: func() (int, bool) { return 0, false },
		Time:     func(op func()) time.Duration { op(); return time.Millisecond },
		Pipeline: func() {},
		Self:     self,
		Version:  "test",
	}
}

func write(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorPrintsTheReport(t *testing.T) {
	var out bytes.Buffer
	if err := runDoctor(&out, nil, testDoctorDeps(t), doctorOptions{}); err != nil {
		t.Fatalf("doctor: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"Claude Code", "Terminal", "Font", "Config", "Render",
		"statusLine.command", "colour depth", "background", "widest output",
		"#14191E", "0 errors.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the report is missing %q:\n%s", want, got)
		}
	}
}

// The command that has a terminal is the one that fills the cache `render`
// reads (§6.1 rung 2, §6.3). Nothing else in the shipped binary does it, so
// if this stops happening every machine reports the defaults forever.
func TestDoctorCachesWhatItMeasured(t *testing.T) {
	d := testDoctorDeps(t)
	var out bytes.Buffer
	if err := runDoctor(&out, nil, d, doctorOptions{}); err != nil {
		t.Fatalf("doctor: %v", err)
	}

	detected := caps.Detect(caps.Options{Env: d.Env, Home: d.Home, Cache: d.Cache})
	if detected.AppearanceSource != caps.AppearanceFromOSC11 {
		t.Errorf("appearance came from %q; the probe's answer was not cached",
			detected.AppearanceSource)
	}
	if _, ok := d.Cache.Peek(caps.BackgroundKey(d.Env)); !ok {
		t.Error("no background entry in the cache")
	}
}

// `doctor` reads Claude Code's settings and never writes them — not even with
// --fix, which stays inside this program's own config and cache directories.
// Invariant, not preference: the file it would be writing is the one that
// keeps the user's current status line working.
func TestDoctorNeverWritesUnderClaudeHome(t *testing.T) {
	d := testDoctorDeps(t)
	claudeDir := filepath.Join(d.Home, ".claude")
	before := listDir(t, claudeDir)

	var out bytes.Buffer
	for _, opts := range []doctorOptions{{}, {fix: true}, {fix: true, dryRun: true}} {
		if err := runDoctor(&out, nil, d, opts); err != nil {
			t.Fatalf("doctor %+v: %v", opts, err)
		}
	}

	if after := listDir(t, claudeDir); !equal(before, after) {
		t.Errorf("~/.claude changed from %v to %v", before, after)
	}
}

func TestDoctorJSON(t *testing.T) {
	var out bytes.Buffer
	if err := runDoctor(&out, nil, testDoctorDeps(t), doctorOptions{asJSON: true}); err != nil {
		t.Fatalf("doctor --json: %v", err)
	}
	var doc doctor.Document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("--json did not produce JSON: %v\n%s", err, out.String())
	}
	if doc.Schema != doctor.JSONSchema || doc.Version != "test" || len(doc.Sections) != 5 {
		t.Errorf("document = schema %d, version %q, %d sections",
			doc.Schema, doc.Version, len(doc.Sections))
	}
	if strings.Contains(out.String(), "Claude Code\n  version") {
		t.Error("--json also printed the text report")
	}
}

// The exit status is what a CI job gates on: non-zero when the report contains
// an error, zero when it does not.
func TestDoctorExitStatus(t *testing.T) {
	d := testDoctorDeps(t)
	var out bytes.Buffer
	if err := runDoctor(&out, nil, d, doctorOptions{}); err != nil {
		t.Fatalf("a healthy machine should exit zero: %v", err)
	}

	// Break the one thing that makes it an error: point Claude Code at a
	// Windows path written with backslashes (§7.1).
	write(t, filepath.Join(d.Home, ".claude", "settings.json"),
		`{"statusLine":{"command":"C:\\Users\\me\\claude-readout.exe render"}}`)
	out.Reset()
	err := runDoctor(&out, nil, d, doctorOptions{})
	if err == nil {
		t.Fatal("a report with an error should exit non-zero")
	}
	if !strings.Contains(err.Error(), "1 error") {
		t.Errorf("error = %v, want a count", err)
	}
	if !strings.Contains(out.String(), "C:/Users/me/claude-readout.exe render") {
		t.Errorf("the report does not print the exact fix:\n%s", out.String())
	}
}

// §16: a payload on stdin is checked against the schema this build reads, and
// a field it has never heard of is named.
func TestDoctorPayloadFromStdin(t *testing.T) {
	payload := `{"version":"2.1.999","model":{"id":"claude-opus-6"},"telepathy":true}`
	var out bytes.Buffer
	err := runDoctor(&out, strings.NewReader(payload), testDoctorDeps(t),
		doctorOptions{payload: "-"})
	if err != nil {
		t.Fatalf("doctor --payload -: %v", err)
	}
	for _, want := range []string{"2.1.999", "telepathy", "stdin"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the payload row is missing %q:\n%s", want, out.String())
		}
	}
}

func TestDoctorPayloadFromAMissingFile(t *testing.T) {
	var out bytes.Buffer
	err := runDoctor(&out, nil, testDoctorDeps(t), doctorOptions{payload: "/nowhere.json"})
	if err == nil {
		t.Fatal("a payload file that does not exist should be an error, not a silent skip")
	}
}

// `doctor --fix` writes the pin it measured, and says so in the report.
func TestDoctorFixPinsAndReports(t *testing.T) {
	d := testDoctorDeps(t)
	d.TTYWidth = func() (int, bool) { return 142, true }

	var out bytes.Buffer
	if err := runDoctor(&out, nil, d, doctorOptions{fix: true}); err != nil {
		t.Fatalf("doctor --fix: %v", err)
	}
	config := filepath.Join(d.Home, ".config", "claude-readout", "config.toml")
	body, err := os.ReadFile(config)
	if err != nil {
		t.Fatalf("--fix wrote no config: %v", err)
	}
	if !strings.Contains(string(body), "width = 142") {
		t.Errorf("config = %q, want the measured width", body)
	}
	if !strings.Contains(out.String(), "fix ") {
		t.Errorf("the report does not say what was fixed:\n%s", out.String())
	}
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s:%s:%d", e.Name(), info.ModTime(), info.Size()))
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
