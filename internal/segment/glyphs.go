package segment

// Every glyph here was verified present in Monaco's cmap — the font that
// motivated this project (§2, §6.3). They are the `unicode` tier's whole
// repertoire: U+2588, U+2592 and U+2502 plus punctuation that predates
// Unicode's block-drawing range. The remaining tiers select different sets
// through the same names when the glyph-tier work lands.
const (
	// Block is a fully-consumed meter cell.
	Block = "█"
	// Shade is a half-lit cell: both the boundary and the untouched track.
	// Consumed and unconsumed cells are the same character in different
	// colours, so a bar can never be drawn from two fonts (§13 rule 2).
	Shade = "▒"
	// Diamond marks the model.
	Diamond = "◆"
	// Pipe is the one zone divider: identity/place from numbers (§13 rule 6).
	Pipe = "│"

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

// Meter geometry. The context meter is the one watched continuously, so it
// gets the length; below roughly eight cells a bar stops reading as a meter
// and turns into a speck of colour, which is worse than none. Configurable in
// §8; the defaults are these.
const (
	BarContext = 14
	BarLimit   = 8
)

// PathBudget is the width at which a path collapses to first/…/leaf.
const PathBudget = 26

// DefaultContextWindow is used when the payload does not report a size.
const DefaultContextWindow = 200_000
