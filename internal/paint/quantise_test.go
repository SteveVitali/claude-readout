package paint_test

import (
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/theme"
)

// §6.2 says quantisation is unit-tested against a fixed table. This is that
// table, and it is written out by hand rather than generated: a table
// generated from the implementation would agree with it whatever it did.

func TestIndex256FixedTable(t *testing.T) {
	for _, tc := range []struct {
		name  string
		color paint.RGB
		want  uint8
	}{
		// The palette's own colours, which are the ones that matter.
		{"dark accent (orange)", paint.RGB{R: 240, G: 136, B: 62}, 209},
		{"dark good fill", paint.RGB{R: 63, G: 185, B: 80}, 71},
		{"dark warn fill", paint.RGB{R: 210, G: 153, B: 34}, 172},
		{"dark danger fill", paint.RGB{R: 248, G: 81, B: 73}, 203},
		{"dark location", paint.RGB{R: 121, G: 192, B: 255}, 111},
		{"dark track", paint.RGB{R: 74, G: 84, B: 96}, 240},
		{"light good fill", paint.RGB{R: 26, G: 127, B: 55}, 29},
		{"light warn fill", paint.RGB{R: 176, G: 120, B: 0}, 136},
		{"light danger fill", paint.RGB{R: 207, G: 34, B: 46}, 160},

		// The corners and the two ramps.
		{"black", paint.RGB{}, 16},
		{"white", paint.RGB{R: 255, G: 255, B: 255}, 231},
		{"pure red", paint.RGB{R: 255}, 196},
		{"pure green", paint.RGB{G: 255}, 46},
		{"pure blue", paint.RGB{B: 255}, 21},
		// The cube's first step is 95, not 51, so a dark grey is nearer the
		// greyscale ramp than the cube. Getting this wrong is the classic
		// quantiser bug and it shows up as banding in the meter track.
		{"dark grey prefers the ramp", paint.RGB{R: 40, G: 40, B: 40}, 235},
		{"mid grey prefers the ramp", paint.RGB{R: 128, G: 128, B: 128}, 244},
		{"a cube corner is exact", paint.RGB{R: 95, G: 175, B: 215}, 74},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := paint.Index256(tc.color); got != tc.want {
				t.Errorf("Index256(%v) = %d, want %d (that index is %v)",
					tc.color, got, tc.want, paint.Color256(got))
			}
		})
	}
}

// Index256 must never return one of the first sixteen: those are whatever the
// user's theme says they are, so "nearest" is not computable for them.
func TestIndex256NeverReturnsATerminalColour(t *testing.T) {
	for r := 0; r < 256; r += 17 {
		for g := 0; g < 256; g += 17 {
			for b := 0; b < 256; b += 17 {
				c := paint.RGB{R: uint8(r), G: uint8(g), B: uint8(b)}
				if i := paint.Index256(c); i < 16 {
					t.Fatalf("Index256(%v) = %d, which is a theme-dependent colour", c, i)
				}
			}
		}
	}
}

