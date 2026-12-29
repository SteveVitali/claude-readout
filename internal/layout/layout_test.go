package layout_test

import (
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// opts is the reference behaviour: the zone divider on, and v0.1's fitter,
// which keeps or drops whole segments. shrink_test.go covers the default one.
var opts = layout.Options{ZoneDivider: true, Overflow: layout.Drop}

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
		width, padding int
		drop, shrink   int
	}{
		{100, 0, 96, 96},
		{120, 0, 116, 116},
		{60, 0, 56, 56},
		// Claude Code pads both sides. Measured against 2.1.358 with a ruler
		// for a status line: at padding 1 in 80 columns, 74 printed whole and
		// 75 had its end cut off.
		{80, 1, 74, 74},
		{80, 2, 72, 72},
		{100, 2, 92, 92},
		// The floor: dropping past this stops helping, so the budget stops
		// shrinking (and the fitter shows a slightly wide line instead of an
		// empty one). A line that can shrink has somewhere to go, and keeps
		// following the window down.
		{44, 0, 40, 40},
		{40, 0, 40, 36},
		{30, 0, 40, 26},
		{10, 0, 40, 20},
		{100, 200, 40, 20},
	} {
		if got := layout.Budget(tc.width, tc.padding, opts); got != tc.drop {
			t.Errorf("drop: Budget(%d, %d) = %d, want %d", tc.width, tc.padding, got, tc.drop)
		}
		if got := layout.Budget(tc.width, tc.padding, layout.Defaults()); got != tc.shrink {
			t.Errorf("shrink: Budget(%d, %d) = %d, want %d", tc.width, tc.padding, got, tc.shrink)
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
	if got, want := layout.WidthOf(segs, opts), 3+1+3+3+3+5+3; got != want {
		t.Errorf("WidthOf = %d, want %d", got, want)
	}
	if got, want := layout.WidthOf(nil, opts), 0; got != want {
		t.Errorf("WidthOf(nil) = %d, want %d", got, want)
	}
	// Width is measured from uncoloured text only (§13.1), so painting a
	// segment must not change the arithmetic.
	painted := append([]segment.Seg(nil), segs...)
	painted[0].Text = "\x1b[38;2;1;2;3m" + painted[0].Text + "\x1b[0m"
	if layout.WidthOf(painted, opts) != layout.WidthOf(segs, opts) {
		t.Error("colour changed the measured width")
	}
}

// The glyphs on this line are multi-byte; the budget is columns.
func TestWidthOfCountsRunesNotBytes(t *testing.T) {
	s := []segment.Seg{{Key: "m", Plain: "◆ Opus 5 1M", Zone: "L", Group: "g"}}
	if got, want := layout.WidthOf(s, opts), 11; got != want {
		t.Errorf("WidthOf = %d, want %d", got, want)
	}
}

func TestFitKeepsEverythingThatFits(t *testing.T) {
	segs := []segment.Seg{seg("aaa", 0, 3, "L", "g"), seg("bbb", 30, 3, "L", "g")}
	if got := keys(layout.Fit(segs, 100, opts)); got != "aaa,bbb" {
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
	if got, want := keys(layout.Fit(segs, 21, opts)), "model,path"; got != want {
		t.Errorf("Fit = %s, want %s", got, want)
	}
	// Only load-bearing segments left: the line is as short as it may get.
	if got, want := keys(layout.Fit(segs, 1, opts)), "model"; got != want {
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
	if got, want := keys(layout.Fit(segs, 16, opts)), "ctx,seven-r"; got != want {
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
	got := keys(layout.Fit(segs, 20, opts))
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
	got := keys(layout.Fit(segs, 20, opts))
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
	if got, want := keys(layout.Fit(segs, 14, opts)), "model,small"; got != want {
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
	got := keys(layout.Fit(segs, 100, opts))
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
	if got, want := layout.Join(segs, opts), "aaa bbb   ccc  │  ddd"; got != want {
		t.Errorf("Join = %q, want %q", got, want)
	}
	if got := layout.Join(nil, opts); got != "" {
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
	if got, want := len([]rune(layout.Join(segs, opts))), layout.WidthOf(segs, opts); got != want {
		t.Errorf("Join printed %d columns, WidthOf said %d", got, want)
	}
}

// Wrapping is the one unrecoverable visual failure (§5.1, §13.9). The drop
// loop stops when only load-bearing segments remain, so when a rank-0 segment
// is on its own bigger than the budget — which config makes reachable — the
// fitter has to cut rather than overflow.
func TestFitNeverExceedsTheBudget(t *testing.T) {
	for _, budget := range []int{1, 2, 5, 40, 100} {
		for _, segs := range [][]segment.Seg{
			{seg("aaa", 0, 200, "L", "g")},
			{seg("aaa", 0, 200, "L", "g"), seg("bbb", 0, 200, "R", "h")},
			{seg("aaa", 0, 60, "L", "g"), seg("bbb", 0, 60, "L", "g"), seg("ccc", 0, 60, "R", "h")},
		} {
			got := layout.Fit(segs, budget, opts)
			if w := layout.WidthOf(got, opts); w > budget {
				t.Errorf("budget %d: fitted to %d columns: %q", budget, w, layout.Join(got, opts))
			}
			if n := len([]rune(layout.Join(got, opts))); n > budget {
				t.Errorf("budget %d: joined line is %d runes", budget, n)
			}
		}
	}
}

// A truncated segment must not leave a colour open: the escape sequence that
// opened it would otherwise leak into everything the terminal prints next.
func TestTruncationClosesTheColour(t *testing.T) {
	coloured := segment.Seg{
		Key:   "model",
		Text:  "\x1b[38;2;1;2;3m" + strings.Repeat("x", 200) + paint.Reset,
		Plain: strings.Repeat("x", 200),
		Zone:  "L", Group: "g",
	}
	line := layout.Join(layout.Fit([]segment.Seg{coloured}, 10, opts), opts)

	if !strings.HasSuffix(line, paint.Reset) {
		t.Errorf("truncated line does not end in a reset: %q", line)
	}
	if !strings.Contains(line, segment.Ellipsis) {
		t.Errorf("truncated line does not say it was cut: %q", line)
	}
	if got := len([]rune(strings.ReplaceAll(strings.ReplaceAll(line,
		"\x1b[38;2;1;2;3m", ""), paint.Reset, ""))); got != 10 {
		t.Errorf("truncated line is %d printed columns, want 10: %q", got, line)
	}
}

// A budget of zero leaves nothing to print, and printing nothing is the
// correct answer — not a partial escape sequence.
func TestTruncationToNothing(t *testing.T) {
	s := segment.Seg{Key: "a", Text: "\x1b[1mhello" + paint.Reset, Plain: "hello", Zone: "L", Group: "g"}
	if got := layout.Join(layout.Fit([]segment.Seg{s}, 0, opts), opts); strings.Contains(got, "hello") {
		t.Errorf("a zero budget printed %q", got)
	}
}
