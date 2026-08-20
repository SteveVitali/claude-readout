package paint

// Quantisation (§6.2). Palettes are authored once in truecolor and quantised
// down, so there is exactly one set of colour decisions in the program and the
// narrower terminals inherit them rather than getting a second, divergent
// palette that nobody looks at.
//
// Two steps, and they are deliberately different in kind:
//
//   - **24-bit to xterm-256** is arithmetic: nearest neighbour by squared
//     Euclidean distance over the 6x6x6 cube and the 24-step greyscale ramp.
//     216+24 candidates is close enough to the source that a mechanical rule
//     does not visibly lie.
//   - **256 to 16** is a hand-pinned table, because at sixteen colours a
//     mechanical rule does lie. Plain nearest-neighbour sends the amber fill to
//     white and the salmon danger fill to grey: the heat ramp stops being
//     green/yellow/red, which is the one thing about the design that has to
//     survive (§13 rule 1). The table below is a literal so a reviewer can see
//     every entry, and Table16 pins it in a test.

// Mode is how much colour the painter may emit. It mirrors caps.Depth, which
// is the detection-side name for the same axis; the two are kept separate so
// this package stays free of the detection ladders and can be tested with
// nothing but a colour and an expected byte string.
//
// Off is the zero value: a Painter nobody configured emits no colour, which is
// the safe direction to fail.
type Mode uint8

const (
	Off Mode = iota
	TrueColor
	Indexed256
	Indexed16
)

// Index256 is the nearest xterm-256 index to c, searching the 6x6x6 colour
// cube (16-231) and the greyscale ramp (232-255).
//
// The first sixteen indices are deliberately not candidates: they are whatever
// the user's terminal theme says they are, so "nearest" cannot be computed for
// them and a palette that quantised into them would change colour with the
// theme. The 16-colour step below is where that trade is made consciously.
func Index256(c RGB) uint8 {
	best, bestDist := uint8(16), 1<<31-1
	for i := 16; i < 256; i++ {
		d := squaredDistance(c, Color256(uint8(i)))
		if d < bestDist {
			best, bestDist = uint8(i), d
		}
	}
	return best
}

// Index16 maps an xterm-256 index onto the sixteen ANSI colours.
func Index16(i256 uint8) uint8 { return table16[i256] }

// Quantise returns the index that represents c in mode. It is meaningless for
// TrueColor and Off, which do not use indices; the painter switches on the
// mode before it asks.
func Quantise(c RGB, m Mode) uint8 {
	i := Index256(c)
	if m == Indexed16 {
		return Index16(i)
	}
	return i
}

// Color256 is the RGB value of an xterm-256 index.
//
// Indices 0-15 are the terminal's own, and no program can know them; the
// values returned here are the xterm defaults, and they exist so that a
// contrast test and `theme show` have something concrete to reason about.
// Nothing in the render path depends on them.
func Color256(i uint8) RGB {
	switch {
	case i < 16:
		return base16[i]
	case i < 232:
		n := int(i) - 16
		return RGB{R: cubeLevels[n/36], G: cubeLevels[(n/6)%6], B: cubeLevels[n%6]}
	default:
		v := uint8((int(i)-232)*10 + 8)
		return RGB{R: v, G: v, B: v}
	}
}

// cubeLevels are the six values each channel of the 6x6x6 cube takes. They are
// not evenly spaced: xterm's first step is 95, not 51.
var cubeLevels = [6]uint8{0, 95, 135, 175, 215, 255}

// base16 is xterm's rendering of the sixteen ANSI colours. Nominal only: a
// terminal is free to draw "red" however it likes, which is exactly why the
// 256-to-16 map is pinned by hue family rather than by measured distance.
var base16 = [16]RGB{
	{R: 0, G: 0, B: 0}, {R: 205, G: 0, B: 0}, {R: 0, G: 205, B: 0}, {R: 205, G: 205, B: 0},
	{R: 0, G: 0, B: 238}, {R: 205, G: 0, B: 205}, {R: 0, G: 205, B: 205}, {R: 229, G: 229, B: 229},
	{R: 127, G: 127, B: 127}, {R: 255, G: 0, B: 0}, {R: 0, G: 255, B: 0}, {R: 255, G: 255, B: 0},
	{R: 92, G: 92, B: 255}, {R: 255, G: 0, B: 255}, {R: 0, G: 255, B: 255}, {R: 255, G: 255, B: 255},
}

