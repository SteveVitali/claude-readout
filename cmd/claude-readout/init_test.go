package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/doctor"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/setup"
)

// §9's `init`, driven end to end.
//
// Every run here is against a temporary HOME, a temporary config directory and
// a temporary cache. The developer's own `~/.claude` is never touched — and one
// of the tests below is exactly that, because this is the one command in the
// program allowed to write Claude Code's settings and the file it would be
// writing is the one keeping the user's current status line alive.

func testSetupDeps(t *testing.T) setup.Deps {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	self := filepath.Join(root, "bin", "claude-readout")
	write(t, self, "#!/bin/sh\n")

	env := map[string]string{
		"TERM":            "xterm-256color",
		"COLORTERM":       "truecolor",
		"COLUMNS":         "120",
		"XDG_CONFIG_HOME": filepath.Join(root, "config"),
		"XDG_CACHE_HOME":  filepath.Join(root, "cache"),
	}
	return setup.Deps{
		Env:      func(k string) (string, bool) { v, ok := env[k]; return v, ok },
		Home:     home,
		Dir:      home,
		Cache:    cache.NewDir(filepath.Join(root, "cache", "claude-readout")),
		Probe:    func(time.Duration) (paint.RGB, error) { return paint.RGB{R: 0x14, G: 0x19, B: 0x1e}, nil },
		TTYWidth: func() (int, bool) { return 0, false },
		Self:     self,
		Version:  "test",
		Now:      func() time.Time { return time.Unix(1_787_200_000, 0).UTC() },
	}
}

// treeOf is every file under a directory, by path and contents. The dry-run
// promise is about the whole machine, so the check has to be about the whole
// tree rather than about one directory listing.
func treeOf(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out = append(out, path+":"+string(b))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

func settingsFile(d setup.Deps) string {
	return filepath.Join(d.Home, ".claude", "settings.json")
}

func TestInitInstallsAndReportsIt(t *testing.T) {
	d := testSetupDeps(t)
	var out bytes.Buffer
	if err := runInit(&out, d, initOptions{}); err != nil {
		t.Fatalf("init: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"Install", "statusLine.command", "added to",
		// The diagnosis is printed too, and it describes the machine this
		// command has just left behind.
		"Claude Code", "Terminal", "Font", "Config", "Render",
		// And the trailer, which is the part anyone actually reads.
		"next UI event", "claude-readout preview",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if _, err := os.Stat(settingsFile(d)); err != nil {
		t.Errorf("settings.json was not written: %v", err)
	}
}

// The command exits non-zero when it could not do what it was asked, which is
// what makes it usable in a script.
func TestInitExitStatus(t *testing.T) {
	d := testSetupDeps(t)
	var out bytes.Buffer
	if err := runInit(&out, d, initOptions{}); err != nil {
		t.Fatalf("a clean install should exit zero: %v", err)
	}

	// Somebody else's status line, which init refuses to replace.
	write(t, settingsFile(d), `{"statusLine":{"type":"command","command":"~/.claude/statusline.py"}}`)
	out.Reset()
	if err := runInit(&out, d, initOptions{}); err == nil {
		t.Errorf("init did not report a refusal as an error:\n%s", out.String())
	}
	// --force is the way through, and it exits zero.
	out.Reset()
	if err := runInit(&out, d, initOptions{force: true}); err != nil {
		t.Errorf("init --force: %v", err)
	}
}

// --dry-run prints the same report and leaves the machine exactly as it was.
func TestInitDryRunWritesNothing(t *testing.T) {
	d := testSetupDeps(t)
	root := filepath.Dir(d.Home)
	before := treeOf(t, root)

	var out bytes.Buffer
	if err := runInit(&out, d, initOptions{dryRun: true}); err != nil {
		t.Fatalf("init --dry-run: %v", err)
	}
	if after := treeOf(t, root); !equal(before, after) {
		t.Errorf("--dry-run changed the tree from %v to %v", before, after)
	}
	if !strings.Contains(out.String(), "Nothing was written") {
		t.Errorf("--dry-run did not say so:\n%s", out.String())
	}
}

// The guard that matters most in this whole build: the tests write to a
// temporary HOME, never to the real one (invariant 1).
func TestInitNeverTouchesTheRealClaudeDirectory(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home directory")
	}
	real := filepath.Join(home, ".claude")
	before := listDir(t, real)

	d := testSetupDeps(t)
	if d.Home == home || strings.HasPrefix(d.Home, home+string(filepath.Separator)) {
		t.Fatalf("the test HOME %q is inside the real one", d.Home)
	}
	var out bytes.Buffer
	for _, o := range []initOptions{{}, {dryRun: true}, {force: true}, {uninstall: true}} {
		out.Reset()
		_ = runInit(&out, d, o)
	}

	if after := listDir(t, real); !equal(before, after) {
		t.Errorf("the real ~/.claude changed from %v to %v", before, after)
	}
}

func TestInitJSON(t *testing.T) {
	var out bytes.Buffer
	if err := runInit(&out, testSetupDeps(t), initOptions{asJSON: true}); err != nil {
		t.Fatalf("init --json: %v", err)
	}
	var doc doctor.Document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("--json did not produce JSON: %v\n%s", err, out.String())
	}
	if doc.Schema != doctor.JSONSchema || len(doc.Sections) != 6 {
		t.Errorf("document = schema %d, %d sections", doc.Schema, len(doc.Sections))
	}
	if doc.Sections[0].Title != "Install" {
		t.Errorf("first section = %q", doc.Sections[0].Title)
	}
	if strings.Contains(out.String(), "next UI event") {
		t.Error("--json also printed the text trailer")
	}
}

// The two measurements this command exists to make end up where `render` will
// read them (§6.1 rung 2, §6.3).
func TestInitFillsTheCaches(t *testing.T) {
	d := testSetupDeps(t)
	var out bytes.Buffer
	if err := runInit(&out, d, initOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{caps.BackgroundKey(d.Env), caps.TierKey(d.Env)} {
		if _, ok := d.Cache.Peek(key); !ok {
			t.Errorf("no %q entry in the cache", key)
		}
	}
}

// `init --uninstall` is §14's clean uninstall, and it says so.
func TestInitUninstall(t *testing.T) {
	d := testSetupDeps(t)
	var out bytes.Buffer
	if err := runInit(&out, d, initOptions{}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runInit(&out, d, initOptions{uninstall: true}); err != nil {
		t.Fatalf("init --uninstall: %v", err)
	}
	if !strings.Contains(out.String(), "stop drawing this status line") {
		t.Errorf("no uninstall trailer:\n%s", out.String())
	}
	got, err := os.ReadFile(settingsFile(d))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "statusLine") {
		t.Errorf("the entry survived the uninstall: %s", got)
	}
}
