package config

import (
	"bytes"
	"fmt"

	"github.com/pelletier/go-toml/v2"

	"github.com/SteveVitali/claude-readout/internal/segment"
)

// toFile is the resolved config in wire form, with every key set. It is what
// `config dump` emits and what the built-in layer is expressed as, so the two
// cannot drift: dump writes the same shape a user would have written.
func toFile(r Resolved) File {
	return File{
		Preset: ptr(r.Preset),
		Theme: ThemeFile{
			Appearance: ptr(r.Theme.Appearance),
			Palette:    ptr(r.Theme.Palette),
			ColorDepth: ptr(r.Theme.ColorDepth),
			Glyphs:     ptr(r.Theme.Glyphs),
		},
		Layout: LayoutFile{
			Width:       r.Layout.Width.wire(),
			ZoneDivider: ptr(r.Layout.ZoneDivider),
			JitterGuard: ptr(r.Layout.JitterGuard),
			Overflow:    ptr(string(r.Layout.Overflow)),
			ShrinkRank:  ptr(r.Layout.ShrinkRank),
		},
		Meter: MeterFile{
			ContextCells:    ptr(r.Meter.ContextCells),
			LimitCells:      ptr(r.Meter.LimitCells),
			ContextMinCells: ptr(r.Meter.ContextMinCells),
			LimitMinCells:   ptr(r.Meter.LimitMinCells),
			WarnAt:          ptr(r.Meter.WarnAt),
			DangerAt:        ptr(r.Meter.DangerAt),
			Style:           ptr(string(r.Meter.Style)),
		},
		Segments: segmentFiles(r.Segments),
	}
}

// segmentFile emits only the options its kind actually reads. A dumped `model`
// row carrying a `window` key would be noise at best and a copy-paste trap at
// worst — and the same rule is what makes the round-trip exact, since resolve
// warns about exactly those misplaced keys.
func segmentFile(s segment.Spec) SegmentFile {
	f := SegmentFile{Kind: string(s.Kind), Zone: ptr(s.Zone), Rank: ptr(s.Rank)}
	switch s.Kind {
	case segment.KindModel:
		f.ShowContextSize = ptr(s.ShowContextSize)
		f.EffortRank = ptr(s.EffortRank)
	case segment.KindPath:
		f.Style = ptr(s.PathStyle)
		f.MaxWidth = ptr(s.MaxWidth)
		f.MinWidth = ptr(s.MinWidth)
	case segment.KindGit:
		f.Show = s.Show
		f.MinWidth = ptr(s.MinWidth)
	case segment.KindContext:
		f.Label = ptr(s.Label)
	case segment.KindRateLimit:
		f.Window = ptr(s.Window)
		f.ShowReset = ptr(s.ShowReset)
		if s.Label != "" {
			f.Label = ptr(s.Label)
		}
	case segment.KindCustom:
		f.Command = ptr(s.Command)
		f.TimeoutMS = ptr(s.TimeoutMS)
		f.CacheTTLS = ptr(s.CacheTTLS)
	}
	return f
}

// Dump renders the fully-resolved config as TOML — §9's `config dump`. What it
// writes parses back to the same Resolved, so it doubles as the starting point
// for a hand-edited config.
func Dump(r Resolved) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("# claude-readout — fully-resolved configuration.\n")
	buf.WriteString("# Written by `claude-readout config dump`; every key is shown at its\n")
	buf.WriteString("# effective value, including the ones you did not set.\n\n")

	enc := toml.NewEncoder(&buf)
	enc.SetIndentTables(false)
	if err := enc.Encode(toFile(r)); err != nil {
		return nil, fmt.Errorf("encode config: %w", err)
	}
	return buf.Bytes(), nil
}

// Parse decodes a config file's bytes and resolves them against the built-in
// defaults, without touching the filesystem or the environment. It is what
// makes a dump round-trippable in a test, and what `config validate` uses to
// check a file on its own terms.
func Parse(source string, b []byte) (Resolved, Problems) {
	var ps Problems
	f := decode(source, b, &ps)
	r, rps := resolve(defaultFile().merge(f), source)
	return r, append(ps, rps...)
}

// Starter is the commented config `config edit` writes when there is no file
// yet. It sets nothing: every line is the default, so uncommenting one is a
// deliberate change rather than a re-statement.
const Starter = `# claude-readout configuration.
#
# Everything here is optional, and every default equals the behaviour you get
# with no config file at all. Run ` + "`claude-readout config dump`" + ` to see the
# fully-resolved config, and ` + "`claude-readout config validate`" + ` to check this
# file.

# preset = "default"      # default | compact | minimal | powerline | ascii | classic

# [theme]
# appearance  = "auto"    # auto | light | dark
# palette     = "primer"
# color_depth = "auto"    # auto | truecolor | 256 | 16 | none
# glyphs      = "auto"    # auto | ascii | unicode | extended | nerdfont

# [layout]
# width        = "auto"   # "auto" or a column count
# zone_divider = true
# jitter_guard = true     # pad numeric fields to their maximum width
# overflow     = "shrink" # shrink: shorten bars and names, then drop | drop
# shrink_rank  = 65       # names are cut once everything ranked above this has gone

# [meter]
# context_cells     = 14
# limit_cells       = 8
# context_min_cells = 6   # shortest bar when space runs out; below it, just the number
# limit_min_cells   = 4
# warn_at           = 60
# danger_at         = 85
# style             = "shade" # shade | solid | rule | none

# Segments are an ordered list; the order here is the order on the line.
# ` + "`rank`" + ` is sacrifice order under width pressure — higher goes first, and
# rank 0 is never dropped. Listing any segment replaces the whole default list;
# ` + "`claude-readout config dump`" + ` prints that list to start from.
#
# [[segment]]
# kind = "model"
# zone = "L"
# rank = 0
# show_context_size = true
# effort_rank = 0         # the effort level's own rank; 0 = never hidden.
#                         # The default is 60 when overflow is "drop".
`
