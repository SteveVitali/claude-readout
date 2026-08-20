package segment

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/theme"
)

// D6, written out: which character fills each role, per tier.
//
// The table is §6.3's, transcribed by hand rather than derived from the code,
// so that changing a glyph is a change to a stated design and not a silent
// edit to a var block.
func TestGlyphTable(t *testing.T) {
	for _, tc := range []struct {
		tier                       caps.Tier
		full, boundary, track      string
		divider, model, branch, pr string
		ellipsis, resets           string
		ramp                       []string
	}{
		{
			tier: caps.ASCII,
			full: "#", boundary: "=", track: "-",
			divider: "|", model: "*", branch: "", pr: "",
			ellipsis: "...", resets: "->",
			ramp: nil,
		},
		{
			tier: caps.Unicode,
			full: "█", boundary: "▒", track: "▒",
			divider: "│", model: "◆", branch: "", pr: "",
			ellipsis: "…", resets: "→",
			ramp: nil,
		},
		{
			tier: caps.Extended,
			full: "█", boundary: "▒", track: "░",
			divider: "│", model: "◆", branch: "", pr: "",
			ellipsis: "…", resets: "→",
			ramp: []string{"▏", "▎", "▍", "▌", "▋", "▊", "▉"},
		},
		{
			tier: caps.NerdFont,
			full: "█", boundary: "▒", track: "░",
			divider: "", model: "", branch: "", pr: "",
			ellipsis: "…", resets: "→",
			ramp: []string{"▏", "▎", "▍", "▌", "▋", "▊", "▉"},
		},
	} {
		t.Run(string(tc.tier), func(t *testing.T) {
			g := GlyphsFor(tc.tier)
			for _, f := range []struct{ name, got, want string }{
				{"Full", g.Full, tc.full},
				{"Boundary", g.Boundary, tc.boundary},
				{"Track", g.Track, tc.track},
				{"Divider", g.Divider, tc.divider},
				{"Model", g.Model, tc.model},
				{"Branch", g.Branch, tc.branch},
				{"PR", g.PR, tc.pr},
				{"Ellipsis", g.Ellipsis, tc.ellipsis},
				{"Resets", g.Resets, tc.resets},
			} {
				if f.got != f.want {
					t.Errorf("%s = %q, want %q", f.name, f.got, f.want)
				}
			}
			if strings.Join(g.Ramp, "") != strings.Join(tc.ramp, "") {
				t.Errorf("Ramp = %q, want %q", g.Ramp, tc.ramp)
			}
		})
	}
}

// An unknown tier gets `unicode` — the default and §6.3's fallback for a font
// that cannot be resolved.
func TestGlyphsForUnknownTierIsUnicode(t *testing.T) {
	for _, tier := range []caps.Tier{"", "emoji", "nerd", "ASCII"} {
		if got := GlyphsFor(tier); got.Full != Block || got.Divider != Pipe {
			t.Errorf("GlyphsFor(%q) is not the unicode set: %+v", tier, got)
		}
	}
}

// The `unicode` set is the reference implementation's, character for
// character. It is the anchor for invariant 2: the corpus renders at this tier,
// so a change here is a change to 112 frozen files.
func TestUnicodeTierIsTheReferenceRepertoire(t *testing.T) {
	g := GlyphsFor(caps.Unicode)
	for _, f := range []struct {
		name      string
		got, want string
	}{
		{"Full", g.Full, Block},
		{"Boundary", g.Boundary, Shade},
		{"Track", g.Track, Shade},
		{"Divider", g.Divider, Pipe},
		{"Model", g.Model, Diamond},
		{"Dot", g.Dot, Dot},
		{"Ellipsis", g.Ellipsis, Ellipsis},
		{"Minus", g.Minus, Minus},
		{"Resets", g.Resets, Resets},
		{"Ahead", g.Ahead, Ahead},
		{"Behind", g.Behind, Behind},
		{"Rule", g.Rule, Rule},
	} {
		if f.got != f.want {
			t.Errorf("%s = %q, want the reference's %q", f.name, f.got, f.want)
		}
	}
	if g.Branch != "" || g.PR != "" {
		t.Error("the unicode tier draws an icon the reference does not")
	}
}

