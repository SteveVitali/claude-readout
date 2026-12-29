package render_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/corpus"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/render"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
)

// Wrapping is the one unrecoverable visual failure, so the width budget is
// inviolable (§5.1). This sweeps every payload the corpus knows across every
// width the ladder can produce and asserts the two properties that make
// wrapping impossible: the line fits, and it is one line.
//
// The Python prototype passes the equivalent check across 604 renders; this is
// the same property over 11 states, two appearances and 211 widths.
func TestWidthInvariant(t *testing.T) {
	c := loadCorpus(t)
	depths := []caps.Depth{caps.TrueColor, caps.Depth256, caps.Depth16, caps.NoColor}
	fitters := bothFitters(t)
	for _, state := range statePayloads(t, c) {
		for i, fitter := range []string{"default", "classic", "default", "classic"} {
			appearance := []caps.Appearance{caps.Dark, caps.Light}[i/2]
			for width := 40; width <= 250; width++ {
				in := state.input
				in.Config = fitters[fitter]
				in.Caps.Appearance = appearance
				in.Caps.Width = width
				// The depth is rotated through the sweep rather than nested
				// inside it: colour cannot change the printed width — that is
				// what TestColourDoesNotChangeWidth proves outright — so
				// four times the renders here would buy four times the
				// runtime and no new coverage.
				in.Caps.Depth = depths[(width+i)%len(depths)]
				line := render.Line(in)

				if strings.ContainsAny(line, "\n\r") {
					t.Fatalf("%s %s w%d %s %s: output contains a line break: %q",
						state.name, fitter, width, appearance, in.Caps.Depth, line)
				}
				budget := budgetOf(in)
				if printed := textwidth.Of(strip(line)); printed > budget {
					t.Fatalf("%s %s w%d %s %s: printed %d columns, budget %d: %q",
						state.name, fitter, width, appearance, in.Caps.Depth, printed, budget, line)
				}
			}
		}
	}
}

// Adding a colour can never desync the layout arithmetic (§13.1), so the same
// render with and without colour must occupy exactly the same columns — at
// every depth, since quantisation changes the length of the escape sequence
// (§6.2) and an arithmetic that counted bytes rather than printed runes would
// come apart exactly here.
func TestColourDoesNotChangeWidth(t *testing.T) {
	c := loadCorpus(t)
	fitters := bothFitters(t)
	for _, state := range statePayloads(t, c) {
		for _, depth := range []caps.Depth{caps.TrueColor, caps.Depth256, caps.Depth16} {
			for width := 40; width <= 250; width++ {
				coloured := state.input
				coloured.Config = fitters[[]string{"default", "classic"}[width%2]]
				coloured.Caps.Width = width
				coloured.Caps.Depth = depth
				plain := coloured
				plain.Caps.Depth = caps.NoColor

				got := textwidth.Of(strip(render.Line(coloured)))
				want := textwidth.Of(render.Line(plain))
				if got != want {
					t.Fatalf("%s w%d %s: coloured render is %d columns, uncoloured is %d",
						state.name, width, depth, got, want)
				}
			}
		}
	}
}

// What survives at any width is always the same three things: which model,
// where you are, and how full the context is.
func TestLoadBearingSegmentsSurviveEveryWidth(t *testing.T) {
	c := loadCorpus(t)
	for fitter, cfg := range bothFitters(t) {
		for _, state := range statePayloads(t, c) {
			if state.name == "empty" {
				continue // an empty payload has no model name and no location
			}
			for width := 40; width <= 250; width++ {
				in := state.input
				in.Config = cfg
				in.Caps.Width = width
				in.Caps.Depth = caps.NoColor
				line := render.Line(in)
				if !strings.Contains(line, "◆") {
					t.Fatalf("%s %s w%d: lost the model marker: %q", fitter, state.name, width, line)
				}
				if !strings.Contains(line, "ctx ") {
					t.Fatalf("%s %s w%d: lost the context meter: %q", fitter, state.name, width, line)
				}
			}
		}
	}
}

type statePayload struct {
	name  string
	input render.Input
}

// statePayloads is one representative case per session state.
func statePayloads(t *testing.T, c *corpus.Corpus) []statePayload {
	t.Helper()
	seen := map[string]bool{}
	var out []statePayload
	for _, tc := range c.Cases {
		if seen[tc.State] {
			continue
		}
		seen[tc.State] = true
		out = append(out, statePayload{name: tc.State, input: inputFor(t, tc)})
	}
	if len(out) == 0 {
		t.Fatal("no payloads")
	}
	return out
}

var sgr = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// strip removes the colour so what remains is what the terminal prints.
func strip(s string) string { return sgr.ReplaceAllString(s, "") }

// Whitespace groups; one divider separates zones (§13 rule 6) — "once between
// identity and numbers". Two dividers on a line would mean the zone model has
// come apart.
func TestExactlyOneZoneDivider(t *testing.T) {
	c := loadCorpus(t)
	for _, state := range statePayloads(t, c) {
		for width := 40; width <= 250; width++ {
			in := state.input
			in.Caps.Width = width
			in.Caps.Depth = caps.NoColor
			line := render.Line(in)
			if n := strings.Count(line, layout.Zone(layout.Options{Tier: in.Caps.Tier})); n > 1 {
				t.Fatalf("%s w%d: %d zone dividers on one line: %q", state.name, width, n, line)
			}
		}
	}
}
