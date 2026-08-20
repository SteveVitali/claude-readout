package doctor

import (
	"fmt"

	"github.com/SteveVitali/claude-readout/internal/caps"
)

// font is §6.3's half of the report: the font this terminal draws with, what
// its cmap actually contains, and the tier that follows from that.
//
// §6.3 asks for the per-codepoint result and the name of the font it tested,
// and both halves matter. "tier: unicode" is a verdict. "Monaco has U+2588 and
// U+2592 but none of the eighth-blocks, so `extended` is unavailable" is the
// diagnosis — and it is the one that tells a user their bars would be sharper
// if they switched font, which no other status line can tell them.
func (d Deps) font(font fontResult, detected caps.Detection) Section {
	sec := Section{Title: "Font", Detail: fontDetail(font, d.Home)}

	if font.OK {
		sec.Glyphs = glyphRows(font.Measurement.Coverage)
	}

	var findings []Finding
	if !font.OK {
		// §16's row: "font resolution fails on Linux/Windows — doctor says it
		// could not resolve". The tier is not wrong here, it is unmeasured,
		// and those are different things to be told.
		findings = append(findings, Finding{ID: "font.resolution", Label: "resolution"}.
			withValue("could not be measured").
			warn("theme.glyphs",
				"The terminal's font could not be resolved, so nothing was measured and the "+
					"`unicode` tier is assumed — its three characters are in effectively every "+
					"monospace font. Pin [theme] glyphs if you know the font has more."))
	}

	tier := Finding{ID: "font.tier", Label: "selected tier", Status: OK}.
		withValue("%s", detected.Tier).
		via("%s", detected.TierSource)
	if font.OK && font.Measurement.Tier != detected.Tier {
		tier = tier.note("The font measures as %q; %s takes precedence.",
			font.Measurement.Tier, detected.TierSource)
	}
	if font.OK && font.CacheErr != nil {
		tier = tier.note("The measurement could not be cached (%v), so `render` will fall "+
			"back to the default tier.", font.CacheErr)
	} else if detected.TierSource == caps.TierFromFont {
		tier = tier.note("%s", cacheNote(caps.TierKey(d.Env), "[theme] glyphs"))
	}
	findings = append(findings, tier)

	sec.Findings = findings
	return sec
}

func fontDetail(font fontResult, home string) string {
	f := font.Measurement.Font
	switch {
	case f.Family == "":
		return "not resolved"
	case f.Path == "":
		return fmt.Sprintf("%s  (file not found; %s)", f.Family, f.Source)
	}
	return fmt.Sprintf("%s  (%s)", f.Family, pathIn(f.Path, home))
}

// glyphRows is the per-codepoint report, in the order the tiers build on each
// other: what `unicode` needs, then what `extended` adds, then `nerdfont`, then
// the punctuation every tier prints but no tier gates on.
func glyphRows(cov caps.Coverage) []GlyphRow {
	if cov.Empty() {
		// Nothing was measured, which is not the same statement as "the font
		// has nothing" — and printing eighteen MISSING rows would make it one.
		return nil
	}
	var rows []GlyphRow
	add := func(runes []rune, consequence string) {
		rows = append(rows, groupRun(cov, runes, consequence)...)
	}
	add(caps.TierRequires(caps.Unicode), unavailable(caps.Unicode))
	add(added(caps.Extended, caps.Unicode), unavailable(caps.Extended))
	add(added(caps.NerdFont, caps.Extended), unavailable(caps.NerdFont))
	add(extras(), "-> drawn from a fallback font, at that font's advance width")
	return rows
}

func unavailable(t caps.Tier) string {
	return fmt.Sprintf("-> tier %q unavailable", t)
}

// added is the codepoints a tier requires over the one below it, so no row is
// printed twice.
func added(tier, below caps.Tier) []rune {
	have := map[rune]bool{}
	for _, r := range caps.TierRequires(below) {
		have[r] = true
	}
	var out []rune
	for _, r := range caps.TierRequires(tier) {
		if !have[r] {
			out = append(out, r)
		}
	}
	return out
}

