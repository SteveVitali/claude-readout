// Package theme holds the built-in palettes. Every value was checked against
// its background before it shipped (§13 rule 4): text >= 4.5:1, fills >= 3:1
// on the background and >= 2.5:1 against the track, and the track itself
// 1.6-1.9:1 so the empty half of a meter reads as a groove rather than
// disappearing.
package theme

import (
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/paint"
)

// Heat is one level of the measurement ramp in two tones (§13 rule 4). A bar
// is a large field of colour and a percentage is a few pixels of stroke, so
// they need different contrast: Fill paints the bar, Text paints the digits.
type Heat struct {
	Fill paint.RGB
	Text paint.RGB
}

// Palette is one appearance's complete colour vocabulary. Exactly three
// families carry saturation — accent (identity), location (where you are) and
// heat (measurement) — so that anything coloured is a number you may need to
// act on (§13 rule 1).
type Palette struct {
	Good   Heat
	Warn   Heat
	Danger Heat

	// Track is the unconsumed part of a meter: U+2592 at ~50% coverage, a
	// groove the terminal background shows through rather than a slab of
	// paint bolted onto someone's colour scheme (§13 rule 3).
	Track paint.RGB

	Accent    paint.RGB
	Location  paint.RGB
	Primary   paint.RGB
	Secondary paint.RGB
	Muted     paint.RGB
}

// Light is verified against #FAFAFA.
var Light = Palette{
	Good:      Heat{Fill: paint.RGB{R: 26, G: 127, B: 55}, Text: paint.RGB{R: 17, G: 99, B: 41}},
	Warn:      Heat{Fill: paint.RGB{R: 176, G: 120, B: 0}, Text: paint.RGB{R: 125, G: 78, B: 0}},
	Danger:    Heat{Fill: paint.RGB{R: 207, G: 34, B: 46}, Text: paint.RGB{R: 164, G: 14, B: 38}},
	Track:     paint.RGB{R: 154, G: 167, B: 180},
	Accent:    paint.RGB{R: 188, G: 76, B: 0},
	Location:  paint.RGB{R: 5, G: 80, B: 174},
	Primary:   paint.RGB{R: 31, G: 35, B: 40},
	Secondary: paint.RGB{R: 87, G: 96, B: 106},
	Muted:     paint.RGB{R: 110, G: 119, B: 129},
}

// Dark is verified against #0D1117.
var Dark = Palette{
	Good:      Heat{Fill: paint.RGB{R: 63, G: 185, B: 80}, Text: paint.RGB{R: 86, G: 211, B: 100}},
	Warn:      Heat{Fill: paint.RGB{R: 210, G: 153, B: 34}, Text: paint.RGB{R: 227, G: 179, B: 65}},
	Danger:    Heat{Fill: paint.RGB{R: 248, G: 81, B: 73}, Text: paint.RGB{R: 255, G: 123, B: 114}},
	Track:     paint.RGB{R: 74, G: 84, B: 96},
	Accent:    paint.RGB{R: 240, G: 136, B: 62},
	Location:  paint.RGB{R: 121, G: 192, B: 255},
	Primary:   paint.RGB{R: 230, G: 237, B: 243},
	Secondary: paint.RGB{R: 177, G: 186, B: 196},
	Muted:     paint.RGB{R: 125, G: 133, B: 144},
}

// For returns the palette for an appearance, defaulting to dark — the same
// last rung as §6.1's ladder.
func For(a caps.Appearance) Palette {
	if a == caps.Light {
		return Light
	}
	return Dark
}

// Thresholds are the percentages at which a meter changes colour ([meter]
// warn_at / danger_at, §8). They travel with the call rather than living in a
// package variable so that two meters configured differently can be painted in
// one process — and so that nothing has to be reset between tests.
type Thresholds struct {
	Warn   float64
	Danger float64
}

// DefaultThresholds are §8's defaults, which are also the reference
// implementation's behaviour.
func DefaultThresholds() Thresholds { return Thresholds{Warn: WarnAt, Danger: DangerAt} }

// HeatFor picks the level for a measured percentage. The thresholds are the
// meter's, not the caller's: a percentage is only ever coloured by what it
// measures (§13 rule 1).
func (p Palette) HeatFor(pct float64, t Thresholds) Heat {
	switch {
	case pct >= t.Danger:
		return p.Danger
	case pct >= t.Warn:
		return p.Warn
	}
	return p.Good
}

// Default thresholds at which a meter changes colour (§8's [meter] table).
const (
	WarnAt   = 60.0
	DangerAt = 85.0
)

// Palette names, as §8's `[theme] palette` spells them.
//
// v0.1.0 ships one: Primer, the palette the reference implementation arrived
// at and the only one whose contrast has been measured (§13 rule 4, Appendix
// A). §8 also names solarized, nord, gruvbox and mono; those are v0.2.0 work
// and a config that asks for one is told so rather than silently given Primer.
const Primer = "primer"

// Palettes is the set a `palette` value is validated against.
func Palettes() []string { return []string{Primer} }

// Known reports whether a palette name is one this build can render.
func Known(name string) bool {
	for _, p := range Palettes() {
		if p == name {
			return true
		}
	}
	return false
}
