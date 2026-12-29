package config

import (
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/segment"
	"github.com/SteveVitali/claude-readout/internal/theme"
)

// resolve turns a fully-merged File into the value the pipeline reads, and
// reports everything it had to reject on the way.
//
// It is total by construction: every key that fails to resolve keeps the
// built-in default, so a Resolved is always renderable no matter what the file
// said. That is what lets `render` ignore problems entirely and `config
// validate` be the only place they are surfaced.
func resolve(f File, source string) (Resolved, Problems) {
	var ps Problems
	r := Default()

	if f.Preset != nil {
		if isOneOf(*f.Preset, Presets()) {
			r.Preset = *f.Preset
		} else {
			ps.add(source, "preset", "unknown preset %q; one of %s", *f.Preset, oneOf(Presets()))
		}
	}

	// [theme]. Each capability axis accepts "auto" — that is not a value, it
	// is the absence of a pin (§6).
	resolveEnum(&ps, source, "theme.appearance", f.Theme.Appearance,
		[]string{Auto, "light", "dark"}, &r.Theme.Appearance)
	resolveEnum(&ps, source, "theme.color_depth", f.Theme.ColorDepth,
		[]string{Auto, "truecolor", "256", "16", "none"}, &r.Theme.ColorDepth)
	resolveEnum(&ps, source, "theme.glyphs", f.Theme.Glyphs,
		[]string{Auto, "ascii", "unicode", "extended", "nerdfont"}, &r.Theme.Glyphs)
	if f.Theme.Palette != nil {
		if theme.Known(*f.Theme.Palette) {
			r.Theme.Palette = *f.Theme.Palette
		} else {
			ps.add(source, "theme.palette",
				"palette %q is not available in this build; one of %s",
				*f.Theme.Palette, oneOf(theme.Palettes()))
		}
	}

	// [layout].
	if f.Layout.Width != nil {
		switch w, err := parseWidth(f.Layout.Width); {
		case err != nil:
			ps.add(source, "layout.width", "%v", err)
		case w.Auto() || (w.Cols >= MinWidth && w.Cols <= MaxWidth):
			r.Layout.Width = w
		default:
			ps.add(source, "layout.width",
				"width %d is outside %d..%d; use %q to let detection answer",
				w.Cols, MinWidth, MaxWidth, Auto)
		}
	}
	if f.Layout.ZoneDivider != nil {
		r.Layout.ZoneDivider = *f.Layout.ZoneDivider
	}
	if f.Layout.JitterGuard != nil {
		r.Layout.JitterGuard = *f.Layout.JitterGuard
	}
	if f.Layout.Overflow != nil {
		if o := layout.Overflow(*f.Layout.Overflow); isOneOf(o, layout.Overflows()) {
			r.Layout.Overflow = o
		} else {
			ps.add(source, "layout.overflow", "unknown value %q; one of %s",
				*f.Layout.Overflow, oneOf(layout.Overflows()))
		}
	}
	resolveRank(&ps, source, "layout.shrink_rank", f.Layout.ShrinkRank, &r.Layout.ShrinkRank)

	// [meter].
	resolveCells(&ps, source, "meter.context_cells", f.Meter.ContextCells, &r.Meter.ContextCells)
	resolveCells(&ps, source, "meter.limit_cells", f.Meter.LimitCells, &r.Meter.LimitCells)
	resolveCells(&ps, source, "meter.context_min_cells", f.Meter.ContextMinCells, &r.Meter.ContextMinCells)
	resolveCells(&ps, source, "meter.limit_min_cells", f.Meter.LimitMinCells, &r.Meter.LimitMinCells)
	resolvePct(&ps, source, "meter.warn_at", f.Meter.WarnAt, &r.Meter.WarnAt)
	resolvePct(&ps, source, "meter.danger_at", f.Meter.DangerAt, &r.Meter.DangerAt)
	if r.Meter.WarnAt > r.Meter.DangerAt {
		ps.add(source, "meter.warn_at",
			"warn_at (%g) is above danger_at (%g), so the warn level can never be reached",
			r.Meter.WarnAt, r.Meter.DangerAt)
		r.Meter.WarnAt, r.Meter.DangerAt = segment.DefaultMeter().WarnAt, segment.DefaultMeter().DangerAt
	}
	if f.Meter.Style != nil {
		if isOneOf(segment.MeterStyle(*f.Meter.Style), segment.AllMeterStyles()) {
			r.Meter.Style = segment.MeterStyle(*f.Meter.Style)
		} else {
			ps.add(source, "meter.style", "unknown meter style %q; one of %s",
				*f.Meter.Style, oneOf(segment.AllMeterStyles()))
		}
	}

	// [[segment]]. A list with rows in it replaces the list below it entirely.
	// An empty list does not: a status line with no segments is not a
	// preference anyone holds, and treating `segment = []` as one would turn a
	// stray line in a config file into a blank footer with nothing to explain
	// it. To show less, list less — or use the `minimal` preset.
	//
	// A list every row of which was rejected leaves nothing to draw either, and
	// a blank footer with no explanation is the worst way to report a typo. The
	// problems say what was wrong; the line stays the default.
	effortRank := effortRankFor(r.Layout.Overflow)
	r.Segments = resolveSegments(&ps, source, f.Segments, effortRank)
	if len(r.Segments) == 0 {
		r.Segments = resolveSegments(&ps, source, builtinRows(segment.DefaultSpecs()), effortRank)
	}
	return r, ps
}

