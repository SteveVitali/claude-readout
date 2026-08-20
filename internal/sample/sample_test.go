package sample_test

import (
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/render"
	"github.com/SteveVitali/claude-readout/internal/sample"
)

// The states are a user-facing list: `--state` takes one of these names and
// the help text prints them, so they have to be distinct, named and described.
func TestSessionsAreDistinctAndDescribed(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range sample.Sessions() {
		switch {
		case s.Name == "":
			t.Error("a session with no name")
		case seen[s.Name]:
			t.Errorf("two sessions named %q", s.Name)
		case s.Description == "":
			t.Errorf("%s has no description", s.Name)
		}
		seen[s.Name] = true

		if found, ok := sample.Find(s.Name); !ok || found.Name != s.Name {
			t.Errorf("Find(%q) did not find it", s.Name)
		}
	}
	if _, ok := sample.Find("nope"); ok {
		t.Error("Find returned a session that does not exist")
	}
	if got := sample.Names(); len(got) != len(sample.Sessions()) {
		t.Errorf("Names() = %v", got)
	}
}

// `pressure` is the one `doctor` measures against, and the reason it is worth
// measuring is that everything is populated at once: a line that fits when the
// session is idle and wraps when it is busy fails exactly when someone is
// looking at it.
func TestPressureHasEverythingAtOnce(t *testing.T) {
	p := sample.Pressure()
	if p.Name != "pressure" {
		t.Fatalf("name = %q", p.Name)
	}
	if p.Payload.ContextWindow.UsedPercentage == nil ||
		p.Payload.RateLimits.FiveHour.UsedPercentage == nil ||
		p.Payload.RateLimits.SevenDay.UsedPercentage == nil {
		t.Error("a meter has no value")
	}
	if p.Payload.PR.Number == "" || p.Renewal == nil {
		t.Error("the pull request or the renewal countdown is missing")
	}
	g := p.Git
	if g.Staged == 0 || g.Unstaged == 0 || g.Untracked == 0 || g.Conflict == 0 ||
		g.Ahead == 0 || g.Behind == 0 {
		t.Errorf("a git count is zero: %+v", g)
	}
	// It is also the widest, which is what makes it the right thing to
	// measure the fitter against.
	widest, name := 0, ""
	for _, s := range sample.Sessions() {
		if n := len(render.Line(render.Input{
			Payload: s.Payload, Git: s.Git, Renewal: s.Renewal,
			Now: sample.Now, Home: sample.Home, Config: config.Default(),
			Caps: caps.Caps{Appearance: caps.Dark, Depth: caps.NoColor, Tier: caps.Unicode, Width: 250},
		})); n > widest {
			widest, name = n, s.Name
		}
	}
	if name != "pressure" {
		t.Errorf("the widest session is %q, not pressure", name)
	}
}

// Every session renders, at the narrowest width the ladder can produce, in
// every tier. A fixture that panicked would take `doctor` and `preview` down
// together.
func TestEverySessionRenders(t *testing.T) {
	for _, s := range sample.Sessions() {
		for _, tier := range caps.Tiers() {
			line := render.Line(render.Input{
				Payload: s.Payload, Git: s.Git, Renewal: s.Renewal,
				Now: sample.Now, Home: sample.Home, Config: config.Default(),
				Caps: caps.Caps{Appearance: caps.Dark, Depth: caps.TrueColor, Tier: tier, Width: config.MinWidth},
			})
			if line == "" {
				t.Errorf("%s/%s rendered nothing", s.Name, tier)
			}
		}
	}
}

// The fixtures are frozen: nothing here reads the machine it runs on, which is
// what lets a doctor report be a golden and a preview be reproducible.
func TestSessionsCarryTheFrozenClockAndHome(t *testing.T) {
	for _, s := range sample.Sessions() {
		src := s.Sources()
		if src.Now != sample.Now || src.Home != sample.Home {
			t.Errorf("%s: now=%v home=%q", s.Name, src.Now, src.Home)
		}
		if dir := s.Payload.Workspace.CurrentDir; dir != "" && !strings.HasPrefix(dir, sample.Home) {
			t.Errorf("%s: cwd %q is outside the sample home", s.Name, dir)
		}
	}
}
