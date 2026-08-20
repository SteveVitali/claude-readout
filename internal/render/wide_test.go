package render_test

import (
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/render"
	"github.com/SteveVitali/claude-readout/internal/schema"
	"github.com/SteveVitali/claude-readout/internal/segment"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
)

// The corpus is entirely ASCII, and every character this program chooses for
// itself is one column wide, so the width sweep it drives can only ever exercise
// text where one rune is one column. The text the program is *handed* has no
// such property: a directory named in Japanese, a branch with an emoji in it, a
// repository whose name is written in fullwidth Latin. Each of those is one rune
// and two columns, and a fitter that counted runes would fill the budget to the
// number and run past the edge — which is wrapping, the one unrecoverable
// visual failure (§5.1, §13 rule 9).
//
// This is that case as a property, at every width and every tier.
func TestWidthInvariantHoldsForWideCharacters(t *testing.T) {
	for _, state := range widePayloads() {
		for _, tier := range caps.Tiers() {
			for width := 40; width <= 250; width++ {
				in := state.input
				in.Caps.Tier = tier
				in.Caps.Width = width
				in.Caps.Appearance = caps.Dark
				in.Caps.Depth = caps.TrueColor
				line := render.Line(in)

				if strings.ContainsAny(line, "\n\r") {
					t.Fatalf("%s %s w%d: output contains a line break: %q", state.name, tier, width, line)
				}
				budget := layout.Budget(width, in.Padding)
				if printed := textwidth.Of(strip(line)); printed > budget {
					t.Fatalf("%s %s w%d: printed %d columns, budget %d: %q",
						state.name, tier, width, printed, budget, strip(line))
				}
			}
		}
	}
}

// And the same text must not change width when it is coloured, which is the
// property that catches an arithmetic that measured the escape sequences.
func TestColourDoesNotChangeWidthForWideCharacters(t *testing.T) {
	for _, state := range widePayloads() {
		for width := 40; width <= 250; width += 7 {
			coloured, plain := state.input, state.input
			coloured.Caps.Width, plain.Caps.Width = width, width
			coloured.Caps.Depth, plain.Caps.Depth = caps.TrueColor, caps.NoColor

			got := textwidth.Of(strip(render.Line(coloured)))
			want := textwidth.Of(render.Line(plain))
			if got != want {
				t.Fatalf("%s w%d: %d columns coloured, %d uncoloured", state.name, width, got, want)
			}
		}
	}
}

// The truncation marker is appended to a segment that was cut to fit, so the
// cut has to leave room for it in columns too — and it may never split a
// two-column character in half.
func TestTruncationOfWideTextStaysInsideTheBudget(t *testing.T) {
	in := render.Input{
		Payload: schema.Payload{Model: schema.Model{DisplayName: strings.Repeat("日", 40)}},
		Caps:    caps.Caps{Appearance: caps.Dark, Depth: caps.NoColor, Tier: caps.Unicode},
	}
	for width := 40; width <= 120; width++ {
		in.Caps.Width = width
		line := render.Line(in)
		budget := layout.Budget(width, in.Padding)
		if printed := textwidth.Of(line); printed > budget {
			t.Fatalf("w%d: printed %d columns, budget %d: %q", width, printed, budget, line)
		}
		if strings.ContainsRune(line, '�') {
			t.Fatalf("w%d: truncation split a character: %q", width, line)
		}
	}
}

type widePayload struct {
	name  string
	input render.Input
}

