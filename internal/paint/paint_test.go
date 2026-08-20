package paint_test

import (
	"math"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/paint"
)

func TestPaintEmitsTruecolorSGR(t *testing.T) {
	p := paint.Painter{Mode: paint.TrueColor}
	c := paint.RGB{R: 240, G: 136, B: 62}
	if got, want := p.Paint("x", c), "\x1b[38;2;240;136;62mx\x1b[0m"; got != want {
		t.Errorf("Paint = %q, want %q", got, want)
	}
	if got, want := p.Bold("x", c), "\x1b[1;38;2;240;136;62mx\x1b[0m"; got != want {
		t.Errorf("Bold = %q, want %q", got, want)
	}
	if got, want := p.Paint("", c), "\x1b[38;2;240;136;62m\x1b[0m"; got != want {
		t.Errorf("Paint(empty) = %q, want %q", got, want)
	}
}

// A disabled painter must return the text untouched — not a stripped escape
// sequence, and not a reset. NO_COLOR means no bytes (§6.2 rung 1).
func TestPaintDisabledIsPassthrough(t *testing.T) {
	p := paint.Painter{}
	for _, s := range []string{"", "x", "█▒│", "already \x1b[0m escaped"} {
		if got := p.Paint(s, paint.RGB{R: 1, G: 2, B: 3}); got != s {
			t.Errorf("Paint(%q) = %q, want passthrough", s, got)
		}
		if got := p.Bold(s, paint.RGB{R: 1, G: 2, B: 3}); got != s {
			t.Errorf("Bold(%q) = %q, want passthrough", s, got)
		}
	}
}

func TestRoundToEvenMatchesPythonRound(t *testing.T) {
	// The reference implementation is Python, whose round() breaks ties to
	// even. These are the cases where rounding half away from zero would give
	// a different digit on the status line.
	for _, tc := range []struct {
		in   float64
		want int
	}{
		{0.5, 0}, {1.5, 2}, {2.5, 2}, {3.5, 4}, {-0.5, 0}, {-1.5, -2}, {-2.5, -2},
		{23.5, 24}, {24.5, 24}, {34.1, 34}, {99.5, 100}, {100.0, 100}, {0, 0},
	} {
		if got := paint.RoundToEven(tc.in); got != tc.want {
			t.Errorf("RoundToEven(%v) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

// A payload that says nothing useful must not produce an
// implementation-defined integer conversion.
func TestRoundToEvenSurvivesNonFinite(t *testing.T) {
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got := paint.RoundToEven(f); got != 0 {
			t.Errorf("RoundToEven(%v) = %d, want 0", f, got)
		}
	}
}

func TestBlend(t *testing.T) {
	track := paint.RGB{R: 74, G: 84, B: 96}
	fill := paint.RGB{R: 63, G: 185, B: 80}
	for _, tc := range []struct {
		frac float64
		want paint.RGB
	}{
		{0, track},
		{1, fill},
		{0.774, paint.RGB{R: 65, G: 162, B: 84}}, // the corpus's 34.1% boundary cell
	} {
		if got := paint.Blend(track, fill, tc.frac); got != tc.want {
			t.Errorf("Blend(frac=%v) = %+v, want %+v", tc.frac, got, tc.want)
		}
	}
}

// Blend must not depend on whether the compiler fuses the multiply and the
// add: a fused multiply-add drops an intermediate rounding and changes the
// byte. This asserts the two-step result explicitly.
func TestBlendIsNotFused(t *testing.T) {
	// The exact fraction a 45% context meter produces over 14 cells, written
	// as a literal so that the expression computing it cannot itself be fused
	// by the compiler running this test.
	const frac = 0.2999999999999998223643160599749535322189331054687500
	if got, want := paint.Blend(paint.RGB{R: 154, G: 167, B: 180}, paint.RGB{R: 26, G: 127, B: 55}, frac),
		(paint.RGB{R: 116, G: 155, B: 143}); got != want {
		t.Errorf("Blend = %+v, want %+v (an FMA would give B=142)", got, want)
	}
}
