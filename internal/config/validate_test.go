package config_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// Every value this build cannot honour must be reported against the key that
// carries it, and must leave the default in place — a status line that renders
// wrongly is worse than one that renders the reference and complains.
func TestValidationErrors(t *testing.T) {
	for _, tc := range []struct {
		name, body, wantKey string
	}{
		{"unknown preset", `preset = "fancy"`, "preset"},
		{"unknown appearance", "[theme]\nappearance = \"sepia\"\n", "theme.appearance"},
		{"unavailable palette", "[theme]\npalette = \"nord\"\n", "theme.palette"},
		{"unknown depth", "[theme]\ncolor_depth = \"32bit\"\n", "theme.color_depth"},
		{"unknown glyph tier", "[theme]\nglyphs = \"emoji\"\n", "theme.glyphs"},
		{"width below the floor", "[layout]\nwidth = 12\n", "layout.width"},
		{"width above the ceiling", "[layout]\nwidth = 5000\n", "layout.width"},
		{"width of the wrong type", "[layout]\nwidth = true\n", "layout.width"},
		{"nonsense width string", "[layout]\nwidth = \"wide\"\n", "layout.width"},
		{"too many cells", "[meter]\ncontext_cells = 500\n", "meter.context_cells"},
		{"negative cells", "[meter]\nlimit_cells = -1\n", "meter.limit_cells"},
		{"warn above 100", "[meter]\nwarn_at = 120\n", "meter.warn_at"},
		{"warn above danger", "[meter]\nwarn_at = 90\ndanger_at = 50\n", "meter.warn_at"},
		{"unknown overflow", "[layout]\noverflow = \"wrap\"\n", "layout.overflow"},
		{"negative shrink rank", "[layout]\nshrink_rank = -1\n", "layout.shrink_rank"},
		{"too many floor cells", "[meter]\ncontext_min_cells = 65\n", "meter.context_min_cells"},
		{"negative floor cells", "[meter]\nlimit_min_cells = -1\n", "meter.limit_min_cells"},
		{"negative effort rank", "[[segment]]\nkind = \"model\"\neffort_rank = -1\n", "segment[0].effort_rank"},
		{"min_width of zero", "[[segment]]\nkind = \"git\"\nmin_width = 0\n", "segment[0].min_width"},
		{"unknown meter style", "[meter]\nstyle = \"gradient\"\n", "meter.style"},
		{"unknown segment kind", "[[segment]]\nkind = \"weather\"\n", "segment[0].kind"},
		{"unknown zone", "[[segment]]\nkind = \"path\"\nzone = \"middle\"\n", "segment[0].zone"},
		{"negative rank", "[[segment]]\nkind = \"path\"\nrank = -3\n", "segment[0].rank"},
		{"unknown path style", "[[segment]]\nkind = \"path\"\nstyle = \"bold\"\n", "segment[0].style"},
		{"max_width of zero", "[[segment]]\nkind = \"path\"\nmax_width = 0\n", "segment[0].max_width"},
		{"unknown git count", "[[segment]]\nkind = \"git\"\nshow = [\"stashed\"]\n", "segment[0].show"},
		{"unknown window", "[[segment]]\nkind = \"rate_limit\"\nwindow = \"1h\"\n", "segment[0].window"},
		{"custom without a command", "[[segment]]\nkind = \"custom\"\n", "segment[0].command"},
		{"timeout beyond the budget",
			"[[segment]]\nkind = \"custom\"\ncommand = \"true\"\ntimeout_ms = 5000\n",
			"segment[0].timeout_ms"},
		{"negative cache ttl",
			"[[segment]]\nkind = \"custom\"\ncommand = \"true\"\ncache_ttl_s = -1\n",
			"segment[0].cache_ttl_s"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ps := config.Parse("test.toml", []byte(tc.body))
			if !ps.HasErrors() {
				t.Fatalf("no error reported; problems were %v", ps)
			}
			if !mentions(ps, tc.wantKey) {
				t.Errorf("no problem names %q; problems were %v", tc.wantKey, ps)
			}
			assertRenderable(t, got)
		})
	}
}

