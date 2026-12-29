package segment

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
	"github.com/SteveVitali/claude-readout/internal/theme"
)

var sgrSequence = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// longSources is richSources with every name long enough to have to give.
func longSources() Sources {
	s := richSources()
	s.Payload.Workspace.CurrentDir = "/home/user/src/github.com/a-fairly-long-project-name"
	s.Git.Branch = "feature/a-really-quite-descriptive-branch-name"
	return s
}

func find(t *testing.T, segs []Seg, key string) Seg {
	t.Helper()
	for _, s := range segs {
		if s.Key == key {
			return s
		}
	}
	t.Fatalf("no %q segment", key)
	return Seg{}
}

// What the fitter assumes of every tighter form, at every tier, in and out of
// colour: it is strictly narrower than the one before it, its plain text is
// exactly as wide as what it prints, and it comes no later in the sacrifice
// order than the forms before it — and never after the segment itself has gone.
func TestEveryAlternativeIsNarrowerAndPricedHonestly(t *testing.T) {
	wide := longSources()
	wide.Payload.Workspace.CurrentDir = "/home/user/src/日本語のとても長いプロジェクト名前"
	wide.Git.Branch = "機能/とても長いブランチ名🚀のテスト"
	wide.Payload.Model.ID, wide.Payload.Model.DisplayName = "", "模型の名前がとても長い場合"

	for _, src := range []Sources{richSources(), longSources(), wide} {
		for _, tier := range caps.Tiers() {
			for _, mode := range []paint.Mode{0, paint.TrueColor} {
				c := caps.Default()
				c.Tier = tier
				st := DefaultStyle(c, theme.Dark, paint.Painter{Mode: mode})
				for _, rank := range []int{0, 30, 80, 120} {
					specs := DefaultSpecs()
					for i := range specs {
						specs[i].Rank = rank
					}
					for _, s := range Build(src, st, specs) {
						last, lastRank := s.Cost(), 1<<30
						for i, a := range s.Alts {
							if a.Cost() >= last {
								t.Fatalf("%s %s: alternative %d %q is %d columns, no narrower than %d",
									tier, s.Key, i, a.Plain, a.Cost(), last)
							}
							if w := textwidth.Of(sgrSequence.ReplaceAllString(a.Text, "")); w != a.Cost() {
								t.Fatalf("%s %s: alternative %d prints %d columns and is priced at %d",
									tier, s.Key, i, w, a.Cost())
							}
							if a.Rank > lastRank || a.Rank < s.Rank {
								t.Fatalf("%s %s at rank %d: alternative %d has rank %d, after one of %d",
									tier, s.Key, s.Rank, i, a.Rank, lastRank)
							}
							last, lastRank = a.Cost(), a.Rank
						}
					}
				}
			}
		}
	}
}