func squaredDistance(a, b RGB) int {
	dr, dg, db := int(a.R)-int(b.R), int(a.G)-int(b.G), int(a.B)-int(b.B)
	return dr*dr + dg*dg + db*db
}

// table16 is the hand-pinned 256-to-16 map (§6.2).
//
// How to read it, and how it was pinned:
//
//   - The first sixteen entries are the identity. An index that already names
//     an ANSI colour keeps naming it; quantising it by its nominal RGB would
//     turn "red" into "bright red" on the strength of a value xterm made up.
//   - Everything else is classified by hue family, with the family boundaries
//     chosen so the palette's own colours land where the design says they must:
//     green stays green, amber stays yellow, salmon stays red. Two boundaries
//     were moved by hand to make that true. The green sector runs to 170
//     degrees rather than the textbook 160, because the light palette's green
//     fill sits at 162 degrees and a textbook boundary made it *cyan*. The
//     desaturated band splits at 0.55 relative luminance rather than 0.45,
//     because the dark palette's muted grey sits at 0.53 and the higher split
//     is what keeps it distinct from secondary text one step above it.
//   - A colour with little saturation becomes one of the four greys
//     (black, bright black, white, bright white) by luminance, which is what
//     preserves the path's three-level dim/normal/emphasis ramp (§13 rule 7).
//
// The consequence worth stating out loud: sixteen colours is fewer than this
// palette needs. The dark accent (an orange) and the dark danger text (a
// salmon) are already the same index at 256 and stay the same at 16, so the
// model marker reads as "red" in a 16-colour terminal. It stays distinguishable
// because the model marker is the one bold thing on the line (§13 rule 1), but
// it is a real loss and `doctor` is where a user should hear about it.
var table16 = [256]uint8{
	// 0-15: the terminal's own colours, kept as themselves.
	0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15,
	// 16-231: the 6x6x6 cube, by hue family.
	0, 4, 4, 4, 12, 12, 2, 6, 6, 4, 12, 12, 2, 2, 6, 6,
	12, 12, 2, 2, 2, 6, 14, 14, 10, 10, 10, 10, 14, 14, 10, 10,
	10, 10, 14, 14, 1, 5, 5, 5, 12, 12, 3, 8, 4, 4, 12, 12,
	2, 2, 6, 4, 12, 12, 2, 2, 2, 6, 12, 12, 10, 10, 10, 10,
	14, 14, 10, 10, 10, 10, 10, 14, 1, 5, 5, 5, 13, 13, 3, 1,
	5, 5, 12, 12, 3, 3, 8, 8, 12, 12, 3, 2, 7, 7, 12, 12,
	10, 10, 10, 10, 14, 12, 10, 10, 10, 10, 10, 14, 1, 5, 5, 5,
	13, 13, 3, 1, 1, 5, 13, 13, 3, 3, 7, 7, 13, 12, 3, 3,
	7, 7, 7, 12, 11, 10, 10, 7, 7, 12, 10, 10, 10, 10, 10, 14,
	9, 9, 13, 13, 13, 13, 11, 9, 9, 13, 13, 13, 11, 11, 9, 9,
	13, 13, 11, 11, 11, 7, 7, 13, 11, 11, 11, 7, 7, 15, 11, 10,
	10, 10, 15, 15, 9, 9, 13, 13, 13, 13, 11, 9, 9, 9, 13, 13,
	11, 9, 9, 9, 13, 13, 11, 11, 11, 9, 9, 13, 11, 11, 11, 11,
	15, 15, 11, 11, 11, 11, 15, 15,
	// 232-255: the greyscale ramp.
	0, 0, 0, 0, 8, 8, 8, 8,
	8, 8, 8, 8, 8, 8, 7, 7, 7, 7, 7, 7, 7, 15, 15, 15,
}
