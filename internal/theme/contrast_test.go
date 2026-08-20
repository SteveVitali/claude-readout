package theme_test

import (
	"math"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/theme"
)

// §13 rule 4 states the contrast law and says it is enforced by a unit test
// over the palette table. This is that test.
//
// The comparison for a fill is against the *rendered* track, not the track
// colour: the track is U+2592 at roughly 50% coverage, so what the eye sees is
// a half-and-half blend of the track colour and the terminal background (§13
// rule 3). Measured that way this table reproduces Appendix A's published
// numbers — 1.46:1 for the rendered track and 3.62-4.81:1 for the fills
// against #14191E — which is what confirms the model.
const (
	minTextOnBackground = 4.5
	minFillOnBackground = 3.0
	minFillOnTrack      = 2.5
	trackCoverage       = 0.5
)

func TestPaletteContrast(t *testing.T) {
	for _, p := range []struct {
		name       string
		palette    theme.Palette
		background paint.RGB
	}{
		{"light", theme.Light, paint.RGB{R: 250, G: 250, B: 250}},
		{"dark", theme.Dark, paint.RGB{R: 13, G: 17, B: 23}},
	} {
		t.Run(p.name, func(t *testing.T) {
			track := over(p.palette.Track, p.background, trackCoverage)
			for _, h := range []struct {
				name string
				heat theme.Heat
			}{
				{"good", p.palette.Good},
				{"warn", p.palette.Warn},
				{"danger", p.palette.Danger},
			} {
				// A percentage is a few pixels of stroke, so it needs text
				// contrast.
				if got := contrast(h.heat.Text, p.background); got < minTextOnBackground {
					t.Errorf("%s text on background = %.2f:1, want >= %.2f:1",
						h.name, got, minTextOnBackground)
				}
				// A bar is a large field of colour, so it needs less.
				if got := contrast(h.heat.Fill, p.background); got < minFillOnBackground {
					t.Errorf("%s fill on background = %.2f:1, want >= %.2f:1",
						h.name, got, minFillOnBackground)
				}
				got := contrast(h.heat.Fill, track)
				if sf, exception := knownShortfall[p.name+"/"+h.name]; exception {
					want := sf.trueColor
					// Recorded, not waived. This palette entry is inherited
					// from the reference implementation and is pinned by the
					// byte-identity corpus, so it cannot be corrected without
					// a corpus change; the test holds it at its measured value
					// so it cannot quietly get worse.
					if math.Abs(got-want) > 0.01 {
						t.Errorf("%s fill on rendered track = %.2f:1, want the recorded %.2f:1 "+
							"(a known shortfall against the %.2f:1 rule; changing it needs a corpus decision)",
							h.name, got, want, minFillOnTrack)
					}
					continue
				}
				if got < minFillOnTrack {
					t.Errorf("%s fill on rendered track = %.2f:1, want >= %.2f:1",
						h.name, got, minFillOnTrack)
				}
			}
		})
	}
}

// knownShortfall records palette entries that do not meet §13 rule 4 and
// cannot be changed without breaking byte-identity with the reference corpus.
//
// Each entry carries the measured ratio at every depth it survives to, because
// quantisation is a second, independent way to lose contrast: the 24-bit value
// is pinned by the corpus, and the 256-colour value is pinned by §6.2's
// nearest-neighbour rule, so neither number is free to be "fixed" — but both
// must be prevented from quietly getting worse.
var knownShortfall = map[string]shortfall{
	// The light palette's amber fill sits just under the rule against its own
	// rendered track, and quantisation makes it worse: the cube's nearest
	// amber is brighter than the authored one (#af8700 against #b07800) and
	// the nearest track is brighter still, so the pair converges. Every other
	// combination in both palettes passes at both depths.
	//
	// It is not dangerous — bar length encodes the value redundantly, which is
	// the whole reason §13.2 says the layout reads without colour — but it is
	// a real shortfall and it is recorded rather than waived.
	"light/warn": {trueColor: 2.46, indexed256: 2.19},
}

type shortfall struct{ trueColor, indexed256 float64 }

// over composites fg onto bg at the given coverage.
func over(fg, bg paint.RGB, alpha float64) paint.RGB {
	mix := func(a, b uint8) uint8 {
		return uint8(math.Round(float64(a)*alpha + float64(b)*(1-alpha)))
	}
	return paint.RGB{R: mix(fg.R, bg.R), G: mix(fg.G, bg.G), B: mix(fg.B, bg.B)}
}

// contrast is the WCAG 2.x contrast ratio.
func contrast(a, b paint.RGB) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func relativeLuminance(c paint.RGB) float64 {
	return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
}

func channel(v uint8) float64 {
	f := float64(v) / 255
	if f <= 0.03928 {
		return f / 12.92
	}
	return math.Pow((f+0.055)/1.055, 2.4)
}

// TestHeatThresholds pins the boundaries at which a meter changes colour.
func TestHeatThresholds(t *testing.T) {
	p := theme.Dark
	for _, tc := range []struct {
		pct  float64
		want paint.RGB
	}{
		{0, p.Good.Fill},
		{59.9, p.Good.Fill},
		{60, p.Warn.Fill},
		{84.9, p.Warn.Fill},
		{85, p.Danger.Fill},
		{100, p.Danger.Fill},
	} {
		if got := p.HeatFor(tc.pct, theme.DefaultThresholds()).Fill; got != tc.want {
			t.Errorf("HeatFor(%v) = %v, want %v", tc.pct, got, tc.want)
		}
	}
}

