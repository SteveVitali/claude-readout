package config_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// env builds an environment reader over a map. Every test uses one: nothing
// here may read the developer's real environment, because a developer who has
// CLAUDE_READOUT_WIDTH set would otherwise see a different suite than CI.
func env(kv map[string]string) caps.Env {
	return func(k string) (string, bool) {
		v, ok := kv[k]
		return v, ok
	}
}

// fixture is a temporary HOME with an optional user config and an optional
// project directory, wired into config.Options. Nothing it creates is outside
// t.TempDir().
type fixture struct {
	t          *testing.T
	home       string
	projectDir string
	kv         map[string]string
	flagPath   string
	noColor    bool
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	return &fixture{t: t, home: t.TempDir(), kv: map[string]string{}}
}

// user writes the user config, at the XDG path under the fixture's HOME.
func (f *fixture) user(body string) *fixture {
	f.t.Helper()
	dir := filepath.Join(f.home, ".config", "claude-readout")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	write(f.t, filepath.Join(dir, "config.toml"), body)
	return f
}

// project writes a .claude-readout.toml in a fresh project directory.
func (f *fixture) project(body string) *fixture {
	f.t.Helper()
	f.projectDir = filepath.Join(f.t.TempDir(), "repo", "pkg")
	if err := os.MkdirAll(f.projectDir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	write(f.t, filepath.Join(f.projectDir, "..", "..", config.ProjectFile), body)
	return f
}

func (f *fixture) setenv(k, v string) *fixture { f.kv[k] = v; return f }

func (f *fixture) load() (config.Resolved, config.Report) {
	f.t.Helper()
	return config.Load(config.Options{
		Env:        env(f.kv),
		Home:       f.home,
		Path:       f.flagPath,
		ProjectDir: f.projectDir,
		NoColor:    f.noColor,
	})
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// An absent config file must resolve to exactly the built-in defaults. This is
// the invariant the 112-case corpus depends on: a user with no config gets the
// reference line.
func TestEmptyEnvironmentResolvesToDefaults(t *testing.T) {
	got, rep := newFixture(t).load()
	if len(rep.Problems) != 0 {
		t.Errorf("problems from an empty environment: %v", rep.Problems)
	}
	if rep.UserExists {
		t.Error("reported a user config that does not exist")
	}
	if !reflect.DeepEqual(got, config.Default()) {
		t.Errorf("resolved config differs from the built-in default\n got: %+v\nwant: %+v",
			got, config.Default())
	}
}

// The precedence table (§8), asserted at every layer: each layer must beat the
// one below it and lose to the one above.
func TestPrecedenceAtEveryLayer(t *testing.T) {
	// A key from §8's [meter] table, which follows the plain precedence rule.
	const (
		builtin = 14
		preset  = 8 // `compact` sets context_cells = 8
		user    = 20
		project = 30
	)

	t.Run("builtin", func(t *testing.T) {
		r, _ := newFixture(t).load()
		wantCells(t, r, builtin)
	})
	t.Run("preset beats builtin", func(t *testing.T) {
		r, _ := newFixture(t).user(`preset = "compact"`).load()
		wantCells(t, r, preset)
	})
	t.Run("user beats preset", func(t *testing.T) {
		r, _ := newFixture(t).user("preset = \"compact\"\n[meter]\ncontext_cells = 20\n").load()
		wantCells(t, r, user)
	})
	t.Run("project beats user", func(t *testing.T) {
		r, _ := newFixture(t).
			user("[meter]\ncontext_cells = 20\n").
			project("[meter]\ncontext_cells = 30\n").
			load()
		wantCells(t, r, project)
	})
	t.Run("env beats project", func(t *testing.T) {
		r, _ := newFixture(t).
			user("[meter]\nstyle = \"solid\"\n").
			project("[meter]\nstyle = \"rule\"\n").
			setenv(config.EnvMeterStyle, "none").
			load()
		if r.Meter.Style != segment.MeterNone {
			t.Errorf("meter style = %q, want the environment's %q", r.Meter.Style, segment.MeterNone)
		}
	})
	t.Run("flag beats env", func(t *testing.T) {
		f := newFixture(t).setenv(caps.EnvColorDepth, "truecolor")
		f.noColor = true
		r, _ := f.load()
		if r.Theme.ColorDepth != string(caps.NoColor) {
			t.Errorf("color_depth = %q, want the --no-color flag's %q", r.Theme.ColorDepth, caps.NoColor)
		}
	})
}

func wantCells(t *testing.T, r config.Resolved, want int) {
	t.Helper()
	if r.Meter.ContextCells != want {
		t.Errorf("meter.context_cells = %d, want %d", r.Meter.ContextCells, want)
	}
}

// The four capability axes are the documented exception to §8's table: §6
// opens with "every axis can be pinned in config; detection is a default,
// never a cage", and §6.4 makes config.layout.width rung 1 with
// CLAUDE_READOUT_WIDTH below it.
//
// The two halves live in different packages on purpose — internal/caps owns
// each ladder's environment rung, this package owns rung 1 — so the assertion
// is on the composed result, which is what render actually uses.
func TestCapabilityAxesArePinnedByConfig(t *testing.T) {
	for _, tc := range []struct {
		name, body, envKey, envVal string
		got                        func(caps.Detection) string
		wantPinned, wantAuto       string
	}{
		{
			name: "appearance", body: "[theme]\nappearance = \"light\"\n",
			envKey: caps.EnvTheme, envVal: "dark",
			got:        func(d caps.Detection) string { return string(d.Appearance) },
			wantPinned: "light", wantAuto: "dark",
		},
		{
			name: "color_depth", body: "[theme]\ncolor_depth = \"256\"\n",
			envKey: caps.EnvColorDepth, envVal: "16",
			got:        func(d caps.Detection) string { return string(d.Depth) },
			wantPinned: "256", wantAuto: "16",
		},
		{
			name: "glyphs", body: "[theme]\nglyphs = \"ascii\"\n",
			envKey: caps.EnvGlyphs, envVal: "nerdfont",
			got:        func(d caps.Detection) string { return string(d.Tier) },
			wantPinned: "ascii", wantAuto: "nerdfont",
		},
		{
			name: "width", body: "[layout]\nwidth = 120\n",
			envKey: caps.EnvWidth, envVal: "60",
			got:        func(d caps.Detection) string { return strconv.Itoa(d.Width) },
			wantPinned: "120", wantAuto: "60",
		},
	} {
		compose := func(t *testing.T, f *fixture) caps.Detection {
			t.Helper()
			r, _ := f.load()
			return caps.Detect(caps.Options{Env: env(f.kv)}).Apply(r.Override())
		}
		t.Run(tc.name+" pinned in config beats the environment", func(t *testing.T) {
			f := newFixture(t).user(tc.body).setenv(tc.envKey, tc.envVal)
			if got := tc.got(compose(t, f)); got != tc.wantPinned {
				t.Errorf("%s = %q, want the config's %q", tc.name, got, tc.wantPinned)
			}
		})
		t.Run(tc.name+" on auto defers to the environment", func(t *testing.T) {
			f := newFixture(t).setenv(tc.envKey, tc.envVal)
			if got := tc.got(compose(t, f)); got != tc.wantAuto {
				t.Errorf("%s = %q, want the environment's %q", tc.name, got, tc.wantAuto)
			}
		})
	}
}

// NO_COLOR is absolute: any value, and it outranks an explicit colour depth
// (§6.2 rung 1, §13.2). It is handled by capability detection rather than the
// config chain, so the assertion is on the composed result.
func TestNoColorOutranksConfiguredDepth(t *testing.T) {
	for _, value := range []string{"", "0", "false", "1"} {
		r, _ := newFixture(t).user("[theme]\ncolor_depth = \"truecolor\"\n").
			setenv("NO_COLOR", value).load()
		got := caps.Detect(caps.Options{Env: env(map[string]string{"NO_COLOR": value})}).Apply(r.Override())
		if got.Depth != caps.NoColor {
			t.Errorf("NO_COLOR=%q with color_depth=truecolor gave depth %q, want %q",
				value, got.Depth, caps.NoColor)
		}
	}
}

// A declared segment list replaces the list below it rather than merging into
// it, because merging ordered rows by index would make a row's meaning depend
// on how many rows a lower layer happened to have.
func TestSegmentListReplacesRatherThanMerges(t *testing.T) {
	r, rep := newFixture(t).
		user("[[segment]]\nkind = \"model\"\n\n[[segment]]\nkind = \"path\"\n").
		project("[[segment]]\nkind = \"context\"\n").
		load()
	if len(rep.Problems) != 0 {
		t.Fatalf("unexpected problems: %v", rep.Problems)
	}
	if len(r.Segments) != 1 || r.Segments[0].Kind != segment.KindContext {
		t.Errorf("segments = %+v, want only the project's context row", r.Segments)
	}
}

// A `[[segment]]` naming only its kind must resolve to that kind's defaults.
// Falling through to the zero value would make an omitted rank mean 0 — never
// dropped — which is the opposite of harmless.
func TestBareSegmentRowTakesKindDefaults(t *testing.T) {
	r, _ := newFixture(t).user("[[segment]]\nkind = \"path\"\n").load()
	want := segment.DefaultSpecFor(segment.KindPath, "")
	if !reflect.DeepEqual(r.Segments[0], want) {
		t.Errorf("bare path row resolved to %+v, want %+v", r.Segments[0], want)
	}
}

// Two rate_limit rows differ only by window, so the defaults have to be looked
// up per window rather than per kind.
func TestBareRateLimitRowTakesItsWindowsDefaults(t *testing.T) {
	r, _ := newFixture(t).user("[[segment]]\nkind = \"rate_limit\"\nwindow = \"7d\"\n").load()
	if got, want := r.Segments[0].Rank, segment.RankSevenDay; got != want {
		t.Errorf("7d rank = %d, want %d", got, want)
	}
	if !r.Segments[0].ShowReset {
		t.Error("7d row lost its show_reset default")
	}
}

func TestUserPathLadder(t *testing.T) {
	home := t.TempDir()
	xdg := t.TempDir()
	flag := filepath.Join(t.TempDir(), "explicit.toml")
	fromEnv := filepath.Join(t.TempDir(), "from-env.toml")

	full := env(map[string]string{config.EnvConfig: fromEnv, "XDG_CONFIG_HOME": xdg})
	for _, tc := range []struct {
		name string
		env  caps.Env
		flag string
		want string
	}{
		{"--config wins", full, flag, flag},
		{"then CLAUDE_READOUT_CONFIG", full, "", fromEnv},
		{"then XDG_CONFIG_HOME", env(map[string]string{"XDG_CONFIG_HOME": xdg}), "",
			filepath.Join(xdg, "claude-readout", "config.toml")},
		{"then ~/.config", env(nil), "",
			filepath.Join(home, ".config", "claude-readout", "config.toml")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := config.UserPath(tc.env, home, tc.flag); got != tc.want {
				t.Errorf("UserPath = %q, want %q", got, tc.want)
			}
		})
	}
}

// Effort is kept at every width by making the rest of the line shorter. A line
// that cannot get shorter ranks it where v0.1 did, whoever wrote the segment
// list: a preset that only worked with the built-in list would not restore
// anything for the people most likely to want it to.
func TestEffortRankFollowsOverflow(t *testing.T) {
	const ownList = "\n[[segment]]\nkind = \"model\"\n\n[[segment]]\nkind = \"context\"\n"
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"nothing set", "", 0},
		{"own list", ownList, 0},
		{"classic", "preset = \"classic\"\n", 60},
		{"classic, own list", "preset = \"classic\"\n" + ownList, 60},
		{"drop", "[layout]\noverflow = \"drop\"\n", 60},
		{"drop, own list", "[layout]\noverflow = \"drop\"\n" + ownList, 60},
		{"drop, compact", "preset = \"compact\"\n[layout]\noverflow = \"drop\"\n", 60},
		{"drop, minimal", "preset = \"minimal\"\n[layout]\noverflow = \"drop\"\n", 60},
		{"drop, every row rejected", "[layout]\noverflow = \"drop\"\n[[segment]]\nkind = \"weather\"\n", 60},
		{"classic, shrinking after all", "preset = \"classic\"\n[layout]\noverflow = \"shrink\"\n", 0},
		{"drop, set to 0", "[layout]\noverflow = \"drop\"\n[[segment]]\nkind = \"model\"\neffort_rank = 0\n", 0},
		{"shrink, set to 40", "[[segment]]\nkind = \"model\"\neffort_rank = 40\n", 40},
	} {
		r, _ := newFixture(t).user(tc.body).load()
		if r.Segments[0].Kind != segment.KindModel || r.Segments[0].EffortRank != tc.want {
			t.Errorf("%s: first row is %s with effort_rank %d, want model with %d",
				tc.name, r.Segments[0].Kind, r.Segments[0].EffortRank, tc.want)
		}
	}
}

