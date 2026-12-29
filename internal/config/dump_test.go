package config_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// `config dump` doubles as the starting point for a hand-edited config, so
// what it writes has to parse back to what it was given. Anything less and the
// documented workflow — dump, edit, save — silently loses keys.
func TestDumpRoundTrips(t *testing.T) {
	for _, tc := range []struct {
		name string
		of   func() config.Resolved
	}{
		{"defaults", config.Default},
		{"every key changed", customised},
		{"a custom segment", func() config.Resolved {
			r := config.Default()
			r.Segments = append(r.Segments, segment.Spec{
				Kind: segment.KindCustom, Zone: segment.ZoneRight, Rank: segment.RankCustom,
				Command: "tmux display-message -p '#S'", TimeoutMS: 50, CacheTTLS: 10,
			})
			return r
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := tc.of()
			b, err := config.Dump(want)
			if err != nil {
				t.Fatalf("dump: %v", err)
			}
			got, ps := config.Parse("dump.toml", b)
			if len(ps) != 0 {
				t.Fatalf("re-parsing a dump produced problems: %v\n%s", ps, b)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("round trip changed the config\n got: %+v\nwant: %+v\ndump:\n%s",
					got, want, b)
			}
		})
	}
}

// customised is a config with every scalar moved off its default, so a
// round-trip test cannot pass by accident on keys that happen to match.
func customised() config.Resolved {
	r := config.Default()
	r.Preset = config.PresetCompact
	r.Theme = config.Theme{
		Appearance: "light", Palette: "primer", ColorDepth: "256", Glyphs: "ascii",
	}
	r.Layout = config.Layout{Width: config.Width{Cols: 137}, ZoneDivider: false, JitterGuard: false,
		Overflow: layout.Drop, ShrinkRank: 41}
	r.Meter = segment.Meter{
		ContextCells: 9, LimitCells: 5, ContextMinCells: 3, LimitMinCells: 2,
		WarnAt: 55, DangerAt: 91, Style: segment.MeterSolid,
	}
	r.Segments = []segment.Spec{
		{Kind: segment.KindContext, Zone: segment.ZoneLeft, Rank: 3, Label: "used"},
		{Kind: segment.KindModel, Zone: segment.ZoneRight, Rank: 5, EffortRank: 33},
		{Kind: segment.KindPath, Zone: segment.ZoneLeft, Rank: 6, PathStyle: segment.PathPlain,
			MaxWidth: 31, MinWidth: 9},
		{Kind: segment.KindGit, Zone: segment.ZoneRight, Rank: 7, Show: []string{"staged", "behind"},
			MinWidth: 21},
		{Kind: segment.KindRateLimit, Zone: segment.ZoneRight, Rank: 11,
			Window: segment.WindowSevenDay, ShowReset: false, Label: "week"},
	}
	return r
}

// The dump is meant to be read as well as re-parsed.
func TestDumpIsReadable(t *testing.T) {
	b, err := config.Dump(config.Default())
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		"# claude-readout", "[theme]", "[layout]", "[meter]", "[[segment]]",
		"width =", "kind =",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("dump does not contain %q:\n%s", want, s)
		}
	}
	// A dumped row must not carry another kind's options, or copying it into a
	// config file would produce a warning the user did not earn.
	i := strings.Index(s, "kind = 'model'")
	if i < 0 {
		t.Fatalf("dump has no model row:\n%s", s)
	}
	model, _, _ := strings.Cut(s[i:], "[[segment]]")
	for _, unwanted := range []string{"window", "command", "max_width", "show ="} {
		if strings.Contains(model, unwanted) {
			t.Errorf("the model row carries %q, which belongs to another kind:\n%s", unwanted, model)
		}
	}
}

// Width is the one key §8 spells two ways. Both have to parse, and the dump
// has to choose the form that survives a round trip.
func TestWidthAcceptsBothSpellings(t *testing.T) {
	for _, tc := range []struct {
		body string
		want string
	}{
		{"[layout]\nwidth = \"auto\"\n", "auto"},
		{"[layout]\nwidth = 120\n", "120"},
		{"[layout]\nwidth = \"120\"\n", "120"},
	} {
		r, ps := config.Parse("test.toml", []byte(tc.body))
		if ps.HasErrors() {
			t.Errorf("%q: %v", tc.body, ps)
			continue
		}
		if got := r.Layout.Width.String(); got != tc.want {
			t.Errorf("%q resolved width to %q, want %q", tc.body, got, tc.want)
		}
	}
}

// The starter file `config edit` writes must itself be valid and inert: it
// documents the defaults by commenting them out, so parsing it changes nothing.
func TestStarterConfigIsValidAndInert(t *testing.T) {
	got, ps := config.Parse("starter.toml", []byte(config.Starter))
	if len(ps) != 0 {
		t.Fatalf("the starter config does not validate cleanly: %v", ps)
	}
	if !reflect.DeepEqual(got, config.Default()) {
		t.Error("the starter config changes the resolved config; every line must be commented out")
	}
}

// A config file with an empty segment list keeps the defaults rather than
// blanking the line. A footer with nothing in it is not a preference anyone
// holds, and a stray `segment = []` should not be able to produce one.
func TestEmptySegmentListKeepsTheDefaults(t *testing.T) {
	r, ps := config.Parse("test.toml", []byte("segment = []\n"))
	if ps.HasErrors() {
		t.Fatalf("unexpected errors: %v", ps)
	}
	if !reflect.DeepEqual(r.Segments, segment.DefaultSpecs()) {
		t.Errorf("an empty segment list changed the line: %+v", r.Segments)
	}
}
