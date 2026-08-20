// Package caps carries what this terminal can actually do (§6). Four
// independent axes, each with a probe ladder, a cached result and an explicit
// override: detection is a default, never a cage.
//
// This port populates Appearance and Width. Depth is decided only as far as
// NO_COLOR demands (§6.2 rung 1); the COLORTERM/TERM ladder, the OSC 11
// background probe and the glyph-tier cmap parse arrive with the capability
// work. The type and its defaults are fixed here so every later stage threads
// one value rather than growing its own detection.
package caps

// Appearance selects the light or dark palette (§6.1).
type Appearance string

const (
	Light Appearance = "light"
	Dark  Appearance = "dark"
)

// Depth is the colour resolution the terminal can render (§6.2).
type Depth string

const (
	TrueColor Depth = "truecolor"
	Depth256  Depth = "256"
	Depth16   Depth = "16"
	NoColor   Depth = "none"
)

// Tier is glyph availability, measured rather than assumed (§6.3).
type Tier string

const (
	ASCII    Tier = "ascii"
	Unicode  Tier = "unicode"
	Extended Tier = "extended"
	NerdFont Tier = "nerdfont"
)

// DefaultWidth is §6.4's last rung: render has no tty, so a guess is
// unavoidable — but it is reported, not hidden.
const DefaultWidth = 100

// Caps is the single capability value threaded through paint and segment.
type Caps struct {
	Appearance Appearance
	Depth      Depth
	Tier       Tier
	Width      int
}

// Default is what every axis falls back to when nothing answers: a dark
// terminal with truecolor, and the one glyph tier (U+2588, U+2592, U+2502)
// present in effectively every monospace font shipped in thirty years (§6.3).
func Default() Caps {
	return Caps{Appearance: Dark, Depth: TrueColor, Tier: Unicode, Width: DefaultWidth}
}

// ParseAppearance accepts the two spellings config and CLAUDE_READOUT_THEME
// use; anything else leaves the caller's default in place.
func ParseAppearance(s string) (Appearance, bool) {
	switch Appearance(s) {
	case Light:
		return Light, true
	case Dark:
		return Dark, true
	}
	return "", false
}

// ParseDepth accepts the spellings §8's `color_depth` uses. "auto" and any
// unrecognised value leave the caller's default in place.
func ParseDepth(s string) (Depth, bool) {
	switch Depth(s) {
	case TrueColor, Depth256, Depth16, NoColor:
		return Depth(s), true
	}
	return "", false
}

// ParseTier accepts the spellings §8's `glyphs` uses.
func ParseTier(s string) (Tier, bool) {
	switch Tier(s) {
	case ASCII, Unicode, Extended, NerdFont:
		return Tier(s), true
	}
	return "", false
}
