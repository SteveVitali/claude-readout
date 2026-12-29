package layout_test

import (
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/segment"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
)

// shrinkOpts is the default [layout] table.
var shrinkOpts = layout.Defaults()

// elastic gives a segment one alternative per column from its width down to
// floor, all at one rank: a name, or a bar.
func elastic(s segment.Seg, rank, floor int) segment.Seg {
	for n := s.Cost() - 1; n >= floor; n-- {
		text := strings.Repeat(s.Key[:1], n)
		s.Alts = append(s.Alts, segment.Alt{Text: text, Plain: text, Rank: rank})
	}
	return s
}

func widths(segs []segment.Seg) map[string]int {
	out := map[string]int{}
	for _, s := range segs {
		out[s.Key] = s.Cost()
	}
	return out
}

func TestShrinkChangesNothingThatFits(t *testing.T) {
	segs := []segment.Seg{
		elastic(seg("model", 0, 10, "L", "g"), 100, 5),
		seg("path", 20, 10, "L", "g"),
	}
	got := layout.Fit(segs, 21, shrinkOpts)
	if w := layout.WidthOf(got, shrinkOpts); w != 21 || keys(got) != "model,path" {
		t.Errorf("Fit changed a line that fitted: %s at %d columns", keys(got), w)
	}
}

// The point of the whole fitter: a line one column over loses one column, not
// a segment.
func TestShrinkTakesOnlyWhatItNeeds(t *testing.T) {
	segs := []segment.Seg{
		seg("model", 0, 10, "L", "g"),
		seg("path", 20, 10, "L", "g"),
		elastic(seg("ctx", 0, 20, "R", "g"), 100, 8),
	}
	full := layout.WidthOf(segs, shrinkOpts)
	for over := 0; over <= 12; over++ {
		got := layout.Fit(segs, full-over, shrinkOpts)
		if keys(got) != "model,path,ctx" {
			t.Fatalf("%d over: Fit = %s, want everything kept", over, keys(got))
		}
		if w := widths(got)["ctx"]; w != 20-over {
			t.Errorf("%d over: the bar is %d columns, want %d", over, w, 20-over)
		}
	}
	// The bar is at its floor; now something has to go.
	if got := keys(layout.Fit(segs, full-13, shrinkOpts)); got != "model,ctx" {
		t.Errorf("13 over: Fit = %s, want the path dropped", got)
	}
}

// One scale for both kinds of step: a shrink ranked between two segments
// happens after the first has gone and before the second does.
func TestShrinkStepsInterleaveWithDropsByRank(t *testing.T) {
	segs := []segment.Seg{
		seg("model", 0, 10, "L", "g"),
		elastic(seg("path", 20, 10, "L", "g"), 65, 6),
		seg("cost", 30, 5, "L", "g"),
		seg("renew", 90, 5, "L", "g"),
	}
	for _, tc := range []struct {
		budget int
		keys   string
		path   int
	}{
		{33, "model,path,cost,renew", 10},
		{32, "model,path,cost", 10}, // renew (90) before the path shortens (65)
		{27, "model,path,cost", 10},
		{26, "model,path,cost", 9}, // then the path, a column at a time
		{23, "model,path,cost", 6},
		{22, "model,path", 10}, // then cost (30), and the path takes its room back
		{17, "model,path", 6},
		{16, "model", 0},
	} {
		got := layout.Fit(segs, tc.budget, shrinkOpts)
		if keys(got) != tc.keys || widths(got)["path"] != tc.path {
			t.Errorf("budget %d: %s with path at %d, want %s with path at %d",
				tc.budget, keys(got), widths(got)["path"], tc.keys, tc.path)
		}
	}
}

// Two names at the same rank share the loss: the longer one gives until they
// are level.
func TestShrinkLevelsTheWidestFirst(t *testing.T) {
	segs := []segment.Seg{
		elastic(seg("path", 20, 20, "L", "g"), 65, 5),
		elastic(seg("branch", 25, 12, "L", "g"), 65, 5),
	}
	for _, tc := range []struct{ budget, path, branch int }{
		{33, 20, 12}, {28, 15, 12}, {25, 12, 12}, {21, 10, 10}, {11, 5, 5},
	} {
		w := widths(layout.Fit(segs, tc.budget, shrinkOpts))
		if w["path"] != tc.path || w["branch"] != tc.branch {
			t.Errorf("budget %d: path %d branch %d, want %d and %d",
				tc.budget, w["path"], w["branch"], tc.path, tc.branch)
		}
	}
}

// The rightmost of two segments of one rank goes first: the line reads from
// the left, and the five-hour window is to the left of the seven-day one.
func TestShrinkBreaksDropTiesFromTheRight(t *testing.T) {
	segs := []segment.Seg{
		seg("ctx", 0, 10, "R", "g"),
		seg("five-r", 50, 5, "R", "g"),
		seg("seven-r", 50, 5, "R", "g"),
	}
	if got := keys(layout.Fit(segs, 16, shrinkOpts)); got != "ctx,five-r" {
		t.Errorf("Fit = %s, want ctx,five-r", got)
	}
}

