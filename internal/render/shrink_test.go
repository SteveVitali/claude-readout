package render_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/render"
	"github.com/SteveVitali/claude-readout/internal/sample"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// efforts is every level Claude Code documents.
var efforts = []string{"low", "medium", "high", "xhigh", "max"}

// busyInput is the sample session with everything on the line at once.
func busyInput(cfg config.Resolved) render.Input {
	s := sample.Pressure()
	in := render.Input{Payload: s.Payload, Git: s.Git, Renewal: s.Renewal,
		Now: sample.Now, Home: sample.Home, Caps: caps.Default(), Config: cfg}
	in.Caps.Depth = caps.NoColor
	return in
}

// crowded are the inputs most able to push something off the line: every
// corpus state, the busy sample, and names nobody planned for.
func crowded(t *testing.T) map[string]render.Input {
	t.Helper()
	out := map[string]render.Input{"busy": busyInput(config.Resolved{})}
	for _, state := range statePayloads(t, loadCorpus(t)) {
		out[state.name] = state.input
	}
	long := out["busy"]
	long.Payload.Model.ID = ""
	long.Payload.Model.DisplayName = "anthropic.claude-opus-5-5-v1:0 (us-east-1, provisioned)"
	long.Payload.ContextWindow.ContextWindowSize = 1_000_000
	long.Payload.Workspace.CurrentDir = "/srv/" + strings.Repeat("very-", 16) + "long"
	long.Git.Branch = strings.Repeat("日本語/", 12) + "🚀"
	out["long names"] = long
	return out
}

func shows(line, word string) bool {
	for _, f := range strings.Fields(line) {
		if f == word {
			return true
		}
	}
	return false
}

// The request this fitter exists for: the effort level is on the line at every
// width, whatever else is, in every preset but the one that asks for the old
// behaviour. Padding and tier rotate through the sweep; both only move the
// budget.
func TestEffortIsNeverHidden(t *testing.T) {
	configs := map[string]config.Resolved{}
	for _, name := range config.Presets() {
		if name != config.PresetClassic {
			configs[name] = loadedConfig(t, name)
		}
	}
	// A config whose every row claims to be load-bearing: the last resort has
	// to choose, and it does not choose effort.
	insistent := loadedConfig(t, "")
	insistent.Segments = append([]segment.Spec(nil), insistent.Segments...)
	for i := range insistent.Segments {
		insistent.Segments[i].Rank = 0
	}
	configs["everything rank 0"] = insistent

	// Subtests run in parallel with each other and not with any other test, so
	// this sweep cannot disturb the render budget that TestRenderP99 times.
	for state, base := range crowded(t) {
		for name, cfg := range configs {
			t.Run(state+"/"+name, func(t *testing.T) {
				t.Parallel()
				for _, level := range efforts {
					for width := 40; width <= 250; width++ {
						in := base
						in.Config = cfg
						in.Payload.Effort.Level = level
						in.Caps.Depth = caps.NoColor
						in.Caps.Width = width
						in.Caps.Tier = caps.Tiers()[width%len(caps.Tiers())]
						in.Padding = []int{0, 1, 6}[width%3]
						if line := render.Line(in); !shows(line, level) {
							t.Fatalf("w%d pad%d %s: %q is not on the line: %q",
								width, in.Padding, in.Caps.Tier, level, line)
						}
					}
				}
			})
		}
	}
}

// And it is not bought by hiding the other two things that must survive: at
// any width Claude Code can be used at, every model it ships fits beside its
// effort and the context reading.
func TestTheModelEffortAndContextAlwaysFitTogether(t *testing.T) {
	for _, id := range []string{"claude-sonnet-4-5-20250929", "claude-opus-5-5[1m]", "claude-haiku-5-5"} {
		for _, level := range efforts {
			in := busyInput(loadedConfig(t, ""))
			in.Payload.Model.ID, in.Payload.Effort.Level = id, level
			in.Payload.ContextWindow.ContextWindowSize = 1_000_000
			in.Caps.Width = 40
			line := render.Line(in)
			if strings.Contains(line, segment.Ellipsis) || !shows(line, level) || !shows(line, "62%") {
				t.Errorf("%s at %s in 40 columns: %q", id, level, line)
			}
		}
	}
}

// Nothing blinks: what is on the line at one width is on it at every greater
// one. v0.1 showed effort at 60 columns, hid it from 70 to 100, and showed it
// again at 110.
func TestAWiderWindowNeverHidesAnything(t *testing.T) {
	for state, in := range crowded(t) {
		in.Payload.FastMode = true
		cfg := loadedConfig(t, "")
		opts := cfg.LayoutOptions(in.Caps)
		segs := segment.Build(segment.Sources{Payload: in.Payload, Git: in.Git, Renewal: in.Renewal,
			Now: in.Now, Home: in.Home}, cfg.Style(in.Caps), cfg.Segments)

		seen := map[string]int{}
		for width := 24; width <= 400; width++ {
			on := map[string]bool{}
			for _, s := range layout.Fit(segs, layout.Budget(width, 0, opts), opts) {
				on[s.Key] = true
				if s.Key == "badges" && shows(s.Plain, "fast") {
					on["fast"] = true
				}
			}
			for key, first := range seen {
				if !on[key] {
					t.Fatalf("%s: %q is on the line at %d columns and off it at %d", state, key, first, width)
				}
			}
			for key := range on {
				if _, ok := seen[key]; !ok {
					seen[key] = width
				}
			}
		}
		if len(seen) != len(segs)+1 {
			t.Errorf("%s: %d of %d pieces ever appeared", state, len(seen), len(segs)+1)
		}
	}
}

