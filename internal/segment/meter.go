package segment

// MeterStyle is §8's `[meter] style`. Every style draws consumed and unconsumed
// cells with the *same* character in different colours, so a bar can never be
// composed from two fonts (§13 rule 2) — what changes between styles is which
// character, and how much of the terminal background shows through it.
type MeterStyle string

const (
	// MeterShade is the default: a solid consumed run against a 50% dither
	// track, so the untouched part reads as a translucent groove rather than a
	// painted slab (§13 rule 3).
	MeterShade MeterStyle = "shade"
	// MeterSolid paints the whole bar opaque — legible on terminals whose
	// background makes a dithered track disappear.
	MeterSolid MeterStyle = "solid"
	// MeterRule draws a thin horizontal rule instead of a bar: the same length
	// encoding at a fraction of the ink.
	MeterRule MeterStyle = "rule"
	// MeterNone drops the bar and keeps the reading. Length no longer encodes
	// the value redundantly, so this is a deliberate choice, not a fallback.
	MeterNone MeterStyle = "none"
)

// AllMeterStyles is the set a `style` value is validated against.
func AllMeterStyles() []MeterStyle { return []MeterStyle{MeterShade, MeterSolid, MeterRule, MeterNone} }

// Meter is §8's `[meter]` table, resolved.
type Meter struct {
	// ContextCells and LimitCells are the bar lengths. The context meter is
	// the one watched continuously, so it gets the length; below roughly eight
	// cells a bar stops reading as a meter and turns into a speck of colour.
	ContextCells int
	LimitCells   int
	// ContextMinCells and LimitMinCells are the shortest a bar is drawn when
	// the line is out of room. Below that the bar goes and its number stays.
	// A floor at or above the length means "do not shorten this one".
	ContextMinCells int
	LimitMinCells   int
	// WarnAt and DangerAt are the percentages at which the heat ramp steps.
	WarnAt   float64
	DangerAt float64
	Style    MeterStyle
}

// DefaultMeter is §8's defaults, which are the reference implementation's
// behaviour.
func DefaultMeter() Meter {
	return Meter{
		ContextCells:    BarContext,
		LimitCells:      BarLimit,
		ContextMinCells: BarContextMin,
		LimitMinCells:   BarLimitMin,
		WarnAt:          defaultWarnAt,
		DangerAt:        defaultDangerAt,
		Style:           MeterShade,
	}
}

// glyphs returns the character used for a fully consumed cell and the one used
// for the track and the boundary. MeterShade is the only style that differs
// between the two, and that difference is the translucency §13 rule 3 asks for.
func (m Meter) glyphs(g Glyphs) (full, track string) {
	switch m.Style {
	case MeterSolid:
		return g.Full, g.Full
	case MeterRule:
		return g.Rule, g.Rule
	default:
		return g.Full, g.Track
	}
}
