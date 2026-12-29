package config

import (
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// Presets are §8's `preset` key: a named bundle of defaults, sitting directly
// above the built-in layer and below every file the user wrote. So a preset
// changes what you did not say, never what you did.
//
// That placement is why the preset is resolved before the rest of the merge:
// the effective preset is whatever the *highest* layer that mentions `preset`
// says, and the bundle it names is then applied at the *bottom*.
const (
	PresetDefault   = "default"
	PresetCompact   = "compact"
	PresetMinimal   = "minimal"
	PresetPowerline = "powerline"
	PresetASCII     = "ascii"
	PresetClassic   = "classic"
)

// Presets is the set a `preset` value is validated against, in the order
// `config` output lists them.
func Presets() []string {
	return []string{PresetDefault, PresetCompact, PresetMinimal, PresetPowerline, PresetASCII,
		PresetClassic}
}

// presetFile is the layer a preset contributes. An unknown name contributes
// nothing — validation reports it; render still draws a line.
func presetFile(name string) File {
	switch name {
	case PresetCompact:
		// Same information, less of the terminal: shorter bars, a path that
		// collapses sooner. Nothing is dropped, so nothing is lost.
		return File{
			Layout: LayoutFile{ZoneDivider: ptr(false)},
			Meter:  MeterFile{ContextCells: ptr(8), LimitCells: ptr(6)},
			Segments: withPath(segment.DefaultSpecs(), func(s *segment.Spec) {
				s.MaxWidth = 18
			}),
		}
	case PresetMinimal:
		// The three things that survive every width anyway (rank 0 and the
		// path), and nothing else.
		return File{
			Meter: MeterFile{ContextCells: ptr(10)},
			Segments: builtinRows([]segment.Spec{
				segment.DefaultSpecFor(segment.KindModel, ""),
				segment.DefaultSpecFor(segment.KindPath, ""),
				segment.DefaultSpecFor(segment.KindContext, ""),
			}),
		}
	case PresetPowerline:
		// Pins the glyph tier the powerline look needs. The separators
		// themselves are glyph-set work: this preset gets them when the tier
		// glyph sets land, without the user changing anything.
		return File{Theme: ThemeFile{Glyphs: ptr("nerdfont")}}
	case PresetASCII:
		// A complete, supported experience, not a punishment (§13.2).
		return File{Theme: ThemeFile{Glyphs: ptr("ascii")}}
	case PresetClassic:
		// v0.1's line: whole segments are kept or dropped, and effort is a
		// detail like any other. It says nothing about segments, so it means
		// the same to someone who lists their own. The frozen corpus renders
		// under this preset, which makes it a promise.
		return File{Layout: LayoutFile{Overflow: ptr(string(layout.Drop))}}
	}
	return File{}
}

// withPath copies the default list, applies fn to the path row, and returns it
// in wire form.
func withPath(specs []segment.Spec, fn func(*segment.Spec)) []SegmentFile {
	out := append([]segment.Spec(nil), specs...)
	for i := range out {
		if out[i].Kind == segment.KindPath {
			fn(&out[i])
		}
	}
	return builtinRows(out)
}

// builtinRows is a segment list this program supplies rather than the user. It
// leaves open the one default that depends on another key: effort_rank follows
// `[layout] overflow`, which a layer above may still set.
func builtinRows(specs []segment.Spec) []SegmentFile {
	rows := segmentFiles(specs)
	for i := range rows {
		rows[i].EffortRank = nil
	}
	return rows
}

// segmentFiles turns resolved specs back into wire rows, so a preset can be
// expressed as the same File a user would have written.
func segmentFiles(specs []segment.Spec) []SegmentFile {
	out := make([]SegmentFile, 0, len(specs))
	for _, s := range specs {
		out = append(out, segmentFile(s))
	}
	return out
}
