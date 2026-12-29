package preview_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/preview"
	"github.com/SteveVitali/claude-readout/internal/sample"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
)

var sgr = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func strip(s string) string { return sgr.ReplaceAllString(s, "") }

// The invariant this command must not be the exception to (§5.1, §13.9).
//
// `preview` draws the same line `render` draws, so wrapping is exactly as
// unrecoverable here — and worse, because a preview that wrapped would be
// telling the user their real status line wraps. Every built-in session, every
// tier, every width the ladder can produce.
func TestPreviewNeverWraps(t *testing.T) {
	cfg := config.Default()
	for _, s := range sample.Sessions() {
		for _, tier := range caps.Tiers() {
			for width := config.MinWidth; width <= 250; width++ {
				c := caps.Caps{
					Appearance: caps.Dark, Depth: caps.TrueColor, Tier: tier, Width: width,
				}
				line := preview.Line(cfg, c, s)
				if strings.ContainsAny(line, "\n\r") {
					t.Fatalf("%s %s w%d: the line contains a break: %q", s.Name, tier, width, line)
				}
				if printed := textwidth.Of(strip(line)); printed > layout.Budget(width, 0, layout.Defaults()) {
					t.Fatalf("%s %s w%d: printed %d columns, budget %d: %q",
						s.Name, tier, width, printed, layout.Budget(width, 0, layout.Defaults()), line)
				}
			}
		}
	}
}

// Every heading line is a heading, every rendered line is a rendered line, and
// the rendered one is never indented — a preview whose line started two
// columns in would answer "does it fit" wrongly.
func TestWriteDrawsOneLinePerSessionPerVariant(t *testing.T) {
	var out bytes.Buffer
	variants := preview.Variants([]string{"primer"},
		[]caps.Appearance{caps.Dark, caps.Light}, []int{80, 120}, caps.Unicode)
	sessions := sample.Sessions()

	preview.Write(&out, preview.Options{
		Config:   config.Default(),
		Caps:     caps.Default(),
		Sessions: sessions,
		Variants: variants,
	})

	text := strip(out.String())
	if got := strings.Count(text, "primer · "); got != len(variants) {
		t.Errorf("%d headings, want %d\n%s", got, len(variants), text)
	}
	for _, s := range sessions {
		if got := strings.Count(text, "  "+s.Name+" — "); got != len(variants) {
			t.Errorf("%s labelled %d times, want %d", s.Name, got, len(variants))
		}
	}
	for _, want := range []string{"width 80 (budget 76)", "width 120 (budget 116)", "dark", "light"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in the output:\n%s", want, text)
		}
	}
	// The rendered lines themselves: unindented, one per session per variant.
	// Even the empty payload draws one — a status line that vanished when
	// Claude Code sent something unrecognisable would be the failure §13.9
	// forbids, and this is where that is visible.
	drawn := 0
	for _, line := range strings.Split(text, "\n") {
		if line != "" && !strings.HasPrefix(line, " ") && !strings.Contains(line, " · ") {
			drawn++
		}
	}
	if want := len(variants) * len(sessions); drawn != want {
		t.Errorf("%d drawn lines, want %d\n%s", drawn, want, text)
	}
}

// --no-color reaches a preview the same way it reaches a render: through the
// depth, so nothing here needs to know about it.
func TestWriteEmitsNoEscapesWithoutColour(t *testing.T) {
	var out bytes.Buffer
	preview.Write(&out, preview.Options{
		Config:   config.Default(),
		Caps:     caps.Caps{Appearance: caps.Dark, Depth: caps.NoColor, Tier: caps.Unicode, Width: 100},
		Sessions: sample.Sessions(),
		Variants: preview.Variants([]string{"primer"}, []caps.Appearance{caps.Dark}, []int{100}, caps.Unicode),
	})
	if strings.Contains(out.String(), "\x1b[") {
		t.Errorf("escapes with depth=none:\n%q", out.String())
	}
}

// The cross product is ordered so the output reads as themes of widths rather
// than as an unsorted pile.
func TestVariantsAreOrdered(t *testing.T) {
	got := preview.Variants([]string{"primer"},
		[]caps.Appearance{caps.Dark, caps.Light}, []int{80, 120}, caps.Extended)
	want := []preview.Variant{
		{Palette: "primer", Appearance: caps.Dark, Tier: caps.Extended, Width: 80},
		{Palette: "primer", Appearance: caps.Dark, Tier: caps.Extended, Width: 120},
		{Palette: "primer", Appearance: caps.Light, Tier: caps.Extended, Width: 80},
		{Palette: "primer", Appearance: caps.Light, Tier: caps.Extended, Width: 120},
	}
	if len(got) != len(want) {
		t.Fatalf("%d variants, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("variant %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// --all-themes is every palette this build has, in both appearances. v0.1.0
// ships one palette, so it is the light and the dark of it.
func TestAllThemes(t *testing.T) {
	palettes, appearances := preview.AllThemes()
	if len(palettes) == 0 {
		t.Fatal("no palettes")
	}
	if len(appearances) != 2 {
		t.Errorf("appearances = %v, want both", appearances)
	}
}

func TestParseState(t *testing.T) {
	for _, name := range sample.Names() {
		if _, err := preview.ParseState(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := preview.ParseState("nope")
	if err == nil {
		t.Fatal("an unknown state was accepted")
	}
	// The error is a list, because the set is short and a user who typed the
	// wrong one wants to be told the right ones.
	for _, name := range sample.Names() {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("the error does not mention %q: %v", name, err)
		}
	}
}

func TestParseTier(t *testing.T) {
	for _, tier := range caps.Tiers() {
		got, err := preview.ParseTier(string(tier))
		if err != nil || got != tier {
			t.Errorf("%s: %v %v", tier, got, err)
		}
	}
	if _, err := preview.ParseTier("nerd-font"); err == nil {
		t.Error("an unknown tier was accepted")
	} else if !strings.Contains(err.Error(), "nerdfont") {
		t.Errorf("the error does not list the tiers: %v", err)
	}
}