// A value this build cannot honour falls back to the default for that key, so
// resolve is total: whatever the file said, what comes out can be rendered.
func assertRenderable(t *testing.T, r config.Resolved) {
	t.Helper()
	if r.Preset == "" {
		t.Error("resolved config has no preset, so render would treat it as the zero value")
	}
	if r.Meter.ContextCells < 0 || r.Meter.LimitCells < 0 {
		t.Errorf("resolved meter has negative cells: %+v", r.Meter)
	}
	if r.Meter.WarnAt > r.Meter.DangerAt {
		t.Errorf("resolved thresholds are inverted: %+v", r.Meter)
	}
	for _, s := range r.Segments {
		if !segment.Known(s.Kind) {
			t.Errorf("resolved config kept an unrenderable segment kind %q", s.Kind)
		}
		if s.Zone != segment.ZoneLeft && s.Zone != segment.ZoneRight {
			t.Errorf("segment %q resolved to zone %q", s.Kind, s.Zone)
		}
	}
}

func mentions(ps config.Problems, key string) bool {
	for _, p := range ps {
		if p.Key == key {
			return true
		}
	}
	return false
}

// A config written for a later version names keys this binary has never heard
// of. Refusing to run would make every upgrade a two-step, so unknown keys are
// warnings and the rest of the file still applies (§16, invariant 7).
func TestUnknownKeysAreWarningsNotErrors(t *testing.T) {
	r, ps := config.Parse("test.toml",
		[]byte("[theme]\nappearance = \"light\"\nfuture_key = \"whatever\"\n"))
	if ps.HasErrors() {
		t.Errorf("an unknown key was treated as an error: %v", ps)
	}
	if len(ps) == 0 {
		t.Error("an unknown key was not reported at all")
	}
	if r.Theme.Appearance != "light" {
		t.Errorf("appearance = %q; the rest of the file must still apply", r.Theme.Appearance)
	}
}

// An option that belongs to another kind will not do what it says, so it is
// worth a warning — but it is not worth refusing to render over.
func TestMisplacedSegmentOptionWarns(t *testing.T) {
	for _, tc := range []struct{ kind, option, key string }{
		{"path", `window = "5h"`, "window"},
		{"path", `effort_rank = 3`, "effort_rank"},
		{"cost", `min_width = 9`, "min_width"},
	} {
		_, ps := config.Parse("test.toml",
			[]byte("[[segment]]\nkind = \""+tc.kind+"\"\n"+tc.option+"\n"))
		if ps.HasErrors() {
			t.Errorf("%s on a %s was treated as an error: %v", tc.key, tc.kind, ps)
		}
		if !mentions(ps, "segment[0]."+tc.key) {
			t.Errorf("%s on a %s was not reported; problems were %v", tc.key, tc.kind, ps)
		}
	}
}

// A floor at or above the natural length is how a config says "do not shorten
// this one", so neither it nor a max_width below the default floor — which
// v0.1 accepted, and which must not start complaining on upgrade — is an error.
func TestFloorsAboveTheLengthAreAPreference(t *testing.T) {
	for _, body := range []string{
		"[meter]\ncontext_cells = 5\n",
		"[meter]\ncontext_min_cells = 14\nlimit_min_cells = 64\n",
		"[[segment]]\nkind = \"path\"\nmax_width = 8\n",
		"[[segment]]\nkind = \"git\"\nmin_width = 200\n",
	} {
		if _, ps := config.Parse("test.toml", []byte(body)); len(ps) != 0 {
			t.Errorf("%q was reported as a problem: %v", body, ps)
		}
	}
}

// render has nowhere to show an error, so a file that will not parse costs the
// user that layer and nothing else.
func TestMalformedTOMLDegradesToDefaults(t *testing.T) {
	r, ps := config.Parse("broken.toml", []byte("[theme\nappearance = "))
	if !ps.HasErrors() {
		t.Error("a file that is not TOML was accepted")
	}
	if !reflect.DeepEqual(r, config.Default()) {
		t.Error("a broken file changed the resolved config instead of being dropped")
	}
}