// Width bounds. The floor is the fitter's own minimum budget plus the safety
// margin — below it every payload renders the same three segments, so a
// smaller pin cannot mean anything. The ceiling is generous rather than
// meaningful: it exists to catch a typo'd 1200 before it becomes a line of
// padding.
//
// They are exported because `preview --width` is the same axis pinned from a
// flag instead of from a file, and two opinions about what a legal width is
// would be one opinion too many.
const (
	MinWidth = 40
	MaxWidth = 1000

	maxCells = 64
)

func resolveEnum(ps *Problems, source, key string, v *string, allowed []string, dst *string) {
	if v == nil {
		return
	}
	if isOneOf(*v, allowed) {
		*dst = *v
		return
	}
	ps.add(source, key, "unknown value %q; one of %s", *v, oneOf(allowed))
}

func resolveCells(ps *Problems, source, key string, v *int, dst *int) {
	if v == nil {
		return
	}
	if *v < 0 || *v > maxCells {
		ps.add(source, key, "%d cells is outside 0..%d", *v, maxCells)
		return
	}
	// Zero is allowed and means "no bar for this meter", which is what
	// [meter] style = "none" does for both at once.
	*dst = *v
}

// resolveRank reads a place in the sacrifice order. Zero is meaningful — it is
// what "never dropped" is spelled as — and there is no ceiling, because ranks
// only mean anything relative to each other.
func resolveRank(ps *Problems, source, key string, v *int, dst *int) {
	if v == nil {
		return
	}
	if *v < 0 {
		ps.add(source, key, "rank %d is negative; rank is sacrifice order, 0 means never dropped", *v)
		return
	}
	*dst = *v
}

func resolvePct(ps *Problems, source, key string, v *float64, dst *float64) {
	if v == nil {
		return
	}
	if *v < 0 || *v > 100 {
		ps.add(source, key, "%g is not a percentage in 0..100", *v)
		return
	}
	*dst = *v
}

// effortRankFor is the default `effort_rank`. Keeping effort at every width is
// affordable when the rest of the line can get shorter. A fitter that can only
// drop would pay for it with the context reading, so there effort stays where
// v0.1 ranked it. An explicit `effort_rank` wins either way.
func effortRankFor(o layout.Overflow) int {
	if o == layout.Drop {
		return segment.EffortRankClassic
	}
	return segment.RankModel
}

