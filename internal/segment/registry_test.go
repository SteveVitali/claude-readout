package segment

import (
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/paint"
)

// The default spec list must reproduce the reference implementation exactly:
// the same kinds, in the same order, at the same ranks. It is the row the
// corpus renders through, so a change here is a change to 112 golden files.
func TestDefaultSpecsAreTheReferenceLine(t *testing.T) {
	specs := DefaultSpecs()
	want := []struct {
		kind Kind
		zone string
		rank int
	}{
		{KindModel, ZoneLeft, 0},
		{KindPath, ZoneLeft, 20},
		{KindGit, ZoneLeft, 25},
		{KindPR, ZoneLeft, 55},
		{KindContext, ZoneRight, 0},
		{KindCost, ZoneRight, 30},
		{KindRateLimit, ZoneRight, 35},
		{KindRateLimit, ZoneRight, 45},
		{KindRenew, ZoneRight, 90},
	}
	if len(specs) != len(want) {
		t.Fatalf("default list has %d rows, want %d", len(specs), len(want))
	}
	for i, w := range want {
		got := specs[i]
		if got.Kind != w.kind || got.Zone != w.zone || got.Rank != w.rank {
			t.Errorf("row %d = {%s %s %d}, want {%s %s %d}",
				i, got.Kind, got.Zone, got.Rank, w.kind, w.zone, w.rank)
		}
	}
}

// Every kind in the default list must have a builder, or a default config
// would silently render less than it says.
func TestEveryDefaultKindIsRegistered(t *testing.T) {
	for _, s := range DefaultSpecs() {
		if !Known(s.Kind) {
			t.Errorf("default list names %q, which has no builder", s.Kind)
		}
	}
	for _, k := range Kinds() {
		if !Known(k) {
			t.Errorf("Kinds() returned %q, which has no builder", k)
		}
	}
}

// A secondary detail is never more important than the segment it hangs off:
// raising a segment's priority raises its details with it, and lowering it
// leaves the details where they were.
func TestSubRankNeverOutranksItsSegment(t *testing.T) {
	s := richSources()
	st := plainStyle()

	for _, rank := range []int{0, 25, 50, 99} {
		for _, kind := range []Kind{KindModel, KindGit, KindContext, KindCost, KindRateLimit} {
			spec := DefaultSpecFor(kind, "")
			spec.Rank = rank
			segs := Build(s, st, []Spec{spec})
			if len(segs) < 2 {
				continue
			}
			primary := segs[0]
			if primary.Rank != rank {
				t.Errorf("%s at rank %d: primary segment got rank %d", kind, rank, primary.Rank)
			}
			for _, detail := range segs[1:] {
				if detail.Rank < primary.Rank {
					t.Errorf("%s at rank %d: detail %q got rank %d, below its segment's %d",
						kind, rank, detail.Key, detail.Rank, primary.Rank)
				}
			}
		}
	}
}

// One glyph per meter, in every style (§13 rule 2): a bar can never be drawn
// from two fonts, so each style has exactly one character for the fill and one
// for the track — and `shade` is the only style where they differ, which is
// the translucency §13 rule 3 asks for.
func TestEveryMeterStyleUsesOneGlyphPair(t *testing.T) {
	for _, style := range AllMeterStyles() {
		st := plainStyle()
		st.Meter.Style = style
		for pct := 0.0; pct <= 100.0; pct += 0.7 {
			got := st.meter(pct, BarContext)
			if style == MeterNone {
				if got != "" {
					t.Fatalf("style none drew %q", got)
				}
				continue
			}
			full, track := st.meterGlyphs()
			for _, r := range got {
				if string(r) != full && string(r) != track {
					t.Fatalf("style %s at %v drew %q; only %q and %q are allowed",
						style, pct, string(r), full, track)
				}
			}
			if n := len([]rune(got)); n != BarContext {
				t.Fatalf("style %s at %v drew %d cells, want %d", style, pct, n, BarContext)
			}
		}
	}
}

// The `show` list selects which git counts appear. The branch itself is the
// segment, so it is always there — `show` prices the details, not the identity.
func TestGitShowFiltersCounts(t *testing.T) {
	s := richSources()
	st := plainStyle()

	spec := DefaultSpecFor(KindGit, "")
	spec.Show = []string{ShowStaged}
	segs := Build(s, st, []Spec{spec})

	if len(segs) != 2 {
		t.Fatalf("got %d segments, want the branch and its counts (drift is not shown)", len(segs))
	}
	plain := segs[1].Plain
	if !strings.Contains(plain, "+2") {
		t.Errorf("counts %q lost the staged count they were told to show", plain)
	}
	for _, unwanted := range []string{"~5", "?1", "!1"} {
		if strings.Contains(plain, unwanted) {
			t.Errorf("counts %q show %q, which is not in the show list", plain, unwanted)
		}
	}
}

// An empty `show` list is a legitimate choice: the branch, and nothing else.
func TestGitShowCanBeEmpty(t *testing.T) {
	spec := DefaultSpecFor(KindGit, "")
	spec.Show = []string{}
	segs := Build(richSources(), plainStyle(), []Spec{spec})
	if len(segs) != 1 || segs[0].Plain != "main" {
		t.Errorf("got %+v, want just the branch", segs)
	}
}

