package caps_test

import (
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/paint"
)

// §6.2's ladder, rung by rung, including each rung losing to the one above it.
func TestDepthLadder(t *testing.T) {
	for _, tc := range []struct {
		name       string
		env        map[string]string
		want       caps.Depth
		wantSource caps.DepthSource
	}{
		{
			name:       "COLORTERM truecolor",
			env:        map[string]string{"COLORTERM": "truecolor", "TERM": "xterm"},
			want:       caps.TrueColor,
			wantSource: caps.DepthFromColorTerm,
		},
		{
			name:       "COLORTERM 24bit",
			env:        map[string]string{"COLORTERM": "24bit", "TERM": "xterm-256color"},
			want:       caps.TrueColor,
			wantSource: caps.DepthFromColorTerm,
		},
		{
			// Some terminals set COLORTERM to something that is not a claim of
			// depth. It is not an answer, so the ladder continues.
			name:       "COLORTERM with anything else falls through",
			env:        map[string]string{"COLORTERM": "1", "TERM": "xterm-256color"},
			want:       caps.Depth256,
			wantSource: caps.DepthFromTerm,
		},
		{
			name:       "TERM says 256color",
			env:        map[string]string{"TERM": "screen-256color"},
			want:       caps.Depth256,
			wantSource: caps.DepthFromTerm,
		},
		{
			name:       "an ordinary TERM is sixteen colours",
			env:        map[string]string{"TERM": "xterm"},
			want:       caps.Depth16,
			wantSource: caps.DepthFromTerm,
		},
		{
			name:       "TERM=dumb is no colour",
			env:        map[string]string{"TERM": "dumb"},
			want:       caps.NoColor,
			wantSource: caps.DepthFromTermDumb,
		},
		{
			// The rung most likely to surprise: a status line is spawned by
			// another program and can inherit an environment with no TERM in
			// it. §6.2 is deliberate that this means no colour rather than a
			// guess, and doctor is required to say which rung answered.
			name:       "an unset TERM is no colour",
			env:        map[string]string{},
			want:       caps.NoColor,
			wantSource: caps.DepthFromTermDumb,
		},
		{
			name:       "an empty TERM is no colour",
			env:        map[string]string{"TERM": ""},
			want:       caps.NoColor,
			wantSource: caps.DepthFromTermDumb,
		},
		{
			name:       "the environment override outranks the probes",
			env:        map[string]string{"COLORTERM": "truecolor", caps.EnvColorDepth: "16"},
			want:       caps.Depth16,
			wantSource: caps.DepthFromEnv,
		},
		{
			name:       "NO_COLOR outranks everything",
			env:        map[string]string{"COLORTERM": "truecolor", caps.EnvColorDepth: "truecolor", "NO_COLOR": "1"},
			want:       caps.NoColor,
			wantSource: caps.DepthFromNoColor,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := detect(tc.env)
			if got.Depth != tc.want {
				t.Errorf("depth = %q, want %q", got.Depth, tc.want)
			}
			if got.DepthSource != tc.wantSource {
				t.Errorf("source = %q, want %q", got.DepthSource, tc.wantSource)
			}
		})
	}
}

// A config pin outranks the detected depth — except against NO_COLOR, which is
// absolute (§6.2 rung 1, §13.2).
func TestDepthPinAndNoColor(t *testing.T) {
	pinned := detect(map[string]string{"TERM": "xterm"}).Apply(caps.Override{Depth: "truecolor"})
	if pinned.Depth != caps.TrueColor || pinned.DepthSource != caps.DepthFromConfig {
		t.Errorf("pin gave %q from %q, want truecolor from config", pinned.Depth, pinned.DepthSource)
	}

	forced := detect(map[string]string{"NO_COLOR": "", "COLORTERM": "truecolor"}).
		Apply(caps.Override{Depth: "truecolor"})
	if forced.Depth != caps.NoColor {
		t.Errorf("NO_COLOR was overridden by config: depth = %q", forced.Depth)
	}
}

// The one place detection's vocabulary meets the painter's.
func TestPaintMode(t *testing.T) {
	for _, tc := range []struct {
		depth caps.Depth
		want  paint.Mode
	}{
		{caps.TrueColor, paint.TrueColor},
		{caps.Depth256, paint.Indexed256},
		{caps.Depth16, paint.Indexed16},
		{caps.NoColor, paint.Off},
		{caps.Depth("nonsense"), paint.Off},
	} {
		if got := tc.depth.PaintMode(); got != tc.want {
			t.Errorf("Depth(%q).PaintMode() = %d, want %d", tc.depth, got, tc.want)
		}
	}
}