// extras is everything a tier prints that no tier requires: the punctuation
// that predates Unicode's block-drawing range. A font missing one of these is
// not demoted — that would punish a terminal for a missing guillemet — but it
// will substitute, which is worth saying (§6.3, and the reason F2 is subtle).
func extras() []rune {
	required := map[rune]bool{}
	for _, r := range caps.TierRequires(caps.NerdFont) {
		required[r] = true
	}
	var out []rune
	for _, r := range caps.TierProbes(caps.NerdFont) {
		if !required[r] {
			out = append(out, r)
		}
	}
	return out
}

// groupRun collapses a contiguous run of codepoints that share a verdict into
// one row — "U+258F..U+2589 eighths", as §10 prints it. Seven separate rows
// saying the same thing is not seven times the information.
func groupRun(cov caps.Coverage, runes []rune, consequence string) []GlyphRow {
	var rows []GlyphRow
	for i := 0; i < len(runes); {
		j := i + 1
		for j < len(runes) && adjacent(runes[j-1], runes[j]) &&
			cov.Has(runes[j]) == cov.Has(runes[i]) && groupName(runes[i]) != "" &&
			groupName(runes[j]) == groupName(runes[i]) {
			j++
		}
		present := cov.Has(runes[i])
		label := glyphLabel(runes[i])
		if j-i > 1 {
			// The run is printed in the order the requirement lists it, which
			// for the eighth-blocks is widest-first — the order they are drawn
			// in, not the order they are numbered in.
			label = fmt.Sprintf("U+%04X..U+%04X %s", runes[i], runes[j-1], groupName(runes[i]))
		}
		row := GlyphRow{Label: label, Present: present}
		if !present {
			row.Consequence = consequence
		}
		rows = append(rows, row)
		i = j
	}
	return rows
}

// adjacent reports whether two codepoints are neighbours, in either direction:
// a requirement list may be written in drawing order rather than in numeric
// order, and the eighth-blocks are.
func adjacent(a, b rune) bool { return b == a+1 || b == a-1 }

func glyphLabel(r rune) string {
	return fmt.Sprintf("U+%04X %s", r, glyphName(r))
}

func glyphName(r rune) string {
	if name, ok := glyphNames[r]; ok {
		return name
	}
	return "?"
}

// groupName names the run a codepoint belongs to, or "" when it is not part of
// one. Only the eighth-blocks form a run this report ever collapses.
func groupName(r rune) string {
	if r >= 0x2589 && r <= 0x258F {
		return "eighths"
	}
	return ""
}

// glyphNames are the characters this program can draw, by the names a user can
// look up. The private-use codepoints have no Unicode name — they are whatever
// the patching convention put there — so they are described by their role.
var glyphNames = map[rune]string{
	0x2588: "FULL BLOCK",
	0x2592: "MEDIUM SHADE",
	0x2502: "BOX VERTICAL",
	0x2591: "LIGHT SHADE",
	0x258F: "eighths",
	0x258E: "eighths",
	0x258D: "eighths",
	0x258C: "eighths",
	0x258B: "eighths",
	0x258A: "eighths",
	0x2589: "eighths",
	0x25C6: "BLACK DIAMOND",
	0x00B7: "MIDDLE DOT",
	0x2026: "ELLIPSIS",
	0x2212: "MINUS SIGN",
	0x2192: "RIGHTWARDS ARROW",
	0x203A: "RIGHT GUILLEMET",
	0x2039: "LEFT GUILLEMET",
	0x2500: "BOX HORIZONTAL",
	0xE0A0: "powerline branch",
	0xE0B0: "powerline cap",
	0xE0B1: "powerline thin",
	0xF219: "nerd model icon",
	0xF407: "nerd PR icon",
}
