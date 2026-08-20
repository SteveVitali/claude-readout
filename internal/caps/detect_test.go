package caps_test

import (
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
)

func env(pairs map[string]string) caps.Env {
	return func(k string) (string, bool) {
		v, ok := pairs[k]
		return v, ok
	}
}

func TestDefault(t *testing.T) {
	d := caps.Default()
	if d.Appearance != caps.Dark || d.Depth != caps.TrueColor ||
		d.Tier != caps.Unicode || d.Width != 100 {
		t.Errorf("Default() = %+v", d)
	}
}

// NO_COLOR is absolute: any value, including the empty string (§6.2 rung 1).
func TestNoColorIsAbsolute(t *testing.T) {
	for _, value := range []string{"", "0", "false", "1", "no"} {
		got := caps.Detect(env(map[string]string{"NO_COLOR": value}))
		if got.Depth != caps.NoColor {
			t.Errorf("NO_COLOR=%q gave depth %q, want %q", value, got.Depth, caps.NoColor)
		}
	}
	if got := caps.Detect(env(nil)); got.Depth != caps.TrueColor {
		t.Errorf("unset NO_COLOR gave depth %q, want %q", got.Depth, caps.TrueColor)
	}
}

func TestAppearanceOverride(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  caps.Appearance
	}{
		{"light", caps.Light},
		{"dark", caps.Dark},
		{"", caps.Dark},
		{"chartreuse", caps.Dark},
	} {
		got := caps.Detect(env(map[string]string{"CLAUDE_READOUT_THEME": tc.value}))
		if got.Appearance != tc.want {
			t.Errorf("CLAUDE_READOUT_THEME=%q gave %q, want %q", tc.value, got.Appearance, tc.want)
		}
	}
}

// §6.4's ladder, and the rung that answered — doctor reports it because a
// wrong width is the difference between an elegant line and a wrapped one.
func TestWidthLadder(t *testing.T) {
	for _, tc := range []struct {
		name       string
		env        map[string]string
		wantWidth  int
		wantSource caps.WidthSource
	}{
		{"env wins", map[string]string{"CLAUDE_READOUT_WIDTH": "133", "COLUMNS": "80"}, 133, caps.WidthFromEnv},
		{"columns next", map[string]string{"COLUMNS": "80"}, 80, caps.WidthFromColumns},
		{"garbage falls through", map[string]string{"CLAUDE_READOUT_WIDTH": "wide", "COLUMNS": "80"}, 80, caps.WidthFromColumns},
		{"zero falls through", map[string]string{"CLAUDE_READOUT_WIDTH": "0", "COLUMNS": "80"}, 80, caps.WidthFromColumns},
		{"negative falls through", map[string]string{"COLUMNS": "-5"}, 100, caps.WidthFromDefault},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := caps.Detect(env(tc.env))
			if got.Width != tc.wantWidth {
				t.Errorf("width = %d, want %d", got.Width, tc.wantWidth)
			}
			// The ioctl rung may answer on a developer machine with a tty, so
			// only assert the source when the ladder resolved before it.
			if tc.wantSource != caps.WidthFromDefault && got.WidthSource != tc.wantSource {
				t.Errorf("source = %q, want %q", got.WidthSource, tc.wantSource)
			}
		})
	}
}

func TestParseAppearance(t *testing.T) {
	if a, ok := caps.ParseAppearance("light"); !ok || a != caps.Light {
		t.Errorf(`ParseAppearance("light") = %q, %v`, a, ok)
	}
	if _, ok := caps.ParseAppearance("Dark"); ok {
		t.Error("appearance parsing should be exact, not case-insensitive")
	}
}