func TestIndex16FixedTable(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   uint8
		want uint8
	}{
		// The first sixteen are the identity: an index that already names an
		// ANSI colour keeps naming it.
		{"black stays black", 0, 0},
		{"red stays red", 1, 1},
		{"bright red stays bright red", 9, 9},
		{"white stays white", 15, 15},

		// The heat ramp. This is the row §6.2 wrote the hand-pinned map for.
		{"good fill -> green", 71, 2},
		{"good text -> bright green", 77, 10},
		{"warn fill -> bright yellow", 172, 11},
		{"warn text -> bright yellow", 179, 11},
		{"danger fill -> bright red", 203, 9},
		{"danger text -> bright red", 209, 9},
		{"light good fill -> green", 29, 2},
		{"light warn fill -> yellow", 136, 3},
		{"light danger fill -> bright red", 160, 9},
		{"light danger text -> red", 124, 1},

		// The greys, which carry the path's dim/normal/emphasis ramp.
		{"track -> bright black", 240, 8},
		{"muted -> bright black", 102, 8},
		{"secondary -> white", 250, 7},
		{"primary -> bright white", 255, 15},
		{"near-black -> black", 235, 0},

		{"location -> bright blue", 111, 12},
		{"light location -> blue", 25, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := paint.Index16(tc.in); got != tc.want {
				t.Errorf("Index16(%d) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}

// The reason the 256-to-16 map is hand-pinned rather than computed: the heat
// ramp has to survive as green, yellow, red. This asserts it over the whole
// palette rather than over the individual indices above, so a future palette
// change is checked too.
func TestHeatRampSurvivesSixteenColours(t *testing.T) {
	for _, p := range []struct {
		name    string
		palette theme.Palette
	}{
		{"dark", theme.Dark},
		{"light", theme.Light},
	} {
		t.Run(p.name, func(t *testing.T) {
			for _, level := range []struct {
				name string
				heat theme.Heat
				want []uint8 // the ANSI colours that still read as this level
			}{
				{"good", p.palette.Good, []uint8{2, 10}},
				{"warn", p.palette.Warn, []uint8{3, 11}},
				{"danger", p.palette.Danger, []uint8{1, 9}},
			} {
				for _, part := range []struct {
					what  string
					color paint.RGB
				}{{"fill", level.heat.Fill}, {"text", level.heat.Text}} {
					got := paint.Quantise(part.color, paint.Indexed16)
					if !contains(level.want, got) {
						t.Errorf("%s %s quantised to ANSI %d, want one of %v: "+
							"the heat ramp has drifted off green/yellow/red",
							level.name, part.what, got, level.want)
					}
				}
			}
		})
	}
}

func contains(xs []uint8, x uint8) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// The bytes on the wire, per depth. A painter that quantises correctly and
// then writes the wrong escape is still a broken terminal.
func TestPainterEmitsTheRightSGRPerMode(t *testing.T) {
	orange := paint.RGB{R: 240, G: 136, B: 62}
	for _, tc := range []struct {
		mode paint.Mode
		want string
	}{
		{paint.TrueColor, "\x1b[38;2;240;136;62mx\x1b[0m"},
		{paint.Indexed256, "\x1b[38;5;209mx\x1b[0m"},
		{paint.Indexed16, "\x1b[91mx\x1b[0m"},
		{paint.Off, "x"},
	} {
		if got := (paint.Painter{Mode: tc.mode}).Paint("x", orange); got != tc.want {
			t.Errorf("mode %d: Paint = %q, want %q", tc.mode, got, tc.want)
		}
	}

	// Bold is the model marker, and it survives every depth.
	for _, tc := range []struct {
		mode paint.Mode
		want string
	}{
		{paint.TrueColor, "\x1b[1;38;2;240;136;62mx\x1b[0m"},
		{paint.Indexed256, "\x1b[1;38;5;209mx\x1b[0m"},
		{paint.Indexed16, "\x1b[1;91mx\x1b[0m"},
		{paint.Off, "x"},
	} {
		if got := (paint.Painter{Mode: tc.mode}).Bold("x", orange); got != tc.want {
			t.Errorf("mode %d: Bold = %q, want %q", tc.mode, got, tc.want)
		}
	}
}

// The sixteen-colour branch uses 30-37 and 90-97 rather than 38;5;n, because
// the terminals that only have sixteen colours are exactly the ones that do
// not implement the indexed form.
func TestIndexed16UsesTheBaseParameters(t *testing.T) {
	p := paint.Painter{Mode: paint.Indexed16}
	for i := 0; i < 256; i++ {
		got := p.Paint("x", paint.Color256(uint8(i)))
		if strings.Contains(got, "38;5;") {
			t.Fatalf("index %d produced an indexed escape: %q", i, got)
		}
	}
	if got := p.Paint("x", paint.RGB{}); got != "\x1b[30mx\x1b[0m" {
		t.Errorf("black = %q, want the 30 parameter", got)
	}
	if got := p.Paint("x", paint.RGB{R: 255, G: 255, B: 255}); got != "\x1b[97mx\x1b[0m" {
		t.Errorf("white = %q, want the 97 parameter", got)
	}
}

// Width is measured from uncoloured text (§13.1), so no depth may change what
// the painter wraps.
func TestQuantisationNeverChangesTheText(t *testing.T) {
	const text = "ctx ████▒▒▒▒▒▒  34%"
	for _, m := range []paint.Mode{paint.Off, paint.TrueColor, paint.Indexed256, paint.Indexed16} {
		got := (paint.Painter{Mode: m}).Paint(text, paint.RGB{R: 1, G: 2, B: 3})
		if !strings.Contains(got, text) {
			t.Errorf("mode %d changed the text: %q", m, got)
		}
	}
}
