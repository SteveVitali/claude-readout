package config

import (
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/segment"
	"github.com/SteveVitali/claude-readout/internal/theme"
)

// Auto is the spelling every capability axis uses for "no pin — let detection
// answer" (§6: detection is a default, never a cage).
const Auto = "auto"

// Resolved is the config after every layer has been applied: no pointers, no
// absent keys, nothing left to decide. It is the only config type the render
// pipeline sees.
type Resolved struct {
	Preset   string
	Theme    Theme
	Layout   Layout
	Meter    segment.Meter
	Segments []segment.Spec
}

// Theme is §8's `[theme]`, resolved. The three capability axes keep the string
// "auto" rather than collapsing to a value, because which value "auto" means
// is the capability layer's answer, not this package's.
type Theme struct {
	Appearance string
	Palette    string
	ColorDepth string
	Glyphs     string
}

// Layout is §8's `[layout]`, resolved.
type Layout struct {
	Width       Width
	ZoneDivider bool
	JitterGuard bool
	Overflow    layout.Overflow
	ShrinkRank  int
}

// Default is the built-in layer: the bottom of §8's precedence chain. The
// `classic` preset is the reference implementation's behaviour; this differs
// from it in what a line gives up when it does not fit (§13.1).
func Default() Resolved {
	return Resolved{
		Preset: PresetDefault,
		Theme: Theme{
			Appearance: Auto,
			Palette:    theme.Primer,
			ColorDepth: Auto,
			Glyphs:     Auto,
		},
		Layout: Layout{
			Width:       Width{},
			ZoneDivider: true,
			JitterGuard: true,
			Overflow:    layout.Shrink,
			ShrinkRank:  segment.DefaultShrinkRank,
		},
		Meter:    segment.DefaultMeter(),
		Segments: segment.DefaultSpecs(),
	}
}

// Override is the config's pin for each capability axis (§6.1, §6.2, §6.3,
// §6.4 rung 1).
func (r Resolved) Override() caps.Override {
	return caps.Override{
		Appearance: r.Theme.Appearance,
		Depth:      r.Theme.ColorDepth,
		Tier:       r.Theme.Glyphs,
		Width:      r.Layout.Width.Cols,
	}
}

// LayoutOptions is the fitter's half of `[layout]`, plus the glyph tier the
// divider and the truncation marker are drawn from.
func (r Resolved) LayoutOptions(c caps.Caps) layout.Options {
	return layout.Options{ZoneDivider: r.Layout.ZoneDivider, Overflow: r.Layout.Overflow, Tier: c.Tier}
}

// Style is the painter's half: the palette for the resolved appearance, the
// meter geometry, the jitter guard, and whether segments may shrink.
func (r Resolved) Style(c caps.Caps) segment.Style {
	return segment.Style{
		Caps:        c,
		Palette:     theme.For(c.Appearance),
		Painter:     paint.Painter{Mode: c.Depth.PaintMode()},
		Meter:       r.Meter,
		JitterGuard: r.Layout.JitterGuard,
		Shrink:      r.Layout.Overflow == layout.Shrink,
		ShrinkRank:  r.Layout.ShrinkRank,
	}
}
