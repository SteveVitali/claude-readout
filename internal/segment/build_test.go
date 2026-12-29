package segment

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/schema"
	"github.com/SteveVitali/claude-readout/internal/theme"
)

func f(v float64) *float64 { return &v }

// richSources exercises every segment the builder can produce at once.
func richSources() Sources {
	renewal := 15
	var p schema.Payload
	p.Model.ID = "claude-opus-5[1m]"
	p.Workspace.CurrentDir = "/home/user/demo-project"
	p.Effort.Level = "high"
	p.FastMode = true
	p.Cost = schema.Cost{TotalCostUSD: 1.2437, TotalLinesAdded: 156, TotalLinesRemoved: 23}
	p.ContextWindow = schema.ContextWindow{
		TotalInputTokens: 341200, ContextWindowSize: 1_000_000, UsedPercentage: f(34.1)}
	p.RateLimits.FiveHour = schema.Window{UsedPercentage: f(23.5), ResetsAt: f(1787208040)}
	p.RateLimits.SevenDay = schema.Window{UsedPercentage: f(41.2), ResetsAt: f(1787480000)}
	p.PR = schema.PullRequest{Number: "1234", ReviewState: "approved"}
	return Sources{
		Payload: p,
		Git: git.State{Repo: "demo-project", Branch: "main", Staged: 2, Unstaged: 5,
			Untracked: 1, Conflict: 1, Ahead: 2, Behind: 3},
		Renewal: &renewal,
		Now:     1787200000,
		Home:    "/home/user",
	}
}

// plainStyle paints nothing, so a test reads the plain text directly. It
// carries the [meter] and [layout] defaults, which are the reference
// implementation's behaviour.
func plainStyle() Style {
	return DefaultStyle(caps.Default(), theme.Dark, paint.Painter{})
}

func plainSegments(s Sources) []Seg {
	return Build(s, plainStyle(), DefaultSpecs())
}

// Every dependency must name a segment that exists. A typo here would silently
// disable a cascade, and the fitter would leave an orphaned countdown on the
// line — exactly the ambiguity §13 rule 8 exists to prevent.
func TestBuildDependenciesResolve(t *testing.T) {
	segs := plainSegments(richSources())
	keys := map[string]bool{}
	for _, s := range segs {
		keys[s.Key] = true
	}
	for _, s := range segs {
		if s.Dep != "" && !keys[s.Dep] {
			t.Errorf("segment %q depends on %q, which is not built", s.Key, s.Dep)
		}
		if s.Dep == s.Key {
			t.Errorf("segment %q depends on itself", s.Key)
		}
	}
}

// Keys are the fitter's identity for a segment: a duplicate would make the
// refill pass reorder the wrong one.
func TestBuildKeysAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range plainSegments(richSources()) {
		if seen[s.Key] {
			t.Errorf("duplicate segment key %q", s.Key)
		}
		seen[s.Key] = true
	}
}

// A dependant must never be priced before the segment it depends on, or the
// drop cascade has nothing to cascade from yet.
func TestBuildOrdersDependenciesFirst(t *testing.T) {
	segs := plainSegments(richSources())
	position := map[string]int{}
	for i, s := range segs {
		position[s.Key] = i
	}
	for i, s := range segs {
		if s.Dep != "" && position[s.Dep] > i {
			t.Errorf("segment %q is priced before its dependency %q", s.Key, s.Dep)
		}
	}
}

// Only the two reset countdowns share a rank; every other pair must be
// distinct, or the drop order depends on build order by accident rather than
// by design.
func TestBuildRanks(t *testing.T) {
	byRank := map[int][]string{}
	for _, s := range plainSegments(richSources()) {
		byRank[s.Rank] = append(byRank[s.Rank], s.Key)
	}
	expectedTies := map[int]int{
		0:          3, // the model, its effort and the context meter are load-bearing
		rankResets: 2, // the two reset countdowns
	}
	for rank, keys := range byRank {
		if len(keys) > 1 && expectedTies[rank] != len(keys) {
			t.Errorf("rank %d is shared by %v", rank, keys)
		}
	}
}

