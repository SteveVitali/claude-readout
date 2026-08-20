package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/paint"
)

// §9's `theme list | show | probe`, driven end to end.
//
// Every one of these runs against a temporary HOME and a temporary cache
// directory. The developer's own `~/.config` and `~/.cache` are never touched
// — a capability tool that rewrites the machine it is diagnosing is not one
// anybody should run.

func testThemeDeps(t *testing.T, kv map[string]string) themeDeps {
	t.Helper()
	home := t.TempDir()
	return themeDeps{
		env: func(k string) (string, bool) {
			v, ok := kv[k]
			return v, ok
		},
		home:    home,
		cache:   cache.NewDir(filepath.Join(home, "cache")),
		getwd:   func() (string, error) { return home, nil },
		globals: &globals{},
	}
}

func TestThemeProbeCachesTheAnswer(t *testing.T) {
	kv := map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM": "xterm-256color"}
	d := testThemeDeps(t, kv)
	d.probe = func(time.Duration) (paint.RGB, error) {
		return paint.RGB{R: 0x15, G: 0x19, B: 0x1f}, nil
	}

	var out bytes.Buffer
	if err := runThemeProbe(&out, d, false); err != nil {
		t.Fatalf("probe: %v", err)
	}
	got := out.String()
	for _, want := range []string{"#15191f", "dark", "cached"} {
		if !strings.Contains(got, want) {
			t.Errorf("output is missing %q:\n%s", want, got)
		}
	}

	// The point of caching: the answer is now what a render in this terminal
	// would use, and it is attributed to the probe rather than to a guess.
	detected := caps.Detect(caps.Options{Env: d.env, Home: d.home, Cache: d.cache})
	if detected.Appearance != caps.Dark || detected.AppearanceSource != caps.AppearanceFromOSC11 {
		t.Errorf("after probing, detection says %q from %q; want dark from the probe",
			detected.Appearance, detected.AppearanceSource)
	}
}

func TestThemeProbeNoCacheWritesNothing(t *testing.T) {
	d := testThemeDeps(t, map[string]string{"TERM": "xterm-256color"})
	d.probe = func(time.Duration) (paint.RGB, error) { return paint.RGB{R: 250, G: 250, B: 250}, nil }

	var out bytes.Buffer
	if err := runThemeProbe(&out, d, true); err != nil {
		t.Fatalf("probe: %v", err)
	}
	if !strings.Contains(out.String(), "light") {
		t.Errorf("a white background should read as light:\n%s", out.String())
	}
	dir := filepath.Join(d.home, "cache")
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		t.Errorf("--no-cache still wrote %d entries into %s", len(entries), dir)
	}
}

// A terminal that does not answer is the normal case in a multiplexer, and the
// contract is honest degradation, loudly reported (§7.2). Not an error exit,
// and not a silent one either.
func TestThemeProbeReportsSilence(t *testing.T) {
	d := testThemeDeps(t, map[string]string{
		"TMUX": "/tmp/tmux-501/default,1,0", "TERM": "screen-256color", "COLORFGBG": "15;0",
	})
	d.probe = func(time.Duration) (paint.RGB, error) {
		return paint.RGB{}, errors.New("terminal did not answer OSC 11 within 250ms")
	}

	var out bytes.Buffer
	if err := runThemeProbe(&out, d, false); err != nil {
		t.Fatalf("a terminal that says nothing is not an error: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"tmux",         // §7.2 requires saying so
		"appearance",   // and recommending the pin
		"no answer",    // what happened
		"falling back", // and what the user actually gets instead
		"COLORFGBG",    // which rung answered
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output is missing %q:\n%s", want, got)
		}
	}
}

func TestThemeProbeWithoutATerminal(t *testing.T) {
	d := testThemeDeps(t, map[string]string{"TERM": "xterm-256color"})
	d.probe = func(time.Duration) (paint.RGB, error) { return paint.RGB{}, caps.ErrNoTTY }

	var out bytes.Buffer
	if err := runThemeProbe(&out, d, false); err != nil {
		t.Fatalf("no tty is a fact, not a failure: %v", err)
	}
	if !strings.Contains(out.String(), "no terminal") {
		t.Errorf("output should say there was no terminal to ask:\n%s", out.String())
	}
}

func TestThemeListAndShow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir's variable on Windows
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("CLAUDE_READOUT_THEME", "dark")
	t.Setenv("COLORTERM", "truecolor")

	var out, errOut bytes.Buffer
	if code := run([]string{"theme", "list"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("theme list exited %d: %s", code, errOut.String())
	}
	list := out.String()
	if !strings.Contains(list, "* primer") {
		t.Errorf("the active palette should be marked:\n%s", list)
	}
	if !strings.Contains(list, "active: primer dark") {
		t.Errorf("list should say what is active and why:\n%s", list)
	}

	out.Reset()
	if code := run([]string{"theme", "show"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("theme show exited %d: %s", code, errOut.String())
	}
	show := out.String()
	for _, want := range []string{"primer / dark / truecolor", "danger fill", "#f85149", "\x1b[38;2;248;81;73m"} {
		if !strings.Contains(show, want) {
			t.Errorf("theme show is missing %q:\n%s", want, show)
		}
	}

	// The quantisation column is the point of the command on a terminal that
	// cannot render the palette as authored (§6.2).
	t.Setenv("COLORTERM", "")
	t.Setenv("TERM", "xterm-256color")
	out.Reset()
	if code := run([]string{"theme", "show"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("theme show exited %d: %s", code, errOut.String())
	}
	quantised := out.String()
	if !strings.Contains(quantised, "-> xterm 203") {
		t.Errorf("theme show should say what the danger fill was quantised to:\n%s", quantised)
	}
	if !strings.Contains(quantised, "\x1b[38;5;203m") {
		t.Errorf("theme show should paint with the quantised index:\n%s", quantised)
	}

	// --appearance shows the other palette without changing anything.
	out.Reset()
	if code := run([]string{"theme", "show", "--appearance", "light"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("theme show --appearance exited %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "primer / light /") {
		t.Errorf("--appearance was not honoured:\n%s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"theme", "show", "gruvbox"}, strings.NewReader(""), &out, &errOut); code == 0 {
		t.Error("an unknown palette should be an error, not a silent fallback")
	}
	if !strings.Contains(errOut.String(), "primer") {
		t.Errorf("the error should name what this build does have: %s", errOut.String())
	}
}

// A capability tool must not rewrite the machine it is diagnosing.
func TestThemeCommandsWriteNothingOutsideTheCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir's variable on Windows
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))

	var out, errOut bytes.Buffer
	for _, args := range [][]string{{"theme", "list"}, {"theme", "show"}} {
		if code := run(args, strings.NewReader(""), &out, &errOut); code != 0 {
			t.Fatalf("%v exited %d: %s", args, code, errOut.String())
		}
	}
	if _, err := os.Stat(filepath.Join(home, "config")); !os.IsNotExist(err) {
		t.Error("theme list/show created a config directory")
	}
	if _, err := os.Stat(filepath.Join(home, "cache")); !os.IsNotExist(err) {
		t.Error("theme list/show created a cache directory")
	}
}
