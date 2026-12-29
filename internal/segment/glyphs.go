package segment

import "github.com/SteveVitali/claude-readout/internal/caps"

// Every glyph in the `unicode` set below was verified present in Monaco's
// cmap — the font that motivated this project (§2, §6.3). They are that tier's
// whole repertoire: U+2588, U+2592 and U+2502 plus punctuation that predates
// Unicode's block-drawing range. The other three tiers select different
// characters through the same role names.
const (
	// Block is a fully-consumed meter cell.
	Block = "█"
	// Shade is a half-lit cell: both the boundary and the untouched track.
	// Consumed and unconsumed cells are the same character in different
	// colours, so a bar can never be drawn from two fonts (§13 rule 2).
	Shade = "▒"
	// LightShade is the `extended` tier's track: a quarter-coverage dither
	// that reads as a fainter groove than U+2592, and the glyph Monaco does
	// not have.
	LightShade = "░"
	// Diamond marks the model.
	Diamond = "◆"
	// Pipe is the one zone divider: identity/place from numbers (§13 rule 6).
	Pipe = "│"
	// Rule draws the `rule` meter style. It is not part of the `unicode`
	// tier's *required* repertoire — U+2500 is in the same Box Drawing block
	// as Pipe but §6.3 does not name it — so it is reachable only by
	// explicitly configuring [meter] style = "rule".
	Rule = "─"

	Dot      = "·"
	Ellipsis = "…"
	// Minus is U+2212, not a hyphen: it aligns with digits.
	Minus = "−"
	// Resets prefixes a countdown so that a duration on the line can only
	// mean "until this window refills" (§13 rule 8).
	Resets = "→"
	// Ahead and Behind are guillemets. Monaco has no up arrow, and a
	// substituted arrow is drawn at a different advance width.
	Ahead  = "›"
	Behind = "‹"
)

// Glyphs is D6: which character fills each role, for one glyph tier.
//
// The roles, not the characters, are what the rest of the program names. That
// is the whole mechanism by which F2 cannot recur: a segment asks for "the
// consumed meter cell" and gets a character the *measured* font is known to
// draw, instead of a character someone assumed every font has.
//
// A field left empty means the tier draws nothing in that role, which is how
// three of the four tiers decline the nerd-font icons without a special case.
type Glyphs struct {
	// Full is a fully-consumed meter cell; Track is an untouched one.
	Full, Track string
	// Boundary is the partly-consumed cell when the tier has no ramp. It is
	// tinted between track and fill, which keeps sub-cell resolution — 3% of a
	// 1M window still moves something — out of a single character.
	Boundary string
	// Ramp is the partly-consumed cell drawn at eighth-cell resolution,
	// ascending from one eighth to seven. Non-nil only for the tiers whose
	// font was measured to have the eighth-blocks; nil means Boundary.
	Ramp []string
	// Divider is the one zone divider (§13 rule 6).
	Divider string
	// Model prefixes the model name.
	Model string
	// Branch and PR prefix the git branch and the pull-request number. Empty
	// in every tier but `nerdfont`: the plain tiers say "main" and "#42",
	// which need no icon to be read.
	Branch, PR string

	Dot, Ellipsis, Minus, Resets, Ahead, Behind, Rule string
}

// eighths is the `extended` tier's boundary ramp, U+258F..U+2589 — one eighth
// of a cell through seven eighths, left-aligned so a bar grows rightwards.
// U+2588 (eight eighths) is Full and is not part of the ramp.
var eighths = []string{"▏", "▎", "▍", "▌", "▋", "▊", "▉"}

// Nerd-font icons, from the patched ranges §6.3 calls "a patched font".
// Every one of these was verified present in Cascadia Code NF and absent from
// unpatched Cascadia Code, which is what makes them a usable *test* for the
// tier as well as its repertoire.
//
// They are written as escapes rather than as literals because a private-use
// codepoint pasted into a source file is a character no reviewer's editor can
// show them and no diff can be trusted to carry intact.
const (
	// nerdBranch is the powerline branch glyph, the one icon in this set that
	// predates Nerd Fonts and is present in merely powerline-patched fonts.
	nerdBranch = "\ue0a0"
	// nerdDivider is powerline's thin right divider. The solid cap (U+E0B0) is
	// the more famous one, but it is drawn as a filled triangle that only reads
	// correctly against a painted background — and painting a background behind
	// the identity zone would make something that is not a meter reading the
	// largest colour field on the line, which §13 rule 1 forbids. The thin
	// divider is the same powerline cap family, drawn for exactly this case: a
	// separator on an unpainted line.
	nerdDivider = "\ue0b1"
	// nerdModel is Font Awesome's diamond — the ◆ this design already uses,
	// drawn by the patched font at the terminal's own advance width.
	nerdModel = "\uf219"
	// nerdPR is the Octicons pull-request glyph.
	nerdPR = "\uf407"
)