// A step that loses a fact is not handed back when room turns up lower down
// the ladder, because at a slightly wider window it would be gone again.
func TestStickyStepsAreNotUndone(t *testing.T) {
	badges := seg("badges", 0, 10, "L", "g")
	badges.Alts = []segment.Alt{{Text: "high", Plain: "high", Rank: 60, Sticky: true}}
	segs := []segment.Seg{badges, seg("pr", 55, 20, "L", "g")}

	for budget, want := range map[int]int{31: 10, 25: 4, 24: 4, 10: 4} {
		if got := widths(layout.Fit(segs, budget, shrinkOpts))["badges"]; got != want {
			t.Errorf("budget %d: badges are %d columns, want %d", budget, got, want)
		}
	}
}

func TestShrinkDropsDependentsWithTheirSegment(t *testing.T) {
	segs := []segment.Seg{
		seg("ctx", 0, 10, "R", "g"),
		seg("meter", 35, 20, "R", "m"),
		{Key: "reset", Text: "rrr", Plain: "rrr", Rank: 30, Zone: "R", Group: "m", Dep: "meter"},
	}
	if got := keys(layout.Fit(segs, 20, shrinkOpts)); got != "ctx" {
		t.Errorf("Fit = %s, want the dependent gone with its meter", got)
	}
}

// Two rows of one kind share their keys. Losing one takes only its own details.
func TestShrinkKeepsTheOtherRowsDependents(t *testing.T) {
	dep := func(text, zone string) segment.Seg {
		return segment.Seg{Key: "counts", Text: text, Plain: text, Rank: 28, Zone: zone, Group: "place", Dep: "branch"}
	}
	segs := []segment.Seg{
		seg("branch", 0, 10, "L", "place"), dep("+1", "L"),
		seg("branch", 90, 10, "R", "place"), dep("+2", "R"),
	}
	got := layout.Fit(segs, 20, shrinkOpts)
	if keys(got) != "branch,counts" || got[1].Plain != "+1" {
		t.Errorf("Fit = %s (%q), want the first branch with its own counts", keys(got), got[len(got)-1].Plain)
	}
}

// Rank 0 is never dropped while there is anything else to give. When there is
// not, wrapping is still worse — so the line goes from the right, and what the
// model is and how it is being run go last.
func TestShrinkForcedDropsKeepTheIdentity(t *testing.T) {
	kind := func(s segment.Seg, k segment.Kind) segment.Seg { s.Kind = k; return s }
	segs := []segment.Seg{
		kind(seg("ctx", 0, 10, "L", "g"), segment.KindContext),
		kind(seg("model", 0, 10, "L", "g"), segment.KindModel),
		kind(seg("badges", 0, 5, "L", "g"), segment.KindModel),
		kind(seg("text", 0, 10, "R", "g"), segment.KindCustom),
	}
	for _, tc := range []struct {
		budget int
		want   string
	}{
		{42, "ctx,model,badges,text"}, {41, "ctx,model,badges"}, {27, "ctx,model,badges"},
		{26, "model,badges"}, {16, "model,badges"}, {15, "model"}, {3, "model"},
	} {
		got := layout.Fit(segs, tc.budget, shrinkOpts)
		if keys(got) != tc.want {
			t.Errorf("budget %d: Fit = %s, want %s", tc.budget, keys(got), tc.want)
		}
	}
}

// The invariants, over every budget: the line fits, what it prints is what was
// measured, and a segment seen at one budget is seen at every larger one.
func TestShrinkInvariants(t *testing.T) {
	for _, divider := range []bool{true, false} {
		o := layout.Options{ZoneDivider: divider, Overflow: layout.Shrink}
		segs := []segment.Seg{
			seg("model", 0, 12, "L", "model"),
			seg("effort", 0, 5, "L", "model"),
			elastic(seg("path", 20, 26, "L", "place"), 65, 12),
			elastic(seg("branch", 25, 40, "L", "place"), 65, 12),
			seg("xtra", 70, 5, "L", "place"),
			elastic(seg("ctx", 0, 23, "R", "ctx"), 100, 8),
			seg("money", 30, 7, "R", "cost"),
			elastic(seg("five", 35, 16, "R", "five"), 100, 7),
			{Key: "zreset", Text: "zzz", Plain: "zzz", Rank: 50, Zone: "R", Group: "five", Dep: "five"},
		}
		natural := layout.WidthOf(segs, o)
		var before []segment.Seg
		for budget := 0; budget <= natural+5; budget++ {
			got := layout.Fit(segs, budget, o)
			joined := textwidth.Of(layout.Join(got, o))
			if joined > budget {
				t.Fatalf("budget %d: printed %d columns", budget, joined)
			}
			if w := layout.WidthOf(got, o); w != joined {
				t.Fatalf("budget %d: WidthOf says %d, Join printed %d", budget, w, joined)
			}
			now := widths(got)
			for _, s := range before {
				if _, ok := now[s.Key]; !ok {
					t.Fatalf("%q is on the line at budget %d and gone at %d", s.Key, budget-1, budget)
				}
			}
			before = got
		}
		if layout.WidthOf(before, o) != natural {
			t.Errorf("the line is not whole at its natural width of %d", natural)
		}
	}
}

func TestShrinkOfNothing(t *testing.T) {
	if got := layout.Join(layout.Fit(nil, 40, shrinkOpts), shrinkOpts); got != "" {
		t.Errorf("Fit(nil) printed %q", got)
	}
}
