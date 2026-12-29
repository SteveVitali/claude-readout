// Package segment turns the decoded payload into priced pieces of the line.
// It is pure: given the same payload, git state, clock and palette it produces
// the same segments, which is what makes the whole visual design testable
// (§5.2).
package segment

import (
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/schema"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
	"github.com/SteveVitali/claude-readout/internal/theme"
)

// Kind is the wire name a segment is configured by (§8). These spellings are
// part of the config contract: they appear in every user's config.toml and are
// stable once introduced.
type Kind string

const (
	KindModel     Kind = "model"
	KindPath      Kind = "path"
	KindGit       Kind = "git"
	KindContext   Kind = "context"
	KindCost      Kind = "cost"
	KindRateLimit Kind = "rate_limit"
	KindCustom    Kind = "custom"

	// §8's list does not name these two, but the reference renders both. They
	// are given their own kinds rather than being folded into a neighbour so
	// that the config layer can decide whether to expose them without having
	// to unpick a mislabelling first.
	KindPR    Kind = "pr"
	KindRenew Kind = "renew"
)

// Seg is one priced piece of the line.
//
// Plain is the uncoloured text and the sole source of width (§13.1), so adding
// a colour can never desync the layout arithmetic. Rank is sacrifice order,
// highest dropped first; rank 0 is load-bearing and never dropped. Zone and
// Group drive spacing. Dep names a segment this one is meaningless without — a
// reset countdown without its meter, for instance.
type Seg struct {
	Key   string
	Kind  Kind
	Text  string
	Plain string
	Rank  int
	Zone  string
	Group string
	Dep   string
	// Alts are tighter ways to say the same thing, widest first and each one
	// strictly narrower than the last. Empty means the segment has one form and
	// can only be kept or dropped.
	Alts []Alt
}

// Alt is one tighter form of a segment: a shorter bar, a name cut in the
// middle, a reading without its bar.
//
// Rank puts the step on the same sacrifice scale as dropping a segment, so
// there is one order to reason about rather than two: highest goes first,
// whether what goes is three cells of a bar or a whole segment (§13.1).
type Alt struct {
	Text  string
	Plain string
	Rank  int
	// Sticky marks a step that loses a fact rather than some length. The
	// fitter hands spare columns back to the steps that are not sticky: a bar
	// may lengthen as others leave, but a word that has gone stays gone until
	// the window is wide enough for it, or it would blink as the window moves.
	Sticky bool
}

// Cost is the printed width of this form, measured exactly as Seg.Cost is.
func (a Alt) Cost() int { return textwidth.Of(a.Plain) }

// Cost is the printed width of the segment, counted in the columns a terminal
// advances. Not bytes — the glyphs here are three bytes each — and not runes
// either: a CJK directory name or an emoji in a branch is one rune and two
// columns, and a budget filled by rune count would run past the edge (§5.1).
func (s Seg) Cost() int { return textwidth.Of(s.Plain) }

// Sources is everything outside the process that a line is built from. The
// clock and the home directory are inputs rather than ambient reads: reset
// countdowns are the only wall-clock-dependent output, and pinning both is
// what makes the corpus reproducible on a machine that is not this one.
type Sources struct {
	Payload schema.Payload
	Git     git.State
	// Renewal is nil when the subscription renewal date is unknown.
	Renewal *int
	// Now is epoch seconds.
	Now float64
	// Home is the directory contracted to "~" in paths.
	Home string
	// Commands runs `custom` segments' commands (§8). nil is the pure case:
	// custom segments render nothing and this package shells out to nothing,
	// which is what the corpus, the property sweep and the benchmarks run
	// with.
	Commands Commands
}

// Style is how the pieces are painted.
type Style struct {
	Caps    caps.Caps
	Palette theme.Palette
	Painter paint.Painter
	Meter   Meter
	// JitterGuard pads numeric fields to their maximum width, so the line
	// never twitches sideways as a value crosses 10% (§13 rule 5).
	JitterGuard bool
	// Shrink builds the tighter forms the shrinking fitter chooses between
	// ([layout] overflow = "shrink"). Off, every segment has exactly one form.
	Shrink bool
	// ShrinkRank is where names are shortened in the sacrifice order
	// ([layout] shrink_rank).
	ShrinkRank int
}