var (
	asciiGlyphs = Glyphs{
		// §6.3's table: `#` `=` `-`, divider `|`. Three distinct characters,
		// so the consumed run, the boundary and the track are told apart by
		// shape and not only by colour — which is what makes this tier a
		// complete experience rather than a punishment (§13.2).
		Full: "#", Boundary: "=", Track: "-",
		Divider: "|", Model: "*",
		Dot: ".", Ellipsis: "...", Minus: "-", Resets: "->",
		Ahead: ">", Behind: "<", Rule: "-",
	}
	unicodeGlyphs = Glyphs{
		Full: Block, Boundary: Shade, Track: Shade,
		Divider: Pipe, Model: Diamond,
		Dot: Dot, Ellipsis: Ellipsis, Minus: Minus, Resets: Resets,
		Ahead: Ahead, Behind: Behind, Rule: Rule,
	}
	extendedGlyphs = Glyphs{
		Full: Block, Boundary: Shade, Ramp: eighths, Track: LightShade,
		Divider: Pipe, Model: Diamond,
		Dot: Dot, Ellipsis: Ellipsis, Minus: Minus, Resets: Resets,
		Ahead: Ahead, Behind: Behind, Rule: Rule,
	}
	nerdFontGlyphs = Glyphs{
		Full: Block, Boundary: Shade, Ramp: eighths, Track: LightShade,
		Divider: nerdDivider, Model: nerdModel,
		Branch: nerdBranch, PR: nerdPR,
		Dot: Dot, Ellipsis: Ellipsis, Minus: Minus, Resets: Resets,
		Ahead: Ahead, Behind: Behind, Rule: Rule,
	}
)

// GlyphsFor is the tier → glyph-set mapping. An unknown tier gets `unicode`,
// which is both the default and the fallback §6.3 names for a font that cannot
// be resolved.
func GlyphsFor(t caps.Tier) Glyphs {
	switch t {
	case caps.ASCII:
		return asciiGlyphs
	case caps.Extended:
		return extendedGlyphs
	case caps.NerdFont:
		return nerdFontGlyphs
	}
	return unicodeGlyphs
}

// Repertoire is every character a tier can print that is not plain ASCII text.
// The property sweep asserts a rendered line contains nothing outside it, so a
// segment cannot reach past its tier for a character the font may not have.
func (g Glyphs) Repertoire() []string {
	out := []string{g.Full, g.Track, g.Boundary, g.Divider, g.Model, g.Branch, g.PR,
		g.Dot, g.Ellipsis, g.Minus, g.Resets, g.Ahead, g.Behind, g.Rule}
	return append(out, g.Ramp...)
}

// Meter geometry defaults ([meter] context_cells / limit_cells, §8). The
// context meter is the one watched continuously, so it gets the length; below
// roughly eight cells a bar stops reading as a meter and turns into a speck of
// colour, which is worse than none.
const (
	BarContext = 14
	BarLimit   = 8
)

// Meter floors ([meter] context_min_cells / limit_min_cells, §8). Shorter than
// the lengths above are meant to be read at, and only reached when the
// alternative is hiding something: the number beside the bar carries the
// reading at any length. The context bar stays the longer of the two.
const (
	BarContextMin = 6
	BarLimitMin   = 4
)

// Default heat thresholds ([meter] warn_at / danger_at, §8).
const (
	defaultWarnAt   = 60.0
	defaultDangerAt = 85.0
)

// PathBudget is the default width at which a path collapses to first/…/leaf
// ([[segment]] kind = "path", max_width).
const PathBudget = 26

// DefaultContextWindow is used when the payload does not report a size.
const DefaultContextWindow = 200_000