func resolveSegments(ps *Problems, source string, rows []SegmentFile, effortRank int) []segment.Spec {
	out := make([]segment.Spec, 0, len(rows))
	for i, row := range rows {
		key := "segment[" + itoa(i) + "]"
		kind := segment.Kind(row.Kind)
		if !segment.Known(kind) {
			ps.add(source, key+".kind", "unknown segment kind %q; one of %s",
				row.Kind, oneOf(segment.Kinds()))
			continue
		}
		spec := segment.DefaultSpecFor(kind, deref(row.Window))
		if kind == segment.KindModel {
			spec.EffortRank = effortRank
		}

		if row.Zone != nil {
			if *row.Zone == segment.ZoneLeft || *row.Zone == segment.ZoneRight {
				spec.Zone = *row.Zone
			} else {
				ps.add(source, key+".zone", "unknown zone %q; %q (identity) or %q (numbers)",
					*row.Zone, segment.ZoneLeft, segment.ZoneRight)
			}
		}
		resolveRank(ps, source, key+".rank", row.Rank, &spec.Rank)
		resolveRank(ps, source, key+".effort_rank", row.EffortRank, &spec.EffortRank)
		if row.Label != nil {
			spec.Label = *row.Label
		}
		if row.ShowContextSize != nil {
			spec.ShowContextSize = *row.ShowContextSize
		}
		if row.Style != nil {
			if *row.Style == segment.PathLeafEmphasis || *row.Style == segment.PathPlain {
				spec.PathStyle = *row.Style
			} else {
				ps.add(source, key+".style", "unknown path style %q; %q or %q",
					*row.Style, segment.PathLeafEmphasis, segment.PathPlain)
			}
		}
		if row.MaxWidth != nil {
			if *row.MaxWidth < 1 {
				ps.add(source, key+".max_width", "max_width %d must be at least 1", *row.MaxWidth)
			} else {
				spec.MaxWidth = *row.MaxWidth
			}
		}
		if row.MinWidth != nil {
			if *row.MinWidth < 1 {
				ps.add(source, key+".min_width", "min_width %d must be at least 1", *row.MinWidth)
			} else {
				spec.MinWidth = *row.MinWidth
			}
		}
		if row.Show != nil {
			spec.Show = nil
			for _, c := range row.Show {
				if !isOneOf(c, segment.AllGitCounts()) {
					ps.add(source, key+".show", "unknown git count %q; any of %s",
						c, oneOf(segment.AllGitCounts()))
					continue
				}
				spec.Show = append(spec.Show, c)
			}
		}
		if row.Window != nil && !isOneOf(*row.Window, segment.AllWindows()) {
			ps.add(source, key+".window", "unknown rate-limit window %q; one of %s",
				*row.Window, oneOf(segment.AllWindows()))
		}
		if row.ShowReset != nil {
			spec.ShowReset = *row.ShowReset
		}
		if row.Command != nil {
			spec.Command = *row.Command
		}
		if row.TimeoutMS != nil {
			if *row.TimeoutMS < 1 || *row.TimeoutMS > maxTimeoutMS {
				ps.add(source, key+".timeout_ms",
					"timeout_ms %d is outside 1..%d; a custom segment may not stall the footer",
					*row.TimeoutMS, maxTimeoutMS)
			} else {
				spec.TimeoutMS = *row.TimeoutMS
			}
		}
		if row.CacheTTLS != nil {
			if *row.CacheTTLS < 0 {
				ps.add(source, key+".cache_ttl_s", "cache_ttl_s %d is negative", *row.CacheTTLS)
			} else {
				spec.CacheTTLS = *row.CacheTTLS
			}
		}

		// Options that belong to another kind are a typo, not a preference:
		// the row will not do what it says, so say so.
		for _, m := range misplaced(kind, row) {
			ps.warn(source, key+"."+m, "%q has no effect on a %q segment", m, row.Kind)
		}
		if kind == segment.KindCustom && spec.Command == "" {
			ps.add(source, key+".command", "a custom segment needs a command to run")
		}
		out = append(out, spec)
	}
	return out
}

// maxTimeoutMS caps `timeout_ms`. The whole render has a 10 ms p99 budget
// (§5.1); a custom segment allowed to block for a second would blow it by two
// orders of magnitude, and the point of the sandbox is that it cannot.
const maxTimeoutMS = 1000

// misplaced names the options set on a row whose kind ignores them.
func misplaced(kind segment.Kind, row SegmentFile) []string {
	var out []string
	check := func(set bool, name string, kinds ...segment.Kind) {
		if !set || isOneOf(kind, kinds) {
			return
		}
		out = append(out, name)
	}
	check(row.ShowContextSize != nil, "show_context_size", segment.KindModel)
	check(row.EffortRank != nil, "effort_rank", segment.KindModel)
	check(row.Style != nil, "style", segment.KindPath)
	check(row.MaxWidth != nil, "max_width", segment.KindPath)
	check(row.MinWidth != nil, "min_width", segment.KindPath, segment.KindGit)
	check(row.Show != nil, "show", segment.KindGit)
	check(row.Label != nil, "label", segment.KindContext, segment.KindRateLimit)
	check(row.Window != nil, "window", segment.KindRateLimit)
	check(row.ShowReset != nil, "show_reset", segment.KindRateLimit)
	check(row.Command != nil, "command", segment.KindCustom)
	check(row.TimeoutMS != nil, "timeout_ms", segment.KindCustom)
	check(row.CacheTTLS != nil, "cache_ttl_s", segment.KindCustom)
	return out
}

func isOneOf[T comparable](v T, allowed []T) bool {
	for _, a := range allowed {
		if a == v {
			return true
		}
	}
	return false
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
