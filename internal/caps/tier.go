package caps

import (
	"strings"
	"time"
)

// §6.3's ladder: which glyphs may this line be drawn from?
//
// This is the axis the project is named after in spirit — the thing nobody
// else does. Every other status line picks a character set and hopes. F2 is
// what hoping costs: Monaco has U+2588 and U+2592 and nothing else in the
// Block Elements range, so a bar drawn from eighth-blocks is composed by the
// terminal out of a *fallback* font at a different advance width, and the
// meter comes out jagged. The answer is not a better guess, it is a
// measurement — the font's own cmap, read directly (see cmap.go).

// TierSource names the rung of §6.3's ladder that answered.
type TierSource string

const (
	TierFromConfig  TierSource = "config theme.glyphs"
	TierFromEnv     TierSource = EnvGlyphs
	TierFromFont    TierSource = "font measurement (cached)"
	TierFromTerm    TierSource = "TERM"
	TierFromDefault TierSource = "default"
)

// TierTTL is how long a measured tier is believed.
//
// Longer than the background's day, because the two change for different
// reasons: a background is a preference pane a user flips between light and
// dark, a font repertoire changes only when they install a font. A week is
// short enough that installing a nerd font is noticed within one, and the
// rungs below the cache go on answering correctly the moment it expires.
const TierTTL = 7 * 24 * time.Hour

// TierKey is where a measured tier is cached. Keyed by the terminal, like the
// background: the font is a property of the terminal's configuration, and one
// terminal's answer is good for every window of it.
func TierKey(env Env) string {
	program, _ := env("TERM_PROGRAM")
	term, _ := env("TERM")
	if program == "" && term == "" {
		program = "unknown"
	}
	return "tier-" + program + "-" + term
}

// Tier requirements — §6.3's "Requires" column, and nothing more.
//
// The temptation is to require every character a tier prints. It is the wrong
// trade: the punctuation the line uses (◆ · … − → › ‹) predates Unicode's
// block-drawing range and is present in every font that has any of it, while a
// stricter gate would demote a perfectly good terminal to `ascii` over a
// missing guillemet. So the gate is exactly what §6.3 names, and the *rest* of
// the repertoire is reported per-codepoint by `doctor` (TierProbes), which is
// where a font with a real hole in it should be surfaced.
var (
	// unicodeRequires is the set present in effectively every monospace font
	// shipped in the last thirty years — Monaco included. It is why `unicode`
	// is both the default tier and the fallback for an unresolvable font, and
	// why the default meter design uses only these three characters.
	unicodeRequires = []rune{0x2588, 0x2592, 0x2502}
	// extendedRequires adds the eighth-blocks and the light shade: exactly the
	// glyphs Monaco does not have, which is exactly what F2 was.
	extendedRequires = []rune{0x2588, 0x2592, 0x2502,
		0x258F, 0x258E, 0x258D, 0x258C, 0x258B, 0x258A, 0x2589, 0x2591}
	// nerdFontRequires adds the patched ranges: the powerline caps (the solid
	// one and the thin one), the branch glyph, and the two icons the line
	// actually draws. Requiring the solid cap as well as the thin one keeps
	// "powerline caps" a measured fact about the font rather than an
	// assumption made from two glyphs.
	nerdFontRequires = append(append([]rune(nil), extendedRequires...),
		0xE0A0, 0xE0B0, 0xE0B1, 0xF219, 0xF407)
)

// TierRequires is the codepoints a font must draw to support a tier. `ascii`
// requires nothing, which is what makes it the floor.
func TierRequires(t Tier) []rune {
	switch t {
	case Unicode:
		return unicodeRequires
	case Extended:
		return extendedRequires
	case NerdFont:
		return nerdFontRequires
	}
	return nil
}

// TierProbes is every codepoint a tier can print, required or not — the
// per-codepoint result §6.3 asks `doctor` to display. It is a superset of
// TierRequires by exactly the characters explained above.
func TierProbes(t Tier) []rune {
	extra := []rune{0x25C6, 0x00B7, 0x2026, 0x2212, 0x2192, 0x203A, 0x2039, 0x2500}
	if t == ASCII {
		return nil
	}
	return append(append([]rune(nil), TierRequires(t)...), extra...)
}

// Tiers is every tier, from the most conservative to the most demanding. The
// order is the search order: TierFor walks it backwards and takes the first
// tier the font satisfies.
func Tiers() []Tier { return []Tier{ASCII, Unicode, Extended, NerdFont} }