// The same, through the real chain: a broken user file must not stop the
// status line rendering.
func TestBrokenUserFileStillRenders(t *testing.T) {
	r, rep := newFixture(t).user("this is not toml at all {{{").load()
	if !rep.Problems.HasErrors() {
		t.Error("a broken user file produced no problem")
	}
	if !reflect.DeepEqual(r.Segments, segment.DefaultSpecs()) {
		t.Error("a broken user file cost the default segment list")
	}
}

// A problem has to say enough to be fixed: which file, which key, and what the
// accepted values are.
func TestProblemMessagesLocateAndSuggest(t *testing.T) {
	_, ps := config.Parse("/etc/claude-readout.toml", []byte("[theme]\npalette = \"nord\"\n"))
	if len(ps) == 0 {
		t.Fatal("no problem reported")
	}
	s := ps[0].String()
	for _, want := range []string{"/etc/claude-readout.toml", "theme.palette", "nord", "primer"} {
		if !strings.Contains(s, want) {
			t.Errorf("problem %q does not mention %q", s, want)
		}
	}
}

// An environment variable this package owns must be validated like any other
// layer. The four capability axes are not here: internal/caps owns their
// ladders and ignores a value it does not understand, because a terminal that
// exports something odd should still get a status line — doctor is where a
// capability story is explained.
func TestBadEnvironmentValuesAreReported(t *testing.T) {
	for key, val := range map[string]string{
		config.EnvZoneDiv:    "sometimes",
		config.EnvJitter:     "maybe",
		config.EnvPreset:     "fancy",
		config.EnvPalette:    "nord",
		config.EnvMeterStyle: "gradient",
	} {
		_, rep := newFixture(t).setenv(key, val).load()
		if !rep.Problems.HasErrors() {
			t.Errorf("%s=%q produced no error; problems were %v", key, val, rep.Problems)
		}
	}
}

// A problem has to name the file that actually contains it. Validating only
// the merged config would blame the topmost file for a bad key in the one
// underneath it, and sending someone to the wrong file is worse than saying
// nothing.
func TestProblemsNameTheLayerTheyCameFrom(t *testing.T) {
	f := newFixture(t).
		user("[theme]\npalette = \"nord\"\n").
		project("[meter]\nstyle = \"gradient\"\n")
	_, rep := f.load()

	want := map[string]string{
		"theme.palette": rep.UserPath,
		"meter.style":   rep.ProjectPath,
	}
	seen := map[string]bool{}
	for _, p := range rep.Problems {
		if src, ok := want[p.Key]; ok {
			seen[p.Key] = true
			if p.Source != src {
				t.Errorf("%s was blamed on %q, want %q", p.Key, p.Source, src)
			}
		}
	}
	for key := range want {
		if !seen[key] {
			t.Errorf("no problem reported for %s; problems were %v", key, rep.Problems)
		}
	}
}

// A problem is reported once, not once per layer it was re-validated in.
func TestProblemsAreNotDuplicated(t *testing.T) {
	_, rep := newFixture(t).user("[theme]\npalette = \"nord\"\n").load()
	n := 0
	for _, p := range rep.Problems {
		if p.Key == "theme.palette" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("theme.palette reported %d times: %v", n, rep.Problems)
	}
}

// A segment list whose every row is rejected leaves nothing to draw. A blank
// footer with no explanation is the worst possible way to report a typo, so
// the problems say what was wrong and the line stays the default.
func TestAllSegmentRowsRejectedKeepsTheDefaults(t *testing.T) {
	r, ps := config.Parse("test.toml",
		[]byte("[[segment]]\nkind = \"weather\"\n\n[[segment]]\nkind = \"stocks\"\n"))
	if !ps.HasErrors() {
		t.Error("unknown kinds were accepted")
	}
	if !reflect.DeepEqual(r.Segments, segment.DefaultSpecs()) {
		t.Errorf("a fully-rejected segment list blanked the line: %+v", r.Segments)
	}
}