// The seam between the two halves of §6.3: internal/caps decides which
// codepoints a font must have, this package decides which characters get
// drawn. They live in different packages because one is measurement and the
// other is design — and this test is what stops them drifting apart.
func TestEveryDrawnGlyphIsMeasured(t *testing.T) {
	drawnBySomeTier := map[rune]bool{}
	for _, tier := range caps.Tiers() {
		for _, s := range GlyphsFor(tier).Repertoire() {
			for _, r := range s {
				drawnBySomeTier[r] = true
			}
		}
	}
	for _, tier := range caps.Tiers() {
		t.Run(string(tier), func(t *testing.T) {
			probed := map[rune]bool{}
			for _, r := range caps.TierProbes(tier) {
				probed[r] = true
			}
			drawn := map[rune]bool{}
			for _, s := range GlyphsFor(tier).Repertoire() {
				for _, r := range s {
					drawn[r] = true
					// ASCII needs no measuring: it is the one repertoire every
					// font in existence has, which is why `ascii` is the floor
					// and requires nothing.
					if r < utf8.RuneSelf {
						continue
					}
					if !probed[r] {
						t.Errorf("the %q tier draws U+%04X, which internal/caps never checks the font for", tier, r)
					}
				}
			}

			// The other direction, with its one deliberate exception.
			for _, r := range caps.TierRequires(tier) {
				if drawn[r] {
					continue
				}
				if r == 0xE0B0 {
					// The solid powerline cap. Nothing draws it; requiring it
					// is what makes "powerline caps" a measured fact about the
					// font rather than an inference from the thin divider.
					continue
				}
				if drawnBySomeTier[r] {
					// The requirement sets nest, so a tier that replaces a
					// lower tier's character still requires it — `nerdfont`
					// keeps U+2502 on its list although its divider is a
					// powerline glyph. Requiring less would let the ladder
					// recommend a tier whose fallback could not be drawn.
					continue
				}
				t.Errorf("the %q tier requires U+%04X but no tier draws it", tier, r)
			}
		})
	}
}

// §13.2: `ascii` is a complete, supported experience. That means two things
// mechanically — it prints nothing outside ASCII, and its three meter states
// are three different characters, so the reading survives with colour off.
func TestASCIITierIsSelfSufficient(t *testing.T) {
	g := GlyphsFor(caps.ASCII)
	for _, s := range g.Repertoire() {
		for _, r := range s {
			if r >= utf8.RuneSelf {
				t.Errorf("the ascii tier draws U+%04X", r)
			}
		}
	}
	if g.Full == g.Boundary || g.Boundary == g.Track || g.Full == g.Track {
		t.Errorf("ascii meter states are not three distinct characters: %q %q %q",
			g.Full, g.Boundary, g.Track)
	}
}

// The `extended` boundary cell is drawn at eighth-cell resolution, which is
// the whole reason a font is measured rather than assumed.
func TestExtendedMeterUsesTheEighthBlockRamp(t *testing.T) {
	st := DefaultStyle(caps.Caps{Appearance: caps.Dark, Depth: caps.NoColor, Tier: caps.Extended, Width: 100},
		theme.Dark, paint.Painter{})
	// 14 cells: 50% is exactly 7 full cells and no boundary; the values
	// between step through the ramp.
	for _, tc := range []struct {
		pct  float64
		want string
	}{
		{0, "░░░░░░░░░░░░░░"},
		{50, "███████░░░░░░░"},
		{50 + 100.0/14/8*1.5, "███████▏░░░░░░"},
		{50 + 100.0/14/8*4.5, "███████▌░░░░░░"},
		{50 + 100.0/14/8*7.5, "███████▉░░░░░░"},
		{100, "██████████████"},
	} {
		if got := st.meter(tc.pct, 14); got != tc.want {
			t.Errorf("meter(%.3f) = %q, want %q", tc.pct, got, tc.want)
		}
	}
}

// The same values at `unicode`, where the font has no ramp: one boundary
// character, tinted. With colour off it is indistinguishable from the track,
// which is exactly the trade the ramp exists to improve on and exactly what
// the reference implementation shipped.
func TestUnicodeMeterKeepsTheSingleBoundaryGlyph(t *testing.T) {
	st := DefaultStyle(caps.Caps{Appearance: caps.Dark, Depth: caps.NoColor, Tier: caps.Unicode, Width: 100},
		theme.Dark, paint.Painter{})
	if got, want := st.meter(60, 14), "████████▒▒▒▒▒▒"; got != want {
		t.Errorf("meter(60) = %q, want %q", got, want)
	}
}

// `solid` and `rule` draw every cell with one character on purpose. A ramp
// there would silently turn one meter style into another.
func TestMeterStylesOverrideTheRamp(t *testing.T) {
	c := caps.Caps{Appearance: caps.Dark, Depth: caps.NoColor, Tier: caps.Extended, Width: 100}
	for _, tc := range []struct {
		style MeterStyle
		want  string
	}{
		{MeterSolid, "████████░░░░░░"},
		// With colour off a rule has no dithered form, so its empty half is
		// empty — the reading is carried by length alone.
		{MeterRule, "────────      "},
	} {
		st := DefaultStyle(c, theme.Dark, paint.Painter{})
		st.Meter.Style = tc.style
		if got := st.meter(60, 14); got != tc.want {
			t.Errorf("%s meter(60) = %q, want %q", tc.style, got, tc.want)
		}
	}
}

// The ascii bar reads without colour, which is the claim §13.2 makes for it.
func TestASCIIMeterReadsWithoutColour(t *testing.T) {
	st := DefaultStyle(caps.Caps{Appearance: caps.Dark, Depth: caps.NoColor, Tier: caps.ASCII, Width: 100},
		theme.Dark, paint.Painter{})
	if got, want := st.meter(60, 14), "########=-----"; got != want {
		t.Errorf("meter(60) = %q, want %q", got, want)
	}
}
