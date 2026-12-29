package render_test

import (
	"os"
	"strconv"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/corpus"
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/render"
	"github.com/SteveVitali/claude-readout/internal/schema"
)

// The corpus was captured on the author's machine, and two of its inputs are
// facts about that machine rather than about the payload. Both are pinned here
// so the corpus reproduces anywhere.
//
//   - corpusHome is the home directory the prototype contracted to "~".
//   - The prototype shells out to git and reads ~/.claude.json. Neither is
//     reproducible, so the corpus records what those readers returned and the
//     harness replays it. Payloads carry no git state of their own.
const corpusHome = "/home/user"

// corpusRenewal is what the synthetic ~/.claude.json yielded when the corpus
// was captured. 32 of the 112 cases render "renew 15d"; missing this stub
// fails all of them.
const corpusRenewal = 15

// gitFixtures are the git states the corpus implies, by name. Only one
// directory in the corpus is a repository.
var gitFixtures = map[string]git.State{
	"none":         {},
	"demo-project": {Repo: "demo-project", Branch: "main"},
}

// gitFixtureFor names the fixture for a working directory. The corpus's demo-project
// checkout is clean; every other path — the home directory, an unrelated
// project, an absent cwd — is not a repository at all.
func gitFixtureFor(cwd string) string {
	if cwd == corpusHome+"/demo-project" {
		return "demo-project"
	}
	return "none"
}

// inputFor rebuilds a render.Input from a corpus case: the payload, the pinned
// environment, and the replayed external readers.
func inputFor(t *testing.T, c corpus.Case) render.Input {
	t.Helper()

	payload, ok := schema.Decode(c.Stdin)
	if !ok {
		t.Fatalf("%s: corpus payload is not valid JSON", c.ID)
	}

	cw := caps.Default()
	if a, ok := caps.ParseAppearance(c.Env["CC_STATUSLINE_THEME"]); ok {
		cw.Appearance = a
	}
	if w, err := strconv.Atoi(c.Env["CC_STATUSLINE_WIDTH"]); err == nil {
		cw.Width = w
	}
	// NO_COLOR is absolute: any value, including the empty string.
	if _, ok := c.Env["NO_COLOR"]; ok {
		cw.Depth = caps.NoColor
	}

	now, err := strconv.ParseFloat(c.Env["CC_STATUSLINE_NOW"], 64)
	if err != nil {
		t.Fatalf("%s: corpus pins no clock: %v", c.ID, err)
	}

	cwd := payload.Workspace.CurrentDir
	if cwd == "" {
		cwd = payload.Cwd
	}
	renewal := corpusRenewal

	return render.Input{
		Payload: payload,
		Git:     gitFixtures[gitFixtureFor(cwd)],
		Renewal: &renewal,
		Now:     now,
		Home:    corpusHome,
		Caps:    cw,
		Config:  corpusConfig(t),
	}
}

// corpusConfig is the config the corpus renders under: the real precedence
// chain, walked with one thing set. The corpus was captured from a fitter that
// could only drop whole segments, and `preset = "classic"` is what asks for
// that fitter. It is loaded rather than constructed so that the corpus proves
// the promise a user can act on — that one line of config gets them the
// reference line — instead of proving only that a hand-built value does.
func corpusConfig(t *testing.T) config.Resolved {
	t.Helper()
	return loadedConfig(t, config.PresetClassic)
}

// loadedConfig is what a user with no config file and this preset gets. The
// empty preset is what a user who set nothing at all gets.
func loadedConfig(t *testing.T, preset string) config.Resolved {
	t.Helper()
	r, rep := config.Load(config.Options{
		Env: func(key string) (string, bool) {
			return preset, key == config.EnvPreset && preset != ""
		},
		Home: t.TempDir(),
	})
	if len(rep.Problems) != 0 {
		t.Fatalf("preset %q produced config problems: %v", preset, rep.Problems)
	}
	return r
}

// bothFitters is every state-independent claim's second axis: the default
// line, and the one the corpus holds still.
func bothFitters(t *testing.T) map[string]config.Resolved {
	t.Helper()
	return map[string]config.Resolved{
		"default": loadedConfig(t, ""),
		"classic": loadedConfig(t, config.PresetClassic),
	}
}

// budgetOf is the budget render.Line fits this input to.
func budgetOf(in render.Input) int {
	cfg := in.Config
	if cfg.Preset == "" {
		cfg = config.Default()
	}
	return layout.Budget(in.Caps.Width, in.Padding, cfg.LayoutOptions(in.Caps))
}

func loadCorpus(t *testing.T) *corpus.Corpus {
	t.Helper()
	c, err := corpus.Load()
	if err != nil {
		t.Fatalf("load corpus: %v", err)
	}
	if len(c.Cases) == 0 {
		t.Fatal("corpus is empty")
	}
	return c
}

// corpusForBench builds inputs outside a *testing.T, for benchmarks. It uses
// the default config rather than the corpus's own: the budget is a promise
// about the line people run, and the default fitter is the one with more to do.
func corpusForBench() (map[string]render.Input, error) {
	c, err := corpus.Load()
	if err != nil {
		return nil, err
	}
	cfg, _ := config.Load(config.Options{
		Env:  func(string) (string, bool) { return "", false },
		Home: os.TempDir(),
	})
	out := make(map[string]render.Input, len(c.Cases))
	for _, tc := range c.Cases {
		payload, _ := schema.Decode(tc.Stdin)
		cw := caps.Default()
		if a, ok := caps.ParseAppearance(tc.Env["CC_STATUSLINE_THEME"]); ok {
			cw.Appearance = a
		}
		if w, err := strconv.Atoi(tc.Env["CC_STATUSLINE_WIDTH"]); err == nil {
			cw.Width = w
		}
		if _, ok := tc.Env["NO_COLOR"]; ok {
			cw.Depth = caps.NoColor
		}
		now, _ := strconv.ParseFloat(tc.Env["CC_STATUSLINE_NOW"], 64)
		cwd := payload.Workspace.CurrentDir
		if cwd == "" {
			cwd = payload.Cwd
		}
		renewal := corpusRenewal
		out[tc.ID] = render.Input{
			Payload: payload, Git: gitFixtures[gitFixtureFor(cwd)],
			Renewal: &renewal, Now: now, Home: corpusHome, Caps: cw, Config: cfg,
		}
	}
	return out, nil
}
