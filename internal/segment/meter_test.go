package segment

import (
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/theme"
)

func plainStyle() Style {
	return Style{Caps: caps.Default(), Palette: theme.Dark, Painter: paint.Painter{}}
}

// One glyph per meter: consumed and unconsumed cells are the same character in
// different colours, so a bar can never be drawn from two fonts (§13 rule 2).
func TestMeterUsesOneGlyphPair(t *testing.T) {
	st := plainStyle()
	for pct := 0.0; pct <= 100.0; pct += 0.7 {
		got := st.meter(pct, BarContext)
		for _, r := range got {
			if string(r) != Block && string(r) != Shade {
				t.Fatalf("meter(%v) contains %q; only %q and %q are allowed", pct, string(r), Block, Shade)
			}
		}
		if n := len([]rune(got)); n != BarContext {
			t.Fatalf("meter(%v) drew %d cells, want %d", pct, n, BarContext)
		}
	}
}

func TestMeterExtremes(t *testing.T) {
	st := plainStyle()
	for _, tc := range []struct {
		pct  float64
		want string
	}{
		{0, strings.Repeat(Shade, 14)},
		{100, strings.Repeat(Block, 14)},
		// Out-of-range readings are clamped rather than overflowing the bar.
		{-50, strings.Repeat(Shade, 14)},
		{250, strings.Repeat(Block, 14)},
	} {
		if got := st.meter(tc.pct, BarContext); got != tc.want {
			t.Errorf("meter(%v) = %q, want %q", tc.pct, got, tc.want)
		}
	}
}

// The boundary cell keeps sub-cell resolution: 3% of a 1M window still moves
// something. Below the threshold it is not drawn at all, so a nearly-empty
// meter does not show a permanent stub.
func TestMeterBoundaryCell(t *testing.T) {
	st := plainStyle()
	// 0.2% of 14 cells is 0.028 of a cell: under the threshold.
	if got, want := st.meter(0.2, BarContext), strings.Repeat(Shade, 14); got != want {
		t.Errorf("meter(0.2) = %q, want %q", got, want)
	}
	// 34.1% of 14 cells is 4.77: four full cells, then a boundary cell.
	if got, want := st.meter(34.1, BarContext),
		strings.Repeat(Block, 4)+strings.Repeat(Shade, 10); got != want {
		t.Errorf("meter(34.1) = %q, want %q", got, want)
	}
}

// A NaN reading must render as empty rather than as an implementation-defined
// number of cells.
func TestMeterSurvivesNaN(t *testing.T) {
	st := plainStyle()
	nan := math_NaN()
	if got, want := st.meter(nan, BarContext), strings.Repeat(Shade, 14); got != want {
		t.Errorf("meter(NaN) = %q, want %q", got, want)
	}
}

func math_NaN() float64 {
	var zero float64
	return zero / zero
}