// DefaultStyle is the default painting: the [meter] defaults, the jitter guard
// on, and segments that can shrink.
func DefaultStyle(c caps.Caps, p theme.Palette, painter paint.Painter) Style {
	return Style{Caps: c, Palette: p, Painter: painter, Meter: DefaultMeter(), JitterGuard: true,
		Shrink: true, ShrinkRank: DefaultShrinkRank}
}

func (st Style) muted(t string) string     { return st.Painter.Paint(t, st.Palette.Muted) }
func (st Style) location(t string) string  { return st.Painter.Paint(t, st.Palette.Location) }
func (st Style) secondary(t string) string { return st.Painter.Paint(t, st.Palette.Secondary) }
func (st Style) accent(t string) string    { return st.Painter.Bold(t, st.Palette.Accent) }

// glyphs is the character set the measured font is known to draw (§6.3, D6).
// It is derived from the tier rather than stored beside it, so a Style can
// never carry a glyph set that disagrees with its own capabilities.
func (st Style) glyphs() Glyphs { return GlyphsFor(st.Caps.Tier) }

// meter draws a bar: three states, two glyphs, one font.
//
// At the `unicode` tier, consumed cells are solid U+2588 and everything else
// is U+2592 — a 50% dither that lets the terminal background through, so the
// untouched part reads as a translucent groove rather than a painted slab
// (§13 rule 3). The boundary cell is a shade glyph tinted between track and
// fill, which keeps sub-cell resolution — 3% of a 1M window still moves
// something — without the eighth-block glyphs the font may not have.
//
// A tier whose font *was* measured to have the eighth-blocks draws that
// boundary cell at eighth-cell resolution instead (§6.3's `extended` row). The
// two are the same design at two resolutions, which is the point of measuring:
// the finer one is used exactly when the font can draw it, and never guessed.
//
// That is also how §13 rule 2 and §6.3's table are reconciled. Rule 2 says a
// meter is one glyph, because two glyphs can come from two fonts and F2 is
// what that looks like. §6.3's `extended` row prescribes three. They agree
// once you read rule 2 as the law for a font nobody has measured: at
// `unicode` — the default, and the tier an unresolved font gets — the bar is
// one character and colour carries everything, exactly as rule 2 demands. A
// tier above it is reached only by *reading the font's cmap and finding the
// glyphs there*, so the substitution rule 2 exists to prevent cannot happen.
func (st Style) meter(pct float64, width int) string {
	if width <= 0 || st.Meter.Style == MeterNone {
		return ""
	}
	pct = clamp(pct, 0, 100)
	heat := st.heat(pct)
	fill, track := heat.Fill, st.Palette.Track
	g := st.glyphs()
	full, part := st.meterGlyphs()

	// The float64 conversion is load-bearing. Go permits an implementation to
	// fuse a multiply and a following add or subtract into one instruction
	// with a single rounding, and arm64 does exactly that: without the
	// conversion the compiler folds this product straight into the
	// subtraction below, frac keeps a rounding the reference implementation
	// discarded, and the boundary cell comes out one shade off. An explicit
	// conversion forbids the fusion (Go spec, "Floating point operators").
	cells := float64(pct / 100.0 * float64(width))
	consumed := int(cells)
	frac := cells - float64(consumed)

	var out string
	if consumed > 0 {
		out = st.Painter.Paint(repeat(full, consumed), fill)
	}
	if consumed < width {
		if boundary, colour, ok := st.boundaryCell(g, part, frac, fill, track); ok {
			out += st.Painter.Paint(boundary, colour)
			consumed++
		}
		out += st.Painter.Paint(repeat(part, width-consumed), track)
	}
	return out
}

// boundaryCell is the partly-consumed cell: which character draws it, and in
// which colour.
//
// Without a ramp there is one character for it, so the fraction is carried by
// tinting that character between track and fill. With a ramp the character
// itself carries the fraction and is painted at full strength, which is both
// finer and legible with colour off — the reason §13.2 can call the reading
// redundant rather than decorative.
//
// The 0.04 floor is the same in both: a bar that shows nothing until it is an
// eighth full would lose the first 3% of a 1M context window, and 3% of a 1M
// window is the reading this design exists to make visible.
func (st Style) boundaryCell(g Glyphs, part string, frac float64, fill, track paint.RGB) (string, paint.RGB, bool) {
	if frac <= 0.04 {
		return "", paint.RGB{}, false
	}
	// `solid` and `rule` draw every cell of the bar with one character on
	// purpose; a ramp there would be a different meter style, not a finer one.
	if st.Meter.Style != MeterShade {
		return part, paint.Blend(track, fill, frac), true
	}
	if len(g.Ramp) == 0 {
		return g.Boundary, paint.Blend(track, fill, frac), true
	}
	// The ramp runs one eighth to seven; a full cell is Full and is not in it.
	// So the index is "how many eighths, less one", and a fraction below an
	// eighth still shows the narrowest bar rather than nothing.
	i := int(frac*float64(len(g.Ramp)+1)) - 1
	if i < 0 {
		i = 0
	}
	if i > len(g.Ramp)-1 {
		i = len(g.Ramp) - 1
	}
	return g.Ramp[i], fill, true
}