// TestForDefaultsToDark is §6.1's last rung: an unknown appearance is dark,
// because a light palette on a dark terminal is the worse failure.
func TestForDefaultsToDark(t *testing.T) {
	if theme.For("nonsense") != theme.Dark {
		t.Error("unknown appearance should fall back to the dark palette")
	}
	if theme.For("light") != theme.Light {
		t.Error("light appearance should select the light palette")
	}
}

// §13 rule 4 again, this time after quantisation (§6.2).
//
// The rule is stated over the palette table, and until the colour-depth work
// the palette table was what shipped. It is not any more: on a 256-colour
// terminal what reaches the screen is the *quantised* colour, and a
// quantiser that moved a fill by twenty per cent of its luminance would break
// the rule without touching a single palette value. So the same contrast law
// is measured on what is actually sent.
//
// Sixteen colours is deliberately not measured this way, and the reason is
// not laziness: indices 0-15 are whatever the user's terminal theme says they
// are, so a contrast ratio computed against xterm's nominal values would be a
// number about a terminal nobody is running. What is enforced there instead is
// that the heat ramp survives as green/yellow/red, which is the property that
// does not depend on the theme — see TestHeatRampSurvivesSixteenColours in
// internal/paint.
func TestQuantisedPaletteContrast(t *testing.T) {
	for _, p := range []struct {
		name       string
		palette    theme.Palette
		background paint.RGB
	}{
		{"light", theme.Light, paint.RGB{R: 250, G: 250, B: 250}},
		{"dark", theme.Dark, paint.RGB{R: 13, G: 17, B: 23}},
	} {
		t.Run(p.name, func(t *testing.T) {
			q := func(c paint.RGB) paint.RGB { return paint.Color256(paint.Index256(c)) }
			track := over(q(p.palette.Track), p.background, trackCoverage)
			for _, h := range []struct {
				name string
				heat theme.Heat
			}{
				{"good", p.palette.Good},
				{"warn", p.palette.Warn},
				{"danger", p.palette.Danger},
			} {
				text, fill := q(h.heat.Text), q(h.heat.Fill)
				if got := contrast(text, p.background); got < minTextOnBackground {
					t.Errorf("%s text quantised to 256 = %.2f:1 on background, want >= %.2f:1",
						h.name, got, minTextOnBackground)
				}
				if got := contrast(fill, p.background); got < minFillOnBackground {
					t.Errorf("%s fill quantised to 256 = %.2f:1 on background, want >= %.2f:1",
						h.name, got, minFillOnBackground)
				}
				got := contrast(fill, track)
				if sf, exception := knownShortfall[p.name+"/"+h.name]; exception {
					// Recorded, not waived: quantisation costs this entry a
					// further 0.27:1, and the number is pinned so it cannot
					// drift any further without someone deciding to let it.
					if math.Abs(got-sf.indexed256) > 0.01 {
						t.Errorf("%s fill on the quantised track = %.2f:1, want the recorded "+
							"%.2f:1 (a known shortfall against the %.2f:1 rule, worse than "+
							"the %.2f:1 it measures at 24 bits)",
							h.name, got, sf.indexed256, minFillOnTrack, sf.trueColor)
					}
					continue
				}
				if got < minFillOnTrack {
					t.Errorf("%s fill quantised to 256 = %.2f:1 on the rendered track, want >= %.2f:1",
						h.name, got, minFillOnTrack)
				}
			}
		})
	}
}

// Quantisation must not collapse two roles the design keeps apart. It does
// collapse one pair, and that pair is named here rather than left to be
// discovered: the dark accent (an orange) and the dark danger text (a salmon)
// are the same xterm index. They stay distinguishable because the accent is
// the one bold thing on the line (§13 rule 1), and `doctor` is where a user
// should hear about it.
func TestQuantisationCollisions(t *testing.T) {
	type role struct {
		name  string
		color paint.RGB
	}
	for _, p := range []struct {
		name    string
		palette theme.Palette
	}{{"light", theme.Light}, {"dark", theme.Dark}} {
		roles := []role{
			{"accent", p.palette.Accent},
			{"location", p.palette.Location},
			{"primary", p.palette.Primary},
			{"secondary", p.palette.Secondary},
			{"muted", p.palette.Muted},
			{"track", p.palette.Track},
			{"good fill", p.palette.Good.Fill},
			{"good text", p.palette.Good.Text},
			{"warn fill", p.palette.Warn.Fill},
			{"warn text", p.palette.Warn.Text},
			{"danger fill", p.palette.Danger.Fill},
			{"danger text", p.palette.Danger.Text},
		}
		known := map[string]bool{"dark: accent = danger text": true}
		seen := map[uint8]string{}
		for _, r := range roles {
			i := paint.Index256(r.color)
			if prev, dup := seen[i]; dup {
				pair := p.name + ": " + prev + " = " + r.name
				if !known[pair] {
					t.Errorf("%s both quantise to xterm %d; two roles the design "+
						"keeps apart have become one colour", pair, i)
				}
				continue
			}
			seen[i] = r.name
		}
	}
}
