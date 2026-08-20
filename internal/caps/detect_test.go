package caps_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/paint"
)

func env(pairs map[string]string) caps.Env {
	return func(k string) (string, bool) {
		v, ok := pairs[k]
		return v, ok
	}
}

// detect runs the ladders against a fake environment and a filesystem that
// contains nothing. Both seams are closed deliberately: a detection test that
// can read the developer's own terminal preferences passes or fails according
// to which machine it runs on.
func detect(pairs map[string]string) caps.Detection {
	return caps.Detect(caps.Options{
		Env:      env(pairs),
		ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist },
	})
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
		got := detect(map[string]string{"NO_COLOR": value})
		if got.Depth != caps.NoColor {
			t.Errorf("NO_COLOR=%q gave depth %q, want %q", value, got.Depth, caps.NoColor)
		}
	}
	// Without NO_COLOR the rest of §6.2's ladder decides. An environment with
	// nothing in it at all reaches rung 5, where an unset TERM means no colour.
	if got := detect(map[string]string{"COLORTERM": "truecolor"}); got.Depth != caps.TrueColor {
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
		got := detect(map[string]string{"CLAUDE_READOUT_THEME": tc.value})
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
			got := detect(tc.env)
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

// hexOf is the spelling the tests compare background colours in.
func hexOf(c paint.RGB) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// §7.2 singles out tmux and screen: OSC 11 may be swallowed there or answered
// by the multiplexer rather than by the terminal. doctor is required to say so,
// which means detection has to report it.
func TestMultiplexerDetection(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"TMUX", map[string]string{"TMUX": "/tmp/tmux-501/default,1234,0"}, "tmux"},
		{"STY", map[string]string{"STY": "1234.pts-0.host"}, "screen"},
		{"TERM=screen", map[string]string{"TERM": "screen-256color"}, "screen"},
		{"TERM=tmux", map[string]string{"TERM": "tmux-256color"}, "tmux"},
		{"a plain terminal", map[string]string{"TERM": "xterm-256color"}, ""},
		{"empty STY is not a session", map[string]string{"STY": ""}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := detect(tc.env).Multiplexer; got != tc.want {
				t.Errorf("Multiplexer = %q, want %q", got, tc.want)
			}
		})
	}
}