// Where nothing had to give, the default line is the reference line, byte for
// byte: the change is only to what happens when there is not enough room.
func TestDefaultMatchesTheCorpusWhereverEverythingFits(t *testing.T) {
	cfg := loadedConfig(t, "")
	matched := 0
	for _, tc := range loadCorpus(t).Cases {
		in := inputFor(t, tc)
		in.Config = cfg
		opts := cfg.LayoutOptions(in.Caps)
		segs := segment.Build(segment.Sources{Payload: in.Payload, Git: in.Git, Renewal: in.Renewal,
			Now: in.Now, Home: in.Home}, cfg.Style(in.Caps), cfg.Segments)
		if layout.WidthOf(segs, opts) > budgetOf(in) {
			continue
		}
		matched++
		if got := render.Line(in) + "\n"; got != tc.Stdout {
			t.Errorf("%s: everything fits, but\n got: %q\nwant: %q", tc.ID, got, tc.Stdout)
		}
	}
	if matched < 20 {
		t.Errorf("only %d corpus cases fit whole; this test is not asserting much", matched)
	}
	t.Logf("%d of the corpus cases fit whole", matched)
}

// The new keys reach the line. Each moves one preference, at a width where the
// default has already had to choose.
func TestEachShrinkKeyReachesTheLine(t *testing.T) {
	at := func(width int, set func(*config.Resolved)) string {
		cfg := loadedConfig(t, "")
		cfg.Segments = append([]segment.Spec(nil), cfg.Segments...)
		set(&cfg)
		in := busyInput(cfg)
		in.Caps.Width = width
		return render.Line(in)
	}
	row := func(r *config.Resolved, kind segment.Kind) *segment.Spec {
		for i := range r.Segments {
			if r.Segments[i].Kind == kind {
				return &r.Segments[i]
			}
		}
		t.Fatalf("no %s row", kind)
		return nil
	}
	unchanged := func(*config.Resolved) {}

	for _, tc := range []struct {
		name      string
		width     int
		set       func(*config.Resolved)
		has, lost string // in the changed line, and not in it
	}{
		{"overflow = drop", 120, func(r *config.Resolved) { r.Layout.Overflow = layout.Drop },
			"~/…/a-fairly-long-project-name", "feature/"},
		{"shrink_rank after the countdowns", 140, func(r *config.Resolved) { r.Layout.ShrinkRank = 47 },
			"~/…/a-fairly-long-project-name", "→2h"},
		{"context_min_cells", 100, func(r *config.Resolved) { r.Meter.ContextMinCells = 14 },
			"████████▒▒▒▒▒▒", "███▒▒▒ "},
		{"limit_min_cells", 110, func(r *config.Resolved) { r.Meter.LimitMinCells = 8 },
			"5h  78%", "███▒  78%"},
		{"git min_width", 100, func(r *config.Resolved) { row(r, segment.KindGit).MinWidth = 100 },
			"feature/a-descriptive-branch-name", "feature/a…"},
		{"path min_width", 100, func(r *config.Resolved) { row(r, segment.KindPath).MinWidth = 100 },
			"~/…/a-fairly-long-project-name", "a-fairly-l…"},
		{"effort_rank", 60, func(r *config.Resolved) { row(r, segment.KindModel).EffortRank = 60 },
			"62%", "high"},
	} {
		before, after := at(tc.width, unchanged), at(tc.width, tc.set)
		if !strings.Contains(after, tc.has) || strings.Contains(after, tc.lost) || before == after {
			t.Errorf("%s: want %q and not %q\n before: %s\n  after: %s", tc.name, tc.has, tc.lost, before, after)
		}
	}
}

// The ladder as a reader sees it: one session per file, one line per width.
// These are rendered by this program, unlike the corpus — they are here so that
// a change to what gives, and when, shows up in review as a picture of it.
func TestShrinkGoldenFiles(t *testing.T) {
	dir := filepath.Join(goldenDir, "shrink")
	cfg := loadedConfig(t, "")
	busy := busyInput(cfg)
	busy.Payload.FastMode = true
	everyday := busyInput(cfg)
	everyday.Payload.Model.ID, everyday.Payload.Effort.Level = "claude-opus-5-5[1m]", "xhigh"
	everyday.Payload.ContextWindow.ContextWindowSize = 1_000_000
	everyday.Payload.Workspace.CurrentDir = "/home/sample/src/claude-readout"
	everyday.Payload.PR.Number = ""
	everyday.Git = git.State{Repo: "claude-readout", Branch: "main", Staged: 2, Unstaged: 5}
	ascii := busy
	ascii.Caps.Tier = caps.ASCII

	for name, in := range map[string]render.Input{"busy": busy, "everyday": everyday, "busy.ascii": ascii} {
		var b strings.Builder
		fmt.Fprintf(&b, "# The %s session at each terminal width, default config, no colour.\n", name)
		b.WriteString("# Regenerate: go test ./internal/render -run TestShrinkGoldenFiles -update\n")
		for width := 40; width <= 230; width += 10 {
			in.Caps.Width = width
			fmt.Fprintf(&b, "%3d  %s\n", width, render.Line(in))
		}
		path := filepath.Join(dir, name+".txt")
		if *update {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v (run: go test ./internal/render -run TestShrinkGoldenFiles -update)", err)
		}
		if got := b.String(); got != string(want) {
			t.Errorf("%s differs\n--- got ---\n%s--- want ---\n%s", path, got, want)
		}
	}
}
