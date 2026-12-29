package render_test

import (
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/render"
	"github.com/SteveVitali/claude-readout/internal/segment"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
)

// configs is a spread of resolved configs, each moving one thing off its
// default. They are used twice: once to prove each key reaches the line, and
// once to prove the width invariant survives all of them.
func configs() map[string]config.Resolved {
	with := func(fn func(*config.Resolved)) config.Resolved {
		r := config.Default()
		fn(&r)
		return r
	}
	return map[string]config.Resolved{
		"default":            config.Default(),
		"no zone divider":    with(func(r *config.Resolved) { r.Layout.ZoneDivider = false }),
		"no jitter guard":    with(func(r *config.Resolved) { r.Layout.JitterGuard = false }),
		"solid meters":       with(func(r *config.Resolved) { r.Meter.Style = segment.MeterSolid }),
		"rule meters":        with(func(r *config.Resolved) { r.Meter.Style = segment.MeterRule }),
		"no meters":          with(func(r *config.Resolved) { r.Meter.Style = segment.MeterNone }),
		"tiny meters":        with(func(r *config.Resolved) { r.Meter.ContextCells, r.Meter.LimitCells = 1, 1 }),
		"huge meters":        with(func(r *config.Resolved) { r.Meter.ContextCells, r.Meter.LimitCells = 64, 64 }),
		"zero-cell meters":   with(func(r *config.Resolved) { r.Meter.ContextCells, r.Meter.LimitCells = 0, 0 }),
		"everything at heat": with(func(r *config.Resolved) { r.Meter.WarnAt, r.Meter.DangerAt = 0, 0 }),
		"minimal preset":     preset(config.PresetMinimal),
		"compact preset":     preset(config.PresetCompact),
		"classic preset":     preset(config.PresetClassic),
		"no floors": with(func(r *config.Resolved) {
			r.Meter.ContextMinCells, r.Meter.LimitMinCells = 0, 0
			for i := range r.Segments {
				r.Segments[i].MinWidth = 1
			}
		}),
		"nothing shortens": with(func(r *config.Resolved) {
			r.Meter.ContextMinCells, r.Meter.LimitMinCells = 64, 64
			for i := range r.Segments {
				r.Segments[i].MinWidth = 1000
			}
		}),
		"names shorten first": with(func(r *config.Resolved) { r.Layout.ShrinkRank = 1000 }),
		"names shorten last":  with(func(r *config.Resolved) { r.Layout.ShrinkRank = 0 }),
		"all one rank": with(func(r *config.Resolved) {
			for i := range r.Segments {
				r.Segments[i].Rank = 5
			}
		}),
		"everything droppable": with(func(r *config.Resolved) {
			for i := range r.Segments {
				r.Segments[i].Rank = 90 - i
			}
		}),
		"all in one zone": with(func(r *config.Resolved) {
			for i := range r.Segments {
				r.Segments[i].Zone = segment.ZoneLeft
			}
		}),
		"one segment": with(func(r *config.Resolved) {
			r.Segments = []segment.Spec{segment.DefaultSpecFor(segment.KindContext, "")}
		}),
		"long labels": with(func(r *config.Resolved) {
			for i := range r.Segments {
				r.Segments[i].Label = strings.Repeat("label", 8)
			}
		}),
		"custom segment": with(func(r *config.Resolved) {
			r.Segments = append(r.Segments, segment.Spec{Kind: segment.KindCustom,
				Zone: segment.ZoneRight, Rank: segment.RankCustom, Command: "echo hi",
				TimeoutMS: 50, CacheTTLS: 10})
		}),
	}
}

func preset(name string) config.Resolved {
	r, _ := config.Load(config.Options{
		Env: func(k string) (string, bool) {
			if k == config.EnvPreset {
				return name, true
			}
			return "", false
		},
	})
	return r
}

// Never wrap (§5.1, invariant 3). The width invariant is not a property of the
// default config — it is a property of the fitter, so it has to hold for every
// configuration a user can reach, not just the one the corpus pins.
func TestWidthInvariantHoldsUnderEveryConfig(t *testing.T) {
	c := loadCorpus(t)
	states := statePayloads(t, c)
	for name, cfg := range configs() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, state := range states {
				for width := 40; width <= 250; width++ {
					in := state.input
					in.Caps.Width = width
					in.Config = cfg
					line := render.Line(in)

					if strings.ContainsAny(line, "\n\r") {
						t.Fatalf("%s w%d: output contains a line break: %q", state.name, width, line)
					}
					budget := budgetOf(in)
					if printed := textwidth.Of(strip(line)); printed > budget {
						t.Fatalf("%s w%d: printed %d columns, budget %d: %q",
							state.name, width, printed, budget, line)
					}
				}
			}
		})
	}
}