// meterGlyphs picks the pair a bar is drawn from.
//
// In the `solid` and `rule` styles, colour is the *only* thing separating the
// consumed run from the track — so with colour off the bar reads as full at
// every value, and the reading is gone. NO_COLOR is meant to be fully honoured
// rather than merely tolerated, and the layout is meant to read without colour
// because bar length already encodes the value redundantly (§13.2). So when
// the painter is disabled, a style whose two glyphs are identical takes a
// distinguishable track instead.
//
// `shade` already encodes the reading in its glyphs and is untouched, which is
// what keeps the corpus's two NO_COLOR cases byte-identical.
func (st Style) meterGlyphs() (full, track string) {
	g := st.glyphs()
	full, track = st.Meter.glyphs(g)
	if st.Painter.Enabled() || full != track {
		return full, track
	}
	if st.Meter.Style == MeterRule {
		// A rule has no dithered form, so its empty half is empty.
		return full, " "
	}
	return full, g.Track
}

// heat is the colour level for a reading, at the configured thresholds.
func (st Style) heat(pct float64) theme.Heat {
	return st.Palette.HeatFor(pct, theme.Thresholds{Warn: st.Meter.WarnAt, Danger: st.Meter.DangerAt})
}

// meterField renders a labelled meter and the uncoloured text that prices it.
// Both come from one function because the plain text must account for the bar
// exactly — the bar costs its cell count and nothing more, and measuring the
// painted text would count escape sequences as columns (§13.1).
func (st Style) meterField(label string, pct float64, cells int) (text, plain string) {
	if st.Meter.Style == MeterNone {
		cells = 0
	}
	text, plain = st.muted(label+" "), label+" "
	if cells > 0 {
		text += st.meter(pct, cells) + " "
		plain += repeat(" ", cells) + " "
	}
	return text + st.pctText(pct), plain + st.pctDigits(pct)
}

// meterSeg is a metered reading and its tighter forms: the bar a cell shorter
// each time down to floor, and then no bar. The caller names the segment.
//
// Every step keeps the reading. The bar is the redundant half of a meter —
// which is why the design can promise to read without colour — and so it is the
// first thing on the line worth making smaller.
func (st Style) meterSeg(spec Spec, label string, pct float64, cells, floor, barRank int) Seg {
	text, plain := st.meterField(label, pct, cells)
	seg := Seg{Text: text, Plain: plain, Rank: spec.Rank}
	if !st.Shrink || cells <= 0 || st.Meter.Style == MeterNone {
		return seg
	}
	for n := cells - 1; n >= max(floor, 1); n-- {
		text, plain := st.meterField(label, pct, n)
		seg.Alts = append(seg.Alts, Alt{Text: text, Plain: plain, Rank: rankOf(spec, rankBar)})
	}
	text, plain = st.meterField(label, pct, 0)
	seg.Alts = append(seg.Alts, Alt{Text: text, Plain: plain, Rank: rankOf(spec, barRank)})
	return seg
}

// pctText is the meter's reading in its darker tone (§13 rule 4).
func (st Style) pctText(pct float64) string {
	return st.Painter.Paint(st.pctDigits(pct), st.heat(pct).Text)
}

func clamp(v, lo, hi float64) float64 {
	if v != v { // NaN: a payload that says nothing useful reads as empty.
		return lo
	}
	switch {
	case v < lo:
		return lo
	case v > hi:
		return hi
	}
	return v
}

func repeat(s string, n int) string {
	if n <= 0 {
		return ""
	}
	b := make([]byte, 0, len(s)*n)
	for i := 0; i < n; i++ {
		b = append(b, s...)
	}
	return string(b)
}
