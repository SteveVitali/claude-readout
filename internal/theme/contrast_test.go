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
				if want, exception := knownShortfall[p.name+"/"+h.name]; exception {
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
var knownShortfall = map[string]float64{
	// The light palette's amber fill sits just under the rule against its own
	// rendered track. Every other combination in both palettes passes.
	"light/warn": 2.46,
}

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
