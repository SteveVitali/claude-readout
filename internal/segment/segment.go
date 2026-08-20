// Package segment turns the decoded payload into priced pieces of the line.
// It is pure: given the same payload, git state, clock and palette it produces
// the same segments, which is what makes the whole visual design testable
// (§5.2).
package segment

import (
	"unicode/utf8"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/schema"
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
}

// Cost is the printed width of the segment, counted in runes. Not bytes: the
// glyphs here are three bytes each and the budget is columns.
func (s Seg) Cost() int { return utf8.RuneCountInString(s.Plain) }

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
}

// DefaultStyle is the painting half of the reference implementation's
// behaviour: the [meter] defaults and the jitter guard on.
func DefaultStyle(c caps.Caps, p theme.Palette, painter paint.Painter) Style {
	return Style{Caps: c, Palette: p, Painter: painter, Meter: DefaultMeter(), JitterGuard: true}
}

func (st Style) muted(t string) string     { return st.Painter.Paint(t, st.Palette.Muted) }
func (st Style) location(t string) string  { return st.Painter.Paint(t, st.Palette.Location) }
func (st Style) secondary(t string) string { return st.Painter.Paint(t, st.Palette.Secondary) }
func (st Style) accent(t string) string    { return st.Painter.Bold(t, st.Palette.Accent) }

// meter draws a bar: three states, two glyphs, one font.
//
// Consumed cells are solid U+2588. Everything else is U+2592 — a 50% dither
// that lets the terminal background through, so the untouched part reads as a
// translucent groove rather than a painted slab (§13 rule 3). The boundary
// cell is a shade glyph tinted between track and fill, which keeps sub-cell
// resolution — 3% of a 1M window still moves something — without the
// eighth-block glyphs the font may not have.
func (st Style) meter(pct float64, width int) string {
	if width <= 0 || st.Meter.Style == MeterNone {
		return ""
	}
	pct = clamp(pct, 0, 100)
	heat := st.heat(pct)
	fill, track := heat.Fill, st.Palette.Track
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
		if frac > 0.04 {
			out += st.Painter.Paint(part, paint.Blend(track, fill, frac))
			consumed++
		}
		out += st.Painter.Paint(repeat(part, width-consumed), track)
	}
	return out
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
	full, track = st.Meter.glyphs()
	if st.Painter.Enabled() || full != track {
		return full, track
	}
	if st.Meter.Style == MeterRule {
		// A rule has no dithered form, so its empty half is empty.
		return full, " "
	}
	return full, Shade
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