// Every segment must carry a kind, so the config layer has something to bind
// each one to.
func TestBuildAssignsKinds(t *testing.T) {
	for _, s := range plainSegments(richSources()) {
		if s.Kind == "" {
			t.Errorf("segment %q has no kind", s.Key)
		}
	}
}

func TestBuildFullLine(t *testing.T) {
	segs := plainSegments(richSources())
	var got []string
	for _, s := range segs {
		got = append(got, s.Key+"="+s.Plain)
	}
	want := []string{
		"model=◆ Opus 5 1M",
		"badges=high · fast",
		"path=~/demo-project",
		"branch=main",
		"counts=+2 ~5 ?1 !1",
		"drift=›2 ‹3",
		"pr=#1234",
		"ctx=ctx                 34%",
		"tokens=341k",
		"cost=$1.24",
		"lines=+156 −23",
		"five_hour=5h           24%",
		"five_hour-r=→2h",
		"seven_day=7d           41%",
		"seven_day-r=→3d",
		"renew=renew 15d",
	}
	if len(got) != len(want) {
		t.Fatalf("built %d segments, want %d:\n%q", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("segment %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// The minimum line: an empty payload still identifies the model and the
// context, and nothing else is invented.
func TestBuildEmptyPayload(t *testing.T) {
	segs := plainSegments(Sources{})
	if len(segs) != 3 {
		t.Fatalf("built %d segments from an empty payload, want model, ctx and cost", len(segs))
	}
	if segs[0].Plain != "◆ Claude" {
		t.Errorf("model = %q", segs[0].Plain)
	}
	if segs[1].Key != "ctx" || segs[2].Plain != "$0.00" {
		t.Errorf("unexpected segments: %q, %q", segs[1].Plain, segs[2].Plain)
	}
}

// A rate-limit window that reports nothing draws no meter — as distinct from a
// window that reports zero, which draws an empty one.
func TestBuildRateLimitPresence(t *testing.T) {
	s := Sources{}
	s.Payload.RateLimits.FiveHour = schema.Window{UsedPercentage: f(0)}
	segs := plainSegments(s)
	var found bool
	for _, seg := range segs {
		if seg.Key == "five_hour" {
			found = true
		}
		if seg.Key == "seven_day" {
			t.Error("an unreported window must not draw a meter")
		}
	}
	if !found {
		t.Error("a window reporting zero must still draw a meter")
	}
}

// Saturated colour means a meter reading, and nothing else (§13 rule 1). The
// branch does not go green when it is clean: that vocabulary belongs to the
// meters, so that anything coloured is a number you may need to act on.
func TestBranchIsNotHeatColoured(t *testing.T) {
	s := Sources{Git: git.State{Branch: "main"}}
	st := DefaultStyle(caps.Default(), theme.Dark, paint.Painter{Mode: paint.TrueColor})

	var branch string
	for _, seg := range Build(s, st, DefaultSpecs()) {
		if seg.Key == "branch" {
			branch = seg.Text
		}
	}
	if branch == "" {
		t.Fatal("no branch segment")
	}
	for _, forbidden := range []paint.RGB{
		st.Palette.Good.Fill, st.Palette.Good.Text,
		st.Palette.Warn.Fill, st.Palette.Warn.Text,
		st.Palette.Danger.Fill, st.Palette.Danger.Text,
	} {
		if strings.Contains(branch, sgrFor(forbidden)) {
			t.Errorf("a clean branch carries a heat colour: %q", branch)
		}
	}
	if !strings.Contains(branch, sgrFor(st.Palette.Location)) {
		t.Errorf("the branch should be painted as a location: %q", branch)
	}
}

func sgrFor(c paint.RGB) string {
	return fmt.Sprintf("38;2;%d;%d;%d", c.R, c.G, c.B)
}
