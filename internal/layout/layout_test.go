package layout_test

import (
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// seg builds a segment whose printed text is n columns of a repeated letter,
// so widths in these tests are readable at a glance.
func seg(key string, rank, n int, zone, group string) segment.Seg {
	text := strings.Repeat(key[:1], n)
	return segment.Seg{Key: key, Text: text, Plain: text, Rank: rank, Zone: zone, Group: group}
}

func keys(segs []segment.Seg) string {
	var out []string
	for _, s := range segs {
		out = append(out, s.Key)
	}
	return strings.Join(out, ",")
}

func TestBudget(t *testing.T) {
	for _, tc := range []struct {
		width, padding, want int
	}{
		{100, 0, 96},
		{120, 0, 116},
		{60, 0, 56},
		{100, 2, 94},
		// The floor: dropping past this stops helping, so the budget stops
		// shrinking (and the fitter shows a slightly wide line instead of an
		// empty one).
		{44, 0, 40},
		{40, 0, 40},
		{10, 0, 40},
		{100, 200, 40},
	} {
		if got := layout.Budget(tc.width, tc.padding); got != tc.want {
			t.Errorf("Budget(%d, %d) = %d, want %d", tc.width, tc.padding, got, tc.want)
		}
	}
}

// Whitespace groups; one divider separates zones (§13 rule 6).
func TestWidthOfCountsSpacing(t *testing.T) {
	segs := []segment.Seg{
		seg("aaa", 0, 3, "L", "one"),
		seg("bbb", 0, 3, "L", "one"), // same group: 1 column
		seg("ccc", 0, 3, "L", "two"), // new group: 3 columns
		seg("ddd", 0, 3, "R", "two"), // new zone: the divider, 5 columns
	}
	if got, want := layout.WidthOf(segs), 3+1+3+3+3+5+3; got != want {
		t.Errorf("WidthOf = %d, want %d", got, want)
	}
	if got, want := layout.WidthOf(nil), 0; got != want {
		t.Errorf("WidthOf(nil) = %d, want %d", got, want)
	}
	// Width is measured from uncoloured text only (§13.1), so painting a
	// segment must not change the arithmetic.
	painted := append([]segment.Seg(nil), segs...)
	painted[0].Text = "\x1b[38;2;1;2;3m" + painted[0].Text + "\x1b[0m"
	if layout.WidthOf(painted) != layout.WidthOf(segs) {
		t.Error("colour changed the measured width")
	}
}

// The glyphs on this line are multi-byte; the budget is columns.
func TestWidthOfCountsRunesNotBytes(t *testing.T) {
	s := []segment.Seg{{Key: "m", Plain: "◆ Opus 5 1M", Zone: "L", Group: "g"}}
	if got, want := layout.WidthOf(s), 11; got != want {
		t.Errorf("WidthOf = %d, want %d", got, want)
	}
}

func TestFitKeepsEverythingThatFits(t *testing.T) {
	segs := []segment.Seg{seg("aaa", 0, 3, "L", "g"), seg("bbb", 30, 3, "L", "g")}
	if got := keys(layout.Fit(segs, 100)); got != "aaa,bbb" {
		t.Errorf("Fit = %s, want everything kept", got)
	}
}

// Drop by descending rank; rank 0 is load-bearing and never dropped.
func TestFitDropsHighestRankFirst(t *testing.T) {
	segs := []segment.Seg{
		seg("model", 0, 10, "L", "g"),
		seg("path", 20, 10, "L", "g"),
		seg("renew", 90, 10, "L", "g"),
	}
	if got, want := keys(layout.Fit(segs, 21)), "model,path"; got != want {
		t.Errorf("Fit = %s, want %s", got, want)
	}
	// Only load-bearing segments left: the line is as short as it may get.
	if got, want := keys(layout.Fit(segs, 1)), "model"; got != want {
		t.Errorf("Fit at an impossible budget = %s, want %s", got, want)
	}
}

// A tie in rank is broken by position, so the ordering is deterministic. Both
// reset countdowns carry the same rank, and the five-hour one goes first.
func TestFitBreaksRankTiesByPosition(t *testing.T) {
	segs := []segment.Seg{
		seg("ctx", 0, 10, "R", "g"),
		seg("five-r", 50, 5, "R", "g"),
		seg("seven-r", 50, 5, "R", "g"),
	}
	if got, want := keys(layout.Fit(segs, 16)), "ctx,seven-r"; got != want {
		t.Errorf("Fit = %s, want %s (the first of a tie is sacrificed first)", got, want)
	}
}

// A reset countdown without its meter is a bare duration, which is exactly the
// ambiguity §13 rule 8 exists to prevent: dropping a meter takes its
// dependants with it.
func TestFitCascadesDependents(t *testing.T) {
	segs := []segment.Seg{
		seg("ctx", 0, 10, "R", "g"),
		seg("meter", 35, 20, "R", "m"),
		{Key: "reset", Text: "rrr", Plain: "rrr", Rank: 30, Zone: "R", Group: "m", Dep: "meter"},
	}
	got := keys(layout.Fit(segs, 20))
	if strings.Contains(got, "reset") {
		t.Errorf("Fit = %s, want the dependent dropped with its meter", got)
	}
}

// A dropped dependant may not come back on its own.
func TestFitDoesNotRefillOrphans(t *testing.T) {
	segs := []segment.Seg{
		seg("ctx", 0, 10, "R", "g"),
		seg("meter", 35, 40, "R", "m"),
		{Key: "reset", Text: "r", Plain: "r", Rank: 30, Zone: "R", Group: "m", Dep: "meter"},
	}
	got := keys(layout.Fit(segs, 20))
	if strings.Contains(got, "reset") {
		t.Errorf("Fit = %s, want no orphaned dependent", got)
	}
}

// The refill pass is the reason the fitter is not a plain drop-loop: the last
// thing removed is usually far larger than the overflow that forced it, so a
// drop-loop leaves whole columns unused.
func TestFitRefillsAfterOverDropping(t *testing.T) {
	segs := []segment.Seg{
		seg("model", 0, 10, "L", "g"),
		seg("small", 20, 2, "L", "g"),
		seg("huge", 90, 40, "L", "g"),
	}
	// Dropping "huge" alone leaves room for "small", which the drop loop
	// removed first because its rank was lower.
	if got, want := keys(layout.Fit(segs, 14)), "model,small"; got != want {
		t.Errorf("Fit = %s, want %s", got, want)
	}
}

// Refill must not disturb the printed order.
func TestFitPreservesOrder(t *testing.T) {
	segs := []segment.Seg{
		seg("model", 0, 5, "L", "g"),
		seg("path", 20, 5, "L", "g"),
		seg("badges", 60, 5, "L", "g"),
		seg("ctx", 0, 5, "R", "g"),
	}
	got := keys(layout.Fit(segs, 100))
	if want := "model,path,badges,ctx"; got != want {
		t.Errorf("Fit = %s, want %s", got, want)
	}
}

func TestJoinInsertsSpacing(t *testing.T) {
	segs := []segment.Seg{
		seg("aaa", 0, 3, "L", "one"),
		seg("bbb", 0, 3, "L", "one"),
		seg("ccc", 0, 3, "L", "two"),
		seg("ddd", 0, 3, "R", "two"),
	}
	if got, want := layout.Join(segs), "aaa bbb   ccc  │  ddd"; got != want {
		t.Errorf("Join = %q, want %q", got, want)
	}
	if got := layout.Join(nil); got != "" {
		t.Errorf("Join(nil) = %q, want empty", got)
	}
}

// Join and WidthOf must agree, or the fitter is measuring something the
// renderer does not print.
func TestJoinWidthMatchesWidthOf(t *testing.T) {
	segs := []segment.Seg{
		seg("aaa", 0, 3, "L", "one"),
		seg("bbb", 0, 4, "L", "two"),
		seg("ccc", 0, 5, "R", "three"),
	}
	if got, want := len([]rune(layout.Join(segs))), layout.WidthOf(segs); got != want {
		t.Errorf("Join printed %d columns, WidthOf said %d", got, want)
	}
}