// The shapes a real machine produces. None of them is exotic: a directory is
// named by its owner, a branch by whoever pushed it, and a model's display name
// by somebody else's server.
func widePayloads() []widePayload {
	sixty := 60.0
	base := func(p schema.Payload, g git.State) render.Input {
		return render.Input{
			Payload: p,
			Git:     g,
			Home:    "/Users/x",
			Now:     1_787_200_000,
			Caps:    caps.Caps{Appearance: caps.Dark, Depth: caps.TrueColor, Tier: caps.Unicode, Width: 100},
		}
	}
	return []widePayload{
		{"a japanese path", base(schema.Payload{
			Model:     schema.Model{DisplayName: "Opus 5"},
			Workspace: schema.Workspace{CurrentDir: "/Users/x/開発/日本語のプロジェクト"},
		}, git.State{})},
		{"an emoji branch", base(schema.Payload{
			Model:     schema.Model{DisplayName: "Opus 5"},
			Workspace: schema.Workspace{CurrentDir: "/Users/x/src/app"},
		}, git.State{Repo: "app", Branch: "feature/🚀-launch", Unstaged: 3})},
		{"a fullwidth model name", base(schema.Payload{
			Model: schema.Model{DisplayName: "ＯＰＵＳ　５"},
		}, git.State{})},
		{"a korean repository", base(schema.Payload{
			Model:     schema.Model{DisplayName: "Sonnet 5"},
			Workspace: schema.Workspace{CurrentDir: "/Users/x/한국어/저장소"},
		}, git.State{Repo: "저장소", Branch: "주요", Staged: 1, Ahead: 2})},
		{"wide text in every field at once", base(schema.Payload{
			Model:     schema.Model{DisplayName: "🚀 Opus 5 🚀"},
			Workspace: schema.Workspace{CurrentDir: "/Users/x/日本語/한국어/中文/project"},
			Cost:      schema.Cost{TotalCostUSD: 12.34, TotalLinesAdded: 999, TotalLinesRemoved: 111},
			ContextWindow: schema.ContextWindow{
				TotalInputTokens: 120000, ContextWindowSize: 200000, UsedPercentage: &sixty,
			},
		}, git.State{Repo: "中文", Branch: "機能/新しい", Unstaged: 12, Behind: 4})},
	}
}

// §13 rule 6 puts one divider between the zones — "once between identity and
// numbers". That was a property of a hardcoded segment list until config made
// the list the user's, at which point an interleaved one (L, R, L, R) would
// have drawn a divider at every crossing. The zone is what decides the side;
// the order within a side is still the order it was written in.
func TestOneZoneDividerWhateverOrderTheConfigIsWrittenIn(t *testing.T) {
	interleaved := []segment.Spec{
		{Kind: segment.KindModel, Zone: "L", Rank: 0},
		{Kind: segment.KindCost, Zone: "R", Rank: 30},
		{Kind: segment.KindPath, Zone: "L", Rank: 20},
		{Kind: segment.KindContext, Zone: "R", Rank: 25},
		{Kind: segment.KindGit, Zone: "L", Rank: 25},
	}
	cfg := config.Default()
	cfg.Segments = interleaved

	in := render.Input{
		Payload: schema.Payload{
			Model:     schema.Model{DisplayName: "Opus 5"},
			Workspace: schema.Workspace{CurrentDir: "/Users/x/src/app"},
			Cost:      schema.Cost{TotalCostUSD: 1.5},
		},
		Git:    git.State{Repo: "app", Branch: "main"},
		Home:   "/Users/x",
		Config: cfg,
		Caps:   caps.Caps{Appearance: caps.Dark, Depth: caps.NoColor, Tier: caps.Unicode},
	}
	for width := 40; width <= 250; width++ {
		in.Caps.Width = width
		line := render.Line(in)
		divider := layout.Zone(layout.Options{Tier: in.Caps.Tier})
		if n := strings.Count(line, divider); n > 1 {
			t.Fatalf("w%d: %d zone dividers on one line: %q", width, n, line)
		}
	}

	// And the sides are what the config said, not what the order implied.
	in.Caps.Width = 200
	line := render.Line(in)
	divider := layout.Zone(layout.Options{Tier: in.Caps.Tier})
	left, right, found := strings.Cut(line, divider)
	if !found {
		t.Fatalf("no divider at all: %q", line)
	}
	if !strings.Contains(left, "Opus 5") || !strings.Contains(left, "app") {
		t.Errorf("the identity zone lost a segment: %q", left)
	}
	if !strings.Contains(right, "$1.50") || !strings.Contains(right, "ctx") {
		t.Errorf("the numbers zone lost a segment: %q", right)
	}
}