// The project file is found by walking up, so a config at the repository root
// applies to every directory in it.
func TestProjectConfigFoundByWalkingUp(t *testing.T) {
	f := newFixture(t).project("[meter]\nlimit_cells = 3\n")
	r, rep := f.load()
	if rep.ProjectPath == "" {
		t.Fatal("no project config found from a nested directory")
	}
	if r.Meter.LimitCells != 3 {
		t.Errorf("limit_cells = %d, want the project file's 3", r.Meter.LimitCells)
	}
}

func TestPresets(t *testing.T) {
	for _, tc := range []struct {
		preset string
		check  func(*testing.T, config.Resolved)
	}{
		{config.PresetDefault, func(t *testing.T, r config.Resolved) {
			if !reflect.DeepEqual(r.Segments, segment.DefaultSpecs()) {
				t.Error("the default preset changed the segment list")
			}
		}},
		{config.PresetCompact, func(t *testing.T, r config.Resolved) {
			if r.Meter.ContextCells != 8 || r.Meter.LimitCells != 6 {
				t.Errorf("compact meters = %d/%d, want 8/6", r.Meter.ContextCells, r.Meter.LimitCells)
			}
			if len(r.Segments) != len(segment.DefaultSpecs()) {
				t.Error("compact dropped a segment; it is meant to shorten, not remove")
			}
		}},
		{config.PresetMinimal, func(t *testing.T, r config.Resolved) {
			var kinds []segment.Kind
			for _, s := range r.Segments {
				kinds = append(kinds, s.Kind)
			}
			want := []segment.Kind{segment.KindModel, segment.KindPath, segment.KindContext}
			if !reflect.DeepEqual(kinds, want) {
				t.Errorf("minimal segments = %v, want %v", kinds, want)
			}
		}},
		// The one line that gets v0.1 back: its fitter, and its opinion of
		// effort. The corpus holds what it draws; this holds what it sets.
		{config.PresetClassic, func(t *testing.T, r config.Resolved) {
			if r.Layout.Overflow != layout.Drop {
				t.Errorf("classic overflow = %q, want %q", r.Layout.Overflow, layout.Drop)
			}
			want := segment.DefaultSpecs()
			want[0].EffortRank = 60
			if !reflect.DeepEqual(r.Segments, want) {
				t.Errorf("classic segments = %+v, want the default list with effort_rank 60", r.Segments)
			}
		}},
		{config.PresetPowerline, func(t *testing.T, r config.Resolved) {
			if r.Theme.Glyphs != "nerdfont" {
				t.Errorf("powerline glyphs = %q, want nerdfont", r.Theme.Glyphs)
			}
		}},
		{config.PresetASCII, func(t *testing.T, r config.Resolved) {
			if r.Theme.Glyphs != "ascii" {
				t.Errorf("ascii glyphs = %q, want ascii", r.Theme.Glyphs)
			}
		}},
	} {
		t.Run(tc.preset, func(t *testing.T) {
			r, rep := newFixture(t).setenv(config.EnvPreset, tc.preset).load()
			if rep.Preset != tc.preset {
				t.Fatalf("effective preset = %q, want %q", rep.Preset, tc.preset)
			}
			if rep.Problems.HasErrors() {
				t.Fatalf("preset produced errors: %v", rep.Problems)
			}
			tc.check(t, r)
		})
	}
}

// A preset changes what you did not say, never what you did — so it sits below
// the file that names it.
func TestPresetLosesToTheFileThatNamedIt(t *testing.T) {
	r, _ := newFixture(t).user("preset = \"compact\"\n[meter]\nlimit_cells = 12\n").load()
	if r.Meter.LimitCells != 12 {
		t.Errorf("limit_cells = %d, want the file's 12 over the preset's 6", r.Meter.LimitCells)
	}
	if r.Meter.ContextCells != 8 {
		t.Errorf("context_cells = %d, want the preset's 8 for the key the file did not set",
			r.Meter.ContextCells)
	}
}
