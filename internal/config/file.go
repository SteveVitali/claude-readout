// Package config is §8: the TOML file, the precedence chain that layers it,
// and the resolved value the rest of the program reads.
//
// Two rules shape everything here.
//
// Every key is optional, so an absent config file and an empty config file
// render the same line as no config layer at all. The 112-case corpus is loaded
// through this package too, under `preset = "classic"`, which is what makes it
// a regression test for the chain rather than only for the renderer.
//
// And nothing in here can fail loudly. `render` is invoked on every UI event
// and has no way to show an error; a config that does not parse, or that names
// a palette this build does not have, degrades to the default for that key and
// records a problem. `config validate` is where problems are meant to be seen.
package config

import (
	"fmt"
	"strconv"
)

// File is the TOML wire format (§8). Every scalar is a pointer so that an
// absent key is distinguishable from one explicitly set to its zero value —
// `zone_divider = false` has to be able to beat a lower layer that said true.
type File struct {
	Preset *string `toml:"preset,omitempty"`

	Theme  ThemeFile  `toml:"theme"`
	Layout LayoutFile `toml:"layout"`
	Meter  MeterFile  `toml:"meter"`

	// Segments is an ordered list, so a layer that declares any `[[segment]]`
	// rows replaces the list below it wholesale. Merging ordered rows by index
	// would make the meaning of a row depend on how many rows a lower layer
	// happened to have, and merging by kind cannot express §8's own default —
	// two `rate_limit` rows differing only by window.
	//
	// An empty list is not a replacement: see resolve.
	Segments []SegmentFile `toml:"segment,omitempty"`
}

// ThemeFile is §8's `[theme]`.
type ThemeFile struct {
	Appearance *string `toml:"appearance,omitempty"`
	Palette    *string `toml:"palette,omitempty"`
	ColorDepth *string `toml:"color_depth,omitempty"`
	Glyphs     *string `toml:"glyphs,omitempty"`
}

// LayoutFile is §8's `[layout]`.
type LayoutFile struct {
	// Width is `any` because §8 spells it either as the string "auto" or as a
	// column count, and TOML has no union type. Decoding by hand here is the
	// price of not reaching for go-toml's unstable custom-marshaler interface
	// for one key, and it also lets `width = 120` work unquoted, which is what
	// a hand-editing user will write.
	Width       any   `toml:"width,omitempty"`
	ZoneDivider *bool `toml:"zone_divider,omitempty"`
	// JitterGuard pads numeric fields to their maximum width. §8 cites "§7.5"
	// for it; there is no §7.5 — the rule meant is §13 rule 5.
	JitterGuard *bool `toml:"jitter_guard,omitempty"`
	// Overflow and ShrinkRank are the fitter's: what gives when the line does
	// not fit, and where shortening names comes in that order (§13.1).
	Overflow   *string `toml:"overflow,omitempty"`
	ShrinkRank *int    `toml:"shrink_rank,omitempty"`
}

// MeterFile is §8's `[meter]`.
type MeterFile struct {
	ContextCells    *int     `toml:"context_cells,omitempty"`
	LimitCells      *int     `toml:"limit_cells,omitempty"`
	ContextMinCells *int     `toml:"context_min_cells,omitempty"`
	LimitMinCells   *int     `toml:"limit_min_cells,omitempty"`
	WarnAt          *float64 `toml:"warn_at,omitempty"`
	DangerAt        *float64 `toml:"danger_at,omitempty"`
	Style           *string  `toml:"style,omitempty"`
}

// SegmentFile is one `[[segment]]` row. The options are a flat union across
// kinds rather than a per-kind sub-table, because that is the shape §8 writes
// them in; validation is what stops `window` appearing on a `path`.
type SegmentFile struct {
	Kind string  `toml:"kind"`
	Zone *string `toml:"zone,omitempty"`
	Rank *int    `toml:"rank,omitempty"`

	ShowContextSize *bool `toml:"show_context_size,omitempty"`
	EffortRank      *int  `toml:"effort_rank,omitempty"`

	Style    *string `toml:"style,omitempty"`
	MaxWidth *int    `toml:"max_width,omitempty"`
	MinWidth *int    `toml:"min_width,omitempty"`

	Show []string `toml:"show,omitempty"`

	Label *string `toml:"label,omitempty"`

	Window    *string `toml:"window,omitempty"`
	ShowReset *bool   `toml:"show_reset,omitempty"`

	Command   *string `toml:"command,omitempty"`
	TimeoutMS *int    `toml:"timeout_ms,omitempty"`
	CacheTTLS *int    `toml:"cache_ttl_s,omitempty"`
}

// Width is `[layout] width` resolved. Cols == 0 means auto: no pin, let §6.4's
// ladder answer.
type Width struct {
	Cols int
}

// Auto reports whether the width is unpinned.
func (w Width) Auto() bool { return w.Cols <= 0 }

func (w Width) String() string {
	if w.Auto() {
		return Auto
	}
	return strconv.Itoa(w.Cols)
}

// parseWidth accepts `width = "auto"`, `width = 120`, and — because a
// hand-edited file will contain it sooner or later — `width = "120"`.
func parseWidth(v any) (Width, error) {
	switch t := v.(type) {
	case int64:
		return Width{Cols: int(t)}, nil
	case int:
		return Width{Cols: t}, nil
	case string:
		if t == Auto {
			return Width{}, nil
		}
		n, err := strconv.Atoi(t)
		if err != nil {
			return Width{}, fmt.Errorf("want a column count or %q, got %q", Auto, t)
		}
		return Width{Cols: n}, nil
	}
	return Width{}, fmt.Errorf("want a column count or %q, got %T", Auto, v)
}

// wire is the width in the form `config dump` writes, so that what it emits
// parses back to the same value.
func (w Width) wire() any {
	if w.Auto() {
		return Auto
	}
	return w.Cols
}

// merge layers over on top of f: any key set in over wins, and a declared
// segment list replaces rather than merges.
func (f File) merge(over File) File {
	out := f
	if over.Preset != nil {
		out.Preset = over.Preset
	}
	pick(&out.Theme.Appearance, over.Theme.Appearance)
	pick(&out.Theme.Palette, over.Theme.Palette)
	pick(&out.Theme.ColorDepth, over.Theme.ColorDepth)
	pick(&out.Theme.Glyphs, over.Theme.Glyphs)
	if over.Layout.Width != nil {
		out.Layout.Width = over.Layout.Width
	}
	pick(&out.Layout.ZoneDivider, over.Layout.ZoneDivider)
	pick(&out.Layout.JitterGuard, over.Layout.JitterGuard)
	pick(&out.Layout.Overflow, over.Layout.Overflow)
	pick(&out.Layout.ShrinkRank, over.Layout.ShrinkRank)
	pick(&out.Meter.ContextCells, over.Meter.ContextCells)
	pick(&out.Meter.LimitCells, over.Meter.LimitCells)
	pick(&out.Meter.ContextMinCells, over.Meter.ContextMinCells)
	pick(&out.Meter.LimitMinCells, over.Meter.LimitMinCells)
	pick(&out.Meter.WarnAt, over.Meter.WarnAt)
	pick(&out.Meter.DangerAt, over.Meter.DangerAt)
	pick(&out.Meter.Style, over.Meter.Style)
	if len(over.Segments) > 0 {
		out.Segments = over.Segments
	}
	return out
}

func pick[T any](dst **T, over *T) {
	if over != nil {
		*dst = over
	}
}

func ptr[T any](v T) *T { return &v }