// Width is measured from uncoloured text only (§13.1), which must stay true
// whatever the config does to the glyphs a meter is drawn from.
func TestColourDoesNotChangeWidthUnderEveryConfig(t *testing.T) {
	c := loadCorpus(t)
	states := statePayloads(t, c)
	for name, cfg := range configs() {
		for _, state := range states {
			for _, width := range []int{40, 60, 85, 100, 120, 160, 250} {
				coloured := state.input
				coloured.Caps.Width = width
				coloured.Config = cfg
				plain := coloured
				plain.Caps.Depth = caps.NoColor

				got := textwidth.Of(strip(render.Line(coloured)))
				want := textwidth.Of(render.Line(plain))
				if got != want {
					t.Fatalf("%s / %s w%d: coloured render is %d columns, uncoloured is %d",
						name, state.name, width, got, want)
				}
			}
		}
	}
}

// richest is the corpus state that exercises the most segments at once, so a
// config change has something to change. Colour stays on: some keys — the heat
// thresholds — only show up in the escape sequences.
func richest(t *testing.T) render.Input {
	t.Helper()
	c := loadCorpus(t)
	var best render.Input
	longest := -1
	for _, state := range statePayloads(t, c) {
		in := state.input
		in.Caps.Width = 250
		if n := printed(render.Line(in)); n > longest {
			longest, best = n, in
		}
	}
	if longest < 0 {
		t.Fatal("no corpus states")
	}
	return best
}

// deepPath is the corpus state whose path has enough components to collapse.
// The reference elides the middle of a path, so max_width can only shorten one
// that has a middle.
func deepPath(t *testing.T) render.Input {
	t.Helper()
	for _, state := range statePayloads(t, loadCorpus(t)) {
		if state.name == "deep_path" {
			in := state.input
			in.Caps.Width = 250
			return in
		}
	}
	t.Fatal("the corpus has no deep_path state")
	return render.Input{}
}

// printed is the width the terminal will show: uncoloured runes only.
func printed(line string) int { return textwidth.Of(strip(line)) }