// TierFor is the best tier a measured font supports.
//
// An empty coverage — an unresolved font, an unreadable file, a format this
// parser does not read — yields `unicode`, not `ascii`. §6.3 is explicit that
// this is the fallback: the three characters `unicode` needs are present in
// effectively every monospace font shipped in thirty years, so assuming them
// is safe in a way that assuming eighth-blocks is not, and dropping a terminal
// that merely failed to *resolve* its font down to `#` and `=` would be a
// punishment for a missing measurement rather than a missing glyph.
func TierFor(c Coverage) Tier {
	if c.Empty() {
		return Unicode
	}
	tiers := Tiers()
	for i := len(tiers) - 1; i >= 0; i-- {
		if c.HasAll(TierRequires(tiers[i])...) {
			return tiers[i]
		}
	}
	return ASCII
}

// GlyphSupport is one codepoint's verdict, for `doctor`.
type GlyphSupport struct {
	Rune rune
	// Required marks the codepoints §6.3's table demands for the tier, as
	// opposed to the ones it merely prints.
	Required bool
	Present  bool
}

// Measure reports the per-codepoint result for a tier against a font, which is
// what §6.3 requires `doctor` to print alongside the name of the font it
// tested.
func Measure(c Coverage, t Tier) []GlyphSupport {
	required := map[rune]bool{}
	for _, r := range TierRequires(t) {
		required[r] = true
	}
	probes := TierProbes(t)
	out := make([]GlyphSupport, 0, len(probes))
	seen := map[rune]bool{}
	for _, r := range probes {
		if seen[r] {
			continue
		}
		seen[r] = true
		out = append(out, GlyphSupport{Rune: r, Required: required[r], Present: c.Has(r)})
	}
	return out
}

// TierMeasurement is a completed font measurement: which font was read, and
// what it can draw. It is the value `doctor` reports and the value the cache
// carries between the command that measured and the `render` that consumes it.
type TierMeasurement struct {
	Font     Font
	Coverage Coverage
	Tier     Tier
}

// MeasureTier resolves the terminal's font and reads its cmap (§6.3).
//
// It is deliberately *not* on `render`'s ladder. Like the OSC 11 probe it is
// the highest-fidelity signal on its axis and, like the OSC 11 probe, it costs
// far more than a render may spend — resolving a family means listing font
// directories and reading candidate files. Measured on the machine this was
// written on: 2.8 ms to reach Monaco through the iTerm profile, 1.8 ms for
// Menlo's 2 MB collection, against a 10 ms whole-render budget whose p99 is
// otherwise 84 µs (invariant 5). So the
// commands that have time to be thorough call this and CacheTier; `render`
// reads the cache. That is the same split §6.1 rung 2 already makes, for the
// same reason.
func (o Options) MeasureTier() (TierMeasurement, bool) {
	o = o.withDefaults()
	font, ok := o.ResolveFont()
	if !ok {
		return TierMeasurement{Font: font, Tier: Unicode}, false
	}
	data, err := o.readFile(font.Path)
	if err != nil {
		return TierMeasurement{Font: font, Tier: Unicode}, false
	}
	cov, err := ParseFont(data)
	if err != nil {
		return TierMeasurement{Font: font, Tier: Unicode}, false
	}
	return TierMeasurement{Font: font, Coverage: cov, Tier: TierFor(cov)}, true
}

// CacheTier records a measured tier where detection will find it. It is the
// second half of §6.3's ladder, exactly as CacheBackground is of §6.1's.
func CacheTier(store Store, env Env, t Tier) error {
	if store == nil {
		return errNoCache
	}
	if _, ok := ParseTier(string(t)); !ok {
		return errUnknownTier
	}
	return store.Put(TierKey(env), []byte(t))
}

var errUnknownTier = errUnknown("tier")

type errUnknown string

func (e errUnknown) Error() string { return "not a known " + string(e) }

// detectTier walks §6.3's ladder below the config pin and the environment
// variable, both of which the caller applies above this.
func (o Options) detectTier() (Tier, TierSource) {
	// The measurement, if something with time to spend has taken one.
	if o.Cache != nil {
		if data, ok := o.Cache.Get(TierKey(o.Env), TierTTL); ok {
			if t, ok := ParseTier(strings.TrimSpace(string(data))); ok {
				return t, TierFromFont
			}
		}
	}

	// §7.2's last row, and only that row: "Linux console, TERM=dumb → ascii
	// tier". This rung is about the *terminal* rather than the font, which is
	// why it sits below a real measurement and above the default.
	//
	// The temptation is to extend it — vt100, vt220, "unknown" — and it is the
	// wrong instinct. Guessing a terminal down to `#` and `=` on the strength
	// of a TERM string is the same mistake as guessing it up: someone whose
	// modern emulator reports vt100 would lose their meters to a rule nobody
	// asked for. Two entries are what the spec names, both unambiguous, and a
	// measurement above overrides either.
	if term, ok := o.Env("TERM"); ok {
		switch strings.ToLower(strings.TrimSpace(term)) {
		case "dumb", "linux":
			return ASCII, TierFromTerm
		}
	}

	// §6.3's fallback, and the default: the one tier whose three characters
	// are present in effectively every monospace font shipped in thirty years.
	return Unicode, TierFromDefault
}
