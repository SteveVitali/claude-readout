package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/sample"
)

// §9's `preview`, driven end to end.
//
// It reads a config and a cache and writes nothing, so these run against a
// temporary config directory purely so that the developer's own config cannot
// change what the assertions see.

func testPreviewDeps(t *testing.T, env map[string]string) themeDeps {
	t.Helper()
	root := t.TempDir()
	base := map[string]string{
		"TERM":            "xterm-256color",
		"COLORTERM":       "truecolor",
		"COLUMNS":         "120",
		"XDG_CONFIG_HOME": filepath.Join(root, "config"),
		"XDG_CACHE_HOME":  filepath.Join(root, "cache"),
	}
	for k, v := range env {
		base[k] = v
	}
	return themeDeps{
		env:     func(k string) (string, bool) { v, ok := base[k]; return v, ok },
		home:    filepath.Join(root, "home"),
		cache:   cache.NewDir(filepath.Join(root, "cache", "claude-readout")),
		getwd:   func() (string, error) { return root, nil },
		globals: &globals{},
	}
}

func drawn(t *testing.T, o previewOptions, env map[string]string) string {
	t.Helper()
	var out bytes.Buffer
	if err := runPreview(&out, testPreviewDeps(t, env), o); err != nil {
		t.Fatalf("preview %+v: %v", o, err)
	}
	return out.String()
}

// With no flags at all, a preview is what `render` would draw here: the
// detected width, the detected appearance, every built-in session.
func TestPreviewDefaults(t *testing.T) {
	got := drawn(t, previewOptions{}, nil)
	for _, s := range sample.Sessions() {
		if !strings.Contains(got, s.Name+" — ") {
			t.Errorf("no %s session in:\n%s", s.Name, got)
		}
	}
	if !strings.Contains(got, "width 120") {
		t.Errorf("not drawn at the detected width:\n%s", got)
	}
}

func TestPreviewAllThemes(t *testing.T) {
	got := drawn(t, previewOptions{allThemes: true, state: "nominal"}, nil)
	for _, want := range []string{"primer · dark", "primer · light"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	// --state narrows it to one session, in both themes.
	if strings.Contains(got, "pressure — ") {
		t.Errorf("--state did not narrow the output:\n%s", got)
	}
}

func TestPreviewWidths(t *testing.T) {
	got := drawn(t, previewOptions{widths: []int{60, 200}, state: "pressure"}, nil)
	for _, want := range []string{"width 60 (budget 56)", "width 200 (budget 196)"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "width 120") {
		t.Errorf("--width did not replace the detected width:\n%s", got)
	}
}

// §6.3's tiers, which is what makes "I don't have a Nerd Font" a question
// somebody can answer for themselves before installing one.
func TestPreviewGlyphs(t *testing.T) {
	ascii := drawn(t, previewOptions{glyphs: "ascii", state: "pressure"}, nil)
	if !strings.Contains(ascii, "· ascii ·") {
		t.Errorf("the heading does not name the tier:\n%s", ascii)
	}
	for _, r := range []string{"█", "▒", "│", "◆", "…"} {
		if strings.Contains(ascii, r) {
			t.Errorf("the ascii tier drew %q:\n%s", r, ascii)
		}
	}
	extended := drawn(t, previewOptions{glyphs: "extended", state: "pressure"}, nil)
	if ascii == extended {
		t.Error("the tier made no difference")
	}
}

// Every flag that takes a name rejects one it does not know, and says what it
// does know.
func TestPreviewRejectsUnknownValues(t *testing.T) {
	for _, tc := range []struct {
		o    previewOptions
		want string
	}{
		{previewOptions{state: "chaos"}, "cold"},
		{previewOptions{glyphs: "emoji"}, "nerdfont"},
		{previewOptions{widths: []int{10}}, "outside"},
		{previewOptions{widths: []int{5000}}, "outside"},
	} {
		var out bytes.Buffer
		err := runPreview(&out, testPreviewDeps(t, nil), tc.o)
		if err == nil {
			t.Errorf("%+v was accepted", tc.o)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: error %q does not mention %q", tc.o, err, tc.want)
		}
		if out.Len() > 0 {
			t.Errorf("%+v printed something before failing: %q", tc.o, out.String())
		}
	}
}

// NO_COLOR reaches a preview the same way it reaches a render, and it is
// absolute (§6.2 rung 1, §13.2).
func TestPreviewHonoursNoColor(t *testing.T) {
	got := drawn(t, previewOptions{}, map[string]string{"NO_COLOR": "1"})
	if strings.Contains(got, "\x1b[") {
		t.Errorf("escapes under NO_COLOR:\n%q", got)
	}
}

// A preview reads the cache `init` and `doctor` fill, which is what makes it
// show the same thing the status line will show (§6.1 rung 2).
func TestPreviewUsesTheCachedCapabilities(t *testing.T) {
	d := testPreviewDeps(t, nil)
	if err := caps.CacheTier(d.cache, d.env, caps.ASCII); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runPreview(&out, d, previewOptions{state: "nominal"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "· ascii ·") {
		t.Errorf("the cached tier was not used:\n%s", out.String())
	}
}