// Every key that claims to change the line must actually change it. A config
// key that resolves correctly and then does nothing is the most expensive kind
// of bug to find later.
func TestEachConfigKeyReachesTheLine(t *testing.T) {
	base := richest(t)
	baseline := render.Line(base)

	for _, tc := range []struct {
		name string
		set  func(*config.Resolved)
		want func(t *testing.T, before, after string)
	}{
		{"zone_divider", func(r *config.Resolved) { r.Layout.ZoneDivider = false },
			func(t *testing.T, before, after string) {
				if !strings.Contains(before, segment.Pipe) {
					t.Fatal("the default line has no zone divider to remove")
				}
				if strings.Contains(after, segment.Pipe) {
					t.Error("zone_divider = false still drew the divider")
				}
			}},
		{"jitter_guard", func(r *config.Resolved) { r.Layout.JitterGuard = false },
			func(t *testing.T, before, after string) {
				if printed(after) >= printed(before) {
					t.Error("jitter_guard = false did not shorten the line")
				}
			}},
		{"meter style none", func(r *config.Resolved) { r.Meter.Style = segment.MeterNone },
			func(t *testing.T, before, after string) {
				if strings.Contains(after, segment.Block) || strings.Contains(after, segment.Shade) {
					t.Error("style = none still drew a bar")
				}
				if !strings.Contains(before, segment.Block) {
					t.Fatal("the default line has no bar to remove")
				}
			}},
		{"meter style solid", func(r *config.Resolved) { r.Meter.Style = segment.MeterSolid },
			func(t *testing.T, _, after string) {
				if strings.Contains(after, segment.Shade) {
					t.Error("style = solid still used the translucent shade glyph")
				}
				if !strings.Contains(after, segment.Block) {
					t.Error("style = solid drew no bar")
				}
			}},
		{"meter style rule", func(r *config.Resolved) { r.Meter.Style = segment.MeterRule },
			func(t *testing.T, _, after string) {
				if !strings.Contains(after, segment.Rule) {
					t.Error("style = rule did not use the rule glyph")
				}
			}},
		{"context_cells", func(r *config.Resolved) { r.Meter.ContextCells = 4 },
			func(t *testing.T, before, after string) {
				if printed(after) >= printed(before) {
					t.Error("a shorter context meter did not shorten the line")
				}
			}},
		{"warn_at and danger_at", func(r *config.Resolved) { r.Meter.WarnAt, r.Meter.DangerAt = 0, 0 },
			func(t *testing.T, before, after string) {
				if after == before {
					t.Error("dropping both thresholds to zero did not change the heat colours")
				}
			}},

		{"context label", func(r *config.Resolved) {
			for i := range r.Segments {
				if r.Segments[i].Kind == segment.KindContext {
					r.Segments[i].Label = "used"
				}
			}
		}, func(t *testing.T, _, after string) {
			if !strings.Contains(after, "used") {
				t.Errorf("the configured label does not appear: %q", after)
			}
		}},
		{"segment removal", func(r *config.Resolved) {
			var keep []segment.Spec
			for _, s := range r.Segments {
				if s.Kind != segment.KindCost {
					keep = append(keep, s)
				}
			}
			r.Segments = keep
		}, func(t *testing.T, before, after string) {
			if !strings.Contains(before, "$") {
				t.Fatal("the default line has no cost segment to remove")
			}
			if strings.Contains(after, "$") {
				t.Error("removing the cost segment left it on the line")
			}
		}},
		{"segment reordering", func(r *config.Resolved) {
			for i, j := 0, len(r.Segments)-1; i < j; i, j = i+1, j-1 {
				r.Segments[i], r.Segments[j] = r.Segments[j], r.Segments[i]
			}
		}, func(t *testing.T, before, after string) {
			if after == before {
				t.Error("reversing the segment list did not change the line")
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Default()
			tc.set(&cfg)
			in := base
			in.Config = cfg
			tc.want(t, baseline, render.Line(in))
		})
	}
}

// max_width collapses a path to first/…/leaf, which needs a path with a middle
// to elide — so this is asserted on the corpus's deep_path state rather than on
// the two-component path the richest state happens to carry.
func TestPathMaxWidthControlsCollapse(t *testing.T) {
	in := deepPath(t)
	if !strings.Contains(strip(render.Line(in)), segment.Ellipsis) {
		t.Fatal("the deep path is not collapsed at the default max_width, so this proves nothing")
	}

	cfg := config.Default()
	for i := range cfg.Segments {
		if cfg.Segments[i].Kind == segment.KindPath {
			cfg.Segments[i].MaxWidth = 200
		}
	}
	in.Config = cfg
	if got := strip(render.Line(in)); strings.Contains(got, segment.Ellipsis) {
		t.Errorf("a max_width of 200 still collapsed the path: %q", got)
	}
}

// A custom segment shells out, so the pipeline only runs one when it is given
// something to run one with. Every pure caller — the corpus, the property
// sweep, the benchmarks — passes no runner, and gets no segment.
func TestCustomSegmentIsInertWithoutARunner(t *testing.T) {
	in := richest(t)
	in.Caps.Depth = caps.NoColor
	cfg := config.Default()
	cfg.Segments = []segment.Spec{{Kind: segment.KindCustom, Zone: segment.ZoneRight,
		Rank: segment.RankCustom, Command: "echo SHOULD-NOT-APPEAR", TimeoutMS: 50}}
	in.Config = cfg

	if got := render.Line(in); got != "" {
		t.Errorf("a custom segment rendered %q with no runner", got)
	}
}

// And with one, its output is on the line (§8's escape hatch).
func TestCustomSegmentRendersItsOutput(t *testing.T) {
	in := richest(t)
	in.Caps.Depth = caps.NoColor
	cfg := config.Default()
	cfg.Segments = []segment.Spec{{Kind: segment.KindCustom, Zone: segment.ZoneRight,
		Rank: segment.RankCustom, Command: "tmux display-message -p '#S'", TimeoutMS: 50}}
	in.Config = cfg
	in.Commands = staticCommands("session-1")

	if got := render.Line(in); got != "session-1" {
		t.Errorf("line = %q, want the custom segment's output", got)
	}
}

// Never wrap, whatever a command prints. A custom segment is the one piece of
// the line whose width the program does not control, so the fitter has to
// hold against output far larger than any terminal.
func TestWidthInvariantHoldsWithAnOverlongCustomSegment(t *testing.T) {
	c := loadCorpus(t)
	states := statePayloads(t, c)
	cfg := config.Default()
	cfg.Segments = append(cfg.Segments, segment.Spec{Kind: segment.KindCustom,
		Zone: segment.ZoneRight, Rank: segment.RankCustom, Command: "x", TimeoutMS: 50})
	long := staticCommands(strings.Repeat("wide ", 200))

	for _, state := range states {
		for width := 40; width <= 250; width++ {
			in := state.input
			in.Caps.Width = width
			in.Config = cfg
			in.Commands = long
			line := render.Line(in)

			if strings.ContainsAny(line, "\n\r") {
				t.Fatalf("%s w%d: output contains a line break: %q", state.name, width, line)
			}
			budget := budgetOf(in)
			if printed := textwidth.Of(strip(line)); printed > budget {
				t.Fatalf("%s w%d: printed %d columns, budget %d: %q",
					state.name, width, printed, budget, line)
			}
		}
	}
}

// staticCommands is a runner that answers without running anything.
type staticCommands string

func (s staticCommands) Run(segment.Spec) segment.Result {
	return segment.Result{Text: string(s)}
}
