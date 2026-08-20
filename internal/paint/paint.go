// Package paint is the only stage that knows about ANSI (§5.2). Every other
// stage deals in plain text, which is what makes golden-file testing across
// capability profiles tractable and keeps the width arithmetic honest: width is
// measured from uncoloured text only (§13.1), so adding a colour can never
// desync the layout.
package paint

import "strconv"

// RGB is a 24-bit colour. Palettes are authored once in truecolor and
// quantised down for narrower terminals (§6.2); the quantiser lands with the
// colour-depth work, so this package emits truecolor SGR only.
type RGB struct{ R, G, B uint8 }

// Reset ends an SGR sequence. It is exported because a truncated line has to
// be able to close a colour it did not open, and a colour left open leaks into
// everything the terminal prints afterwards.
const Reset = "\x1b[0m"

// Painter wraps text in an SGR sequence, or passes it through untouched when
// colour is disabled. Disabled covers NO_COLOR (§6.2 rung 1, absolute),
// TERM=dumb, and an explicit --no-color.
type Painter struct{ Enabled bool }

// Paint renders text in c.
func (p Painter) Paint(text string, c RGB) string { return p.sgr(text, c, false) }

// Bold renders text in c with the bold attribute. Bold is reserved for the
// model marker: it is identity, not a measurement (§13 rule 1).
func (p Painter) Bold(text string, c RGB) string { return p.sgr(text, c, true) }

func (p Painter) sgr(text string, c RGB, bold bool) string {
	if !p.Enabled {
		return text
	}
	// Built by hand rather than fmt: render is on the hot path of every UI
	// event (§5.1) and this is the most-called function in the program.
	b := make([]byte, 0, len(text)+24)
	b = append(b, "\x1b["...)
	if bold {
		b = append(b, "1;"...)
	}
	b = append(b, "38;2;"...)
	b = strconv.AppendUint(b, uint64(c.R), 10)
	b = append(b, ';')
	b = strconv.AppendUint(b, uint64(c.G), 10)
	b = append(b, ';')
	b = strconv.AppendUint(b, uint64(c.B), 10)
	b = append(b, 'm')
	b = append(b, text...)
	b = append(b, Reset...)
	return string(b)
}

// Blend mixes a towards b by frac (0..1), rounding half to even.
//
// Ties-to-even is not an aesthetic choice: the reference implementation is
// Python, whose round() is ties-to-even, and the meter's boundary cell is
// tinted with exactly this arithmetic. Rounding half away from zero here
// changes bytes in the golden corpus.
func Blend(a, b RGB, frac float64) RGB {
	return RGB{
		R: blendChannel(a.R, b.R, frac),
		G: blendChannel(a.G, b.G, frac),
		B: blendChannel(a.B, b.B, frac),
	}
}

func blendChannel(a, b uint8, frac float64) uint8 {
	// The float64 conversion on the product is load-bearing, not decoration.
	// Go permits an implementation to fuse a multiply and an add into a single
	// FMA instruction with only one rounding, and arm64 does exactly that —
	// which produces a different byte here than the reference implementation's
	// two separately-rounded steps. An explicit conversion forbids the fusion
	// (Go spec, "Floating point operators"), so this blend is the same colour
	// on every architecture.
	product := float64((float64(b) - float64(a)) * frac)
	v := RoundToEven(float64(a) + product)
	switch {
	case v < 0:
		return 0
	case v > 255:
		return 255
	}
	return uint8(v)
}