// The default ladder, written out: what a line loses, in order, as its window
// narrows. This is the table in docs/ARCHITECTURE.md §13.1.
func TestTheDefaultLadder(t *testing.T) {
	type rung struct {
		rank int
		what string
	}
	seen := map[rung]bool{}
	for _, s := range Build(longSources(), plainStyle(), DefaultSpecs()) {
		if s.Rank > 0 {
			seen[rung{s.Rank, "drop " + s.Key}] = true
		}
		for i, a := range s.Alts {
			what := "shorten " + s.Key
			if (s.Key == "ctx" || s.Kind == KindRateLimit) && i == len(s.Alts)-1 {
				what = "no bar " + s.Key
			}
			seen[rung{a.Rank, what}] = true
		}
	}
	var got []string
	for r := range seen {
		got = append(got, fmt.Sprintf("%03d %s", r.rank, r.what))
	}
	slices.Sort(got)
	slices.Reverse(got)

	want := []string{
		"100 shorten seven_day", "100 shorten five_hour", "100 shorten ctx",
		"098 shorten branch",
		"090 drop renew", "085 drop lines", "075 drop tokens", "070 drop drift",
		"065 shorten path", "065 shorten branch",
		"060 shorten badges",
		"055 drop pr",
		"050 drop seven_day-r", "050 drop five_hour-r",
		"048 no bar seven_day", "048 no bar five_hour",
		"045 drop seven_day", "035 drop five_hour", "030 drop cost",
		"028 no bar ctx", "028 drop counts",
		"027 shorten path", "027 shorten branch",
		"025 drop branch", "020 drop path",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the ladder is\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// Effort carries its own rank, and the model's bounds it: a detail is never
// more important than the segment it hangs off.
func TestEffortRank(t *testing.T) {
	for _, tc := range []struct {
		name               string
		modelRank, effort  int
		level              string
		fast               bool
		wantRank, wantAlts int
	}{
		{"never hidden by default", 0, 0, "high", false, 0, 0},
		{"gives up fast, not itself", 0, 0, "high", true, 0, 1},
		{"a rank of its own", 0, 40, "high", false, 40, 0},
		{"no more important than the model", 30, 0, "high", false, 30, 0},
		{"fast alone is a detail", 0, 0, "", true, rankBadges, 0},
	} {
		src := richSources()
		src.Payload.Effort.Level, src.Payload.FastMode = tc.level, tc.fast
		spec := DefaultSpecFor(KindModel, "")
		spec.Rank, spec.EffortRank = tc.modelRank, tc.effort
		got := find(t, Build(src, plainStyle(), []Spec{spec}), "badges")
		if got.Rank != tc.wantRank || len(got.Alts) != tc.wantAlts {
			t.Errorf("%s: rank %d with %d alternatives, want %d with %d",
				tc.name, got.Rank, len(got.Alts), tc.wantRank, tc.wantAlts)
		}
		for _, a := range got.Alts {
			if a.Plain != tc.level || !a.Sticky {
				t.Errorf("%s: alternative %+v, want the bare level and sticky", tc.name, a)
			}
		}
	}
}

// A path gives up what led to the folder before it touches the folder's name.
func TestPathShortensTowardsItsLeaf(t *testing.T) {
	src := richSources()
	src.Payload.Workspace.CurrentDir = "/home/user/src/claude-readout"
	var got []string
	for _, a := range find(t, Build(src, plainStyle(), []Spec{DefaultSpecFor(KindPath, "")}), "path").Alts {
		got = append(got, a.Plain)
	}
	want := []string{"~/…/claude-readout", "claude-readout", "claude…eadout", "claude…adout"}
	if !slices.Equal(got, want) {
		t.Errorf("path alternatives = %q, want %q", got, want)
	}
}

func TestFloorsAreRespected(t *testing.T) {
	st := plainStyle()
	st.Meter.ContextMinCells, st.Meter.LimitMinCells = 9, 64
	specs := DefaultSpecs()
	for i := range specs {
		switch specs[i].Kind {
		case KindGit:
			specs[i].MinWidth = 20
		case KindPath:
			specs[i].MinWidth = 200
		}
	}
	segs := Build(longSources(), st, specs)

	branch := find(t, segs, "branch")
	if n := branch.Alts[len(branch.Alts)-1].Cost(); n != 20 {
		t.Errorf("the branch shortens to %d columns, want its min_width of 20", n)
	}
	if path := find(t, segs, "path"); len(path.Alts) != 0 {
		t.Errorf("a min_width longer than the path still shortened it to %q", path.Alts[0].Plain)
	}
	// Five steps from 14 cells to 9, then the bare number.
	if ctx := find(t, segs, "ctx"); len(ctx.Alts) != 6 || ctx.Alts[5].Plain != "ctx  34%" {
		t.Errorf("ctx has %d alternatives ending %q", len(ctx.Alts), ctx.Alts[len(ctx.Alts)-1].Plain)
	}
	// A floor above the length: no shorter bar, but the number still beats
	// hiding the limit.
	if five := find(t, segs, "five_hour"); len(five.Alts) != 1 || five.Alts[0].Plain != "5h  24%" {
		t.Errorf("five_hour alternatives = %+v, want only the bare number", five.Alts)
	}
}

// A floor longer than nameMax is still a floor, not a refusal to cut: the name
// goes straight to it. And throwing away the middle of a huge name first does
// not change what any cut of it looks like.
func TestCutsOfAVeryLongName(t *testing.T) {
	st := plainStyle()
	name := strings.Repeat("ab", 20) + strings.Repeat("日本語", 200) + strings.Repeat("yz", 20)
	form := func(s string) (text, plain string) { return s, s }
	rank := func(int) int { return 0 }

	alts := st.cuts(name, 12, form, rank)
	if len(alts) != nameMax-12+1 {
		t.Fatalf("%d cuts, want one per column from %d to 12", len(alts), nameMax)
	}
	for i, a := range alts {
		if want := textwidth.Middle(name, nameMax-i, Ellipsis); a.Plain != want {
			t.Errorf("cut to %d = %q, want %q", nameMax-i, a.Plain, want)
		}
	}
	if alts := st.cuts(name, 70, form, rank); len(alts) != 1 || alts[0].Cost() != 70 {
		t.Errorf("a floor of 70 gave %+v, want one cut to 70 columns", alts)
	}
}

// Nothing in this program shortens one of Claude's own model names. A gateway's
// can be any length, and must not push effort off the line.
func TestOnlyALongModelNameShortens(t *testing.T) {
	src := richSources()
	if m := find(t, plainSegments(src), "model"); len(m.Alts) != 0 {
		t.Errorf("%q has alternatives: %+v", m.Plain, m.Alts)
	}
	src.Payload.Model.ID, src.Payload.Model.DisplayName = "x", "Opus via the internal gateway"
	m := find(t, plainSegments(src), "model")
	if len(m.Alts) == 0 {
		t.Fatalf("%q does not shorten", m.Plain)
	}
	tightest := m.Alts[len(m.Alts)-1]
	if tightest.Plain != "◆ Opus…way 1M" || tightest.Rank != 0 {
		t.Errorf("shortest model = %q at rank %d", tightest.Plain, tightest.Rank)
	}
}

// With shrinking off every segment has one form, and the counts are part of the
// branch again. Printed at full width the two are the same bytes.
func TestWithoutShrinkEverySegmentHasOneForm(t *testing.T) {
	st := DefaultStyle(caps.Default(), theme.Dark, paint.Painter{Mode: paint.TrueColor})
	split := Build(longSources(), st, DefaultSpecs())
	st.Shrink = false
	whole := Build(longSources(), st, DefaultSpecs())

	for _, s := range whole {
		if len(s.Alts) != 0 {
			t.Errorf("%q has %d alternatives with shrinking off", s.Key, len(s.Alts))
		}
	}
	joined := find(t, split, "branch").Text + " " + find(t, split, "counts").Text
	if got := find(t, whole, "branch").Text; got != joined {
		t.Errorf("one piece prints %q, two print %q", got, joined)
	}
}