// show_reset drops the countdown without disturbing the meter it hangs off.
func TestShowResetControlsTheCountdown(t *testing.T) {
	for _, show := range []bool{true, false} {
		spec := DefaultSpecFor(KindRateLimit, WindowFiveHour)
		spec.ShowReset = show
		segs := Build(richSources(), plainStyle(), []Spec{spec})
		hasReset := len(segs) == 2
		if hasReset != show {
			t.Errorf("show_reset = %v produced %d segments", show, len(segs))
		}
	}
}

// show_context_size drops the "1M" that rides along with the model's name.
func TestShowContextSizeControlsTheWindowSuffix(t *testing.T) {
	for _, show := range []bool{true, false} {
		spec := DefaultSpecFor(KindModel, "")
		spec.ShowContextSize = show
		segs := Build(richSources(), plainStyle(), []Spec{spec})
		if got := strings.Contains(segs[0].Plain, "1M"); got != show {
			t.Errorf("show_context_size = %v gave %q", show, segs[0].Plain)
		}
	}
}

// A `path` set to plain must still print the path — only the emphasis changes,
// so the width arithmetic cannot move.
func TestPathStylePlainKeepsTheWidth(t *testing.T) {
	st := plainStyle()
	st.Painter.Mode = paint.TrueColor

	emphasised := DefaultSpecFor(KindPath, "")
	plain := emphasised
	plain.PathStyle = PathPlain

	a := Build(richSources(), st, []Spec{emphasised})[0]
	b := Build(richSources(), st, []Spec{plain})[0]

	if a.Plain != b.Plain {
		t.Errorf("path style changed the printed text: %q vs %q", a.Plain, b.Plain)
	}
	if a.Text == b.Text {
		t.Error("path style plain painted the same thing as leaf-emphasis")
	}
}

// An unknown kind cannot reach here — validation rejects it — but render is the
// hot path and never fails loudly, so if one does it costs a segment, not the
// line.
func TestUnknownKindIsSkippedRatherThanFatal(t *testing.T) {
	segs := Build(richSources(), plainStyle(), []Spec{
		{Kind: "weather", Zone: ZoneRight, Rank: 10},
		DefaultSpecFor(KindContext, ""),
	})
	for _, seg := range segs {
		if seg.Kind != KindContext {
			t.Errorf("an unknown kind produced %+v", seg)
		}
	}
	if len(segs) == 0 {
		t.Error("an unknown kind cost the rest of the line")
	}
}

// The label is the caller's when it is set and the kind's when it is not, so a
// bare `[[segment]] kind = "context"` still says "ctx".
func TestLabelFallsBackToTheKindsDefault(t *testing.T) {
	for _, tc := range []struct {
		kind   Kind
		window string
		label  string
		want   string
	}{
		{KindContext, "", "", "ctx"},
		{KindContext, "", "used", "used"},
		{KindRateLimit, WindowFiveHour, "", "5h"},
		{KindRateLimit, WindowSevenDay, "", "7d"},
		{KindRateLimit, WindowSevenDay, "week", "week"},
	} {
		spec := DefaultSpecFor(tc.kind, tc.window)
		spec.Label = tc.label
		segs := Build(richSources(), plainStyle(), []Spec{spec})
		if len(segs) == 0 {
			t.Fatalf("%s/%s built nothing", tc.kind, tc.window)
		}
		if !strings.HasPrefix(segs[0].Plain, tc.want+" ") {
			t.Errorf("%s/%s label: got %q, want it to start with %q",
				tc.kind, tc.window, segs[0].Plain, tc.want)
		}
	}
}

// A meter's plain text prices the bar at its cell count and nothing more; a
// zero-cell meter must not leave the space where the bar would have been.
func TestMeterPlainTextTracksTheCellCount(t *testing.T) {
	for _, cells := range []int{0, 1, 8, 14, 64} {
		st := plainStyle()
		st.Meter.ContextCells = cells
		segs := Build(richSources(), st, []Spec{DefaultSpecFor(KindContext, "")})

		want := len("ctx ") + len(" 34%")
		if cells > 0 {
			want += cells + 1
		}
		if got := len([]rune(segs[0].Plain)); got != want {
			t.Errorf("%d cells: plain is %d columns (%q), want %d", cells, got, segs[0].Plain, want)
		}
	}
}

// The layout is designed to read without colour, because bar length already
// encodes the value redundantly (§13.2). That has to hold for every style, not
// just the default — a style whose fill and track differ only by colour reads
// as full at every value once colour is off.
func TestEveryMeterStyleReadsWithoutColour(t *testing.T) {
	for _, style := range AllMeterStyles() {
		if style == MeterNone {
			continue // `none` drops the bar deliberately; the reading is the digits.
		}
		st := plainStyle() // painter disabled
		st.Meter.Style = style

		quarter := st.meter(25, BarContext)
		threeQuarters := st.meter(75, BarContext)
		if quarter == threeQuarters {
			t.Errorf("style %s draws 25%% and 75%% identically without colour: %q", style, quarter)
		}
		if !strings.Contains(quarter, " ") && strings.Count(quarter, string([]rune(quarter)[0])) == BarContext {
			t.Errorf("style %s drew a uniform bar at 25%%: %q", style, quarter)
		}
	}
}
