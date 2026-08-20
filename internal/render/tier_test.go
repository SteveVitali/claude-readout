package render_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/corpus"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/render"
	"github.com/SteveVitali/claude-readout/internal/segment"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
)

// §12.1's capability cross-product, along the glyph-tier axis (§6.3).
//
// The colour-depth axis had a clean claim to test — depth changes the encoding
// and nothing else — and the tier axis has a different one, because a tier can
// change *width*: "..." is three columns where "…" is one, and a nerd-font
// branch icon adds two. A wider line can make the fitter drop something, and a
// narrower one can make it refill, so a byte-level derivation is exact only
// when no fitting happened.
//
// So the axis is pinned by two tests that meet in the middle:
//
//   - TestTierIsAGlyphSubstitution derives the expected bytes from the frozen
//     corpus by substituting glyphs, and asserts equality on every case where
//     the precondition holds — the fitter kept everything and the derived line
//     still fits. The precondition is *checked*, not assumed, and the test
//     reports how many cases it covered.
//   - TestTierStaysInsideItsRepertoire covers everything else, at every width:
//     whatever the fitter did, the line contains no character outside the
//     tier's measured repertoire. That is F2 stated as a property — a segment
//     can never reach past its tier for a character the font may not have.

// substitute rewrites a corpus line's glyphs into the tier's.
//
// It is written from §6.3's table rather than from segment.Glyphs so that a
// change to the glyph sets has to be made twice, deliberately, in two places
// that disagree loudly.
//
// Only the two width-comparable tiers are derivable this way. `nerdfont` adds
// characters rather than swapping them, and its icons live in a private-use
// range no substitution table can guess; it is pinned by
// TestNerdFontTierAddsItsIcons and by the repertoire property instead.
func substitute(line string, tier caps.Tier) (string, bool) {
	switch tier {
	case caps.Unicode:
		return line, true
	case caps.ASCII:
		return strings.NewReplacer(
			"█", "#", "▒", "-", "│", "|", "◆", "*", "·", ".",
			"…", "...", "−", "-", "→", "->", "›", ">", "‹", "<", "─", "-",
		).Replace(line), true
	case caps.Extended:
		return strings.ReplaceAll(line, "▒", "░"), true
	}
	return "", false
}

// maskBoundaryCell blanks the one cell a byte-level derivation cannot express.
//
// A meter has three states and the recorded bytes distinguish only two of
// them: the *boundary* cell is drawn in a colour blended between track and
// fill, and at a tier with an eighth-block ramp it is drawn in a different
// character and a different colour besides. Which character and which colour
// depend on a fraction the recorded line does not carry.
//
// So one cell is masked on both sides — the SGR-plus-single-character run
// whose character is a track-or-boundary glyph — and everything else is
// compared byte for byte, colours included. The masking also catches a track
// run that happens to be one cell wide, which costs a little and keeps the
// rule stateable in one sentence. The boundary character and its colour are
// pinned instead, at the unit level, by segment's
// TestASCIIMeterReadsWithoutColour, TestExtendedMeterUsesTheEighthBlockRamp
// and TestUnicodeMeterKeepsTheSingleBoundaryGlyph.
var boundaryRun = regexp.MustCompile(`\x1b\[[0-9;]*m[\x{2592}\x{2591}=\-\x{258F}\x{258E}\x{258D}\x{258C}\x{258B}\x{258A}\x{2589}](\x1b)`)

// plainCells is the same masking for a line with no colour in it — the two
// NO_COLOR corpus cases. There are no SGR runs to align on there, so the
// track-and-boundary characters are compared as one class instead of one cell.
var plainCells = strings.NewReplacer(
	"▏", "░", "▎", "░", "▍", "░", "▌", "░", "▋", "░", "▊", "░", "▉", "░", "▒", "░", "=", "-",
)

func maskBoundaryCell(s string) string {
	if !strings.Contains(s, "\x1b") {
		return plainCells.Replace(s)
	}
	return boundaryRun.ReplaceAllString(s, "<cell>$1")
}

// tierDerivable reports whether a corpus case can be derived by substitution.
//
// Two ways it can be. If the substitution preserves printed width, the fitter
// makes exactly the same decisions on the substituted segments as it made on
// the recorded ones, so the derivation is exact whatever it did — which is the
// case for the whole `extended` tier. Otherwise the derivation is exact only
// when the fitter had nothing to do: it kept every segment, and the derived
// line still fits.
func tierDerivable(t *testing.T, tc corpus.Case, tier caps.Tier, recorded, derived string) bool {
	t.Helper()
	if utf8.RuneCountInString(derived) == utf8.RuneCountInString(recorded) {
		return true
	}
	in := inputFor(t, tc)
	cfg := in.Config
	segs := segment.Build(segment.Sources{
		Payload: in.Payload, Git: in.Git, Renewal: in.Renewal,
		Now: in.Now, Home: in.Home,
	}, cfg.Style(in.Caps), cfg.Segments)
	budget := layout.Budget(in.Caps.Width, in.Padding)
	if layout.WidthOf(segs, cfg.LayoutOptions(in.Caps)) > budget {
		return false // the fitter did something; the derivation cannot know what
	}
	return textwidth.Of(strip(derived)) <= budget
}

// checkDerivation compares one rendered line against the corpus derivation,
// and reports whether the case was derivable at all.
func checkDerivation(t *testing.T, tc corpus.Case, tier caps.Tier, got string) bool {
	t.Helper()
	recorded := strings.TrimSuffix(tc.Stdout, "\n")
	want, ok := substitute(recorded, tier)
	if !ok || !tierDerivable(t, tc, tier, recorded, want) {
		return false
	}
	if maskBoundaryCell(got) != maskBoundaryCell(want) {
		t.Errorf("%s at tier %s: tier changed more than the glyphs\n got: %q\nwant: %q",
			tc.ID, tier, got, want)
	}
	return true
}

// TestTierIsAGlyphSubstitution: a tier changes exactly which characters are
// printed, and nothing else.
func TestTierIsAGlyphSubstitution(t *testing.T) {
	c := loadCorpus(t)
	for _, tier := range []caps.Tier{caps.ASCII, caps.Extended} {
		covered := 0
		for _, tc := range c.Cases {
			in := inputFor(t, tc)
			in.Caps.Tier = tier
			if checkDerivation(t, tc, tier, render.Line(in)) {
				covered++
			}
		}
		t.Logf("tier %s: %d of %d corpus cases derived from the frozen corpus",
			tier, covered, len(c.Cases))
		if covered == 0 {
			t.Errorf("tier %s: no case was derivable, so this test asserted nothing", tier)
		}
	}
}

// TestTierStaysInsideItsRepertoire is F2 as a property: at every tier, every
// payload and every width, the line prints nothing the tier's font was not
// measured for.
func TestTierStaysInsideItsRepertoire(t *testing.T) {
	c := loadCorpus(t)
	for _, tier := range caps.Tiers() {
		allowed := map[rune]bool{}
		for _, s := range segment.GlyphsFor(tier).Repertoire() {
			for _, r := range s {
				allowed[r] = true
			}
		}
		for _, state := range statePayloads(t, c) {
			for width := 40; width <= 250; width++ {
				in := state.input
				in.Caps.Tier = tier
				in.Caps.Width = width
				line := strip(render.Line(in))

				for _, r := range line {
					// The payload's own text — a model name, a branch, a path —
					// is the user's, not this program's, and every corpus
					// payload is ASCII. Anything beyond ASCII is a glyph this
					// program chose, so it has to be one the tier measured.
					if r < utf8.RuneSelf {
						if !unicode.IsPrint(r) && r != ' ' {
							t.Fatalf("%s %s w%d: control character U+%04X in %q",
								tier, state.name, width, r, line)
						}
						continue
					}
					if !allowed[r] {
						t.Fatalf("%s %s w%d: U+%04X is outside the tier's repertoire: %q",
							tier, state.name, width, r, line)
					}
				}
				if printed := textwidth.Of(line); printed > layout.Budget(width, in.Padding) {
					t.Fatalf("%s %s w%d: printed %d columns, budget %d",
						tier, state.name, width, printed, layout.Budget(width, in.Padding))
				}
				if strings.ContainsAny(line, "\n\r") {
					t.Fatalf("%s %s w%d: output contains a line break", tier, state.name, width)
				}
			}
		}
	}
}

// The nerd-font tier is the one that adds characters rather than swapping
// them, so its additions are asserted directly on the segments they belong to.
func TestNerdFontTierAddsItsIcons(t *testing.T) {
	c := loadCorpus(t)
	byID := map[string]corpus.Case{}
	for _, tc := range c.Cases {
		byID[tc.ID] = tc
	}
	tc, ok := byID["pr.w160.dark"]
	if !ok {
		t.Fatal("no pr.w160.dark case in the corpus")
	}
	in := inputFor(t, tc)
	in.Caps.Tier = caps.NerdFont
	line := strip(render.Line(in))

	g := segment.GlyphsFor(caps.NerdFont)
	for _, want := range []struct{ glyph, why string }{
		{g.Model, "the model icon replaces ◆"},
		{g.Branch, "the branch icon prefixes the branch"},
		{g.PR, "the pull-request icon replaces #"},
		{g.Divider, "the powerline divider replaces │"},
	} {
		if !strings.Contains(line, want.glyph) {
			t.Errorf("%s: %q not in %q", want.why, want.glyph, line)
		}
	}
	// And the characters they replaced are gone.
	for _, gone := range []string{"◆", "│", "#"} {
		if strings.Contains(line, gone) {
			t.Errorf("%q survived into the nerdfont line: %q", gone, line)
		}
	}
}

// Every tier must reach the fitter's own two characters, not just the
// segments'. The divider is covered above; this is the truncation marker,
// which only appears when a single load-bearing segment is wider than the
// whole budget.
func TestTruncationMarkerFollowsTheTier(t *testing.T) {
	c := loadCorpus(t)
	tc := c.Cases[0]
	for _, tier := range caps.Tiers() {
		in := inputFor(t, tc)
		in.Caps.Tier = tier
		// One segment, a label long enough that it alone cannot fit.
		in.Config.Segments = []segment.Spec{{
			Kind: segment.KindContext, Zone: segment.ZoneRight,
			Label: strings.Repeat("context-window-", 8),
		}}
		line := strip(render.Line(in))
		marker := segment.GlyphsFor(tier).Ellipsis
		if !strings.HasSuffix(line, marker) {
			t.Errorf("tier %s: truncated line does not end in %q: %q", tier, marker, line)
		}
		if printed := textwidth.Of(line); printed > layout.Budget(in.Caps.Width, in.Padding) {
			t.Errorf("tier %s: truncated to %d columns, budget %d", tier, printed, layout.Budget(in.Caps.Width, in.Padding))
		}
	}
}

// The committed half of §12.1's cross-product along this axis: a readable
// sample on disk, so a reviewer can see what each tier looks like.
var tierGoldenDir = filepath.Join(goldenDir, "tier")

func TestTierGoldenFiles(t *testing.T) {
	if *update {
		writeTierGoldenFiles(t)
	}
	files, err := filepath.Glob(filepath.Join(tierGoldenDir, "*.txt"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no tier golden files in %s (run: go test ./internal/render -update): %v",
			tierGoldenDir, err)
	}
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".txt"), func(t *testing.T) {
			gc := readGoldenFile(t, f)
			if got := render.Line(gc.input(t)) + "\n"; got != gc.Expect {
				t.Errorf("stdout differs\n got: %q\nwant: %q", got, gc.Expect)
			}
		})
	}
}

// tierGoldenCases are the states worth committing along this axis: one quiet,
// one with every meter lit, the one that carries a branch and a pull request —
// which is where the nerd-font icons show — and an elided path, which is where
// the ellipsis changes width.
var tierGoldenCases = []string{
	"nominal.w160.dark", // wide enough that the corpus derives every tier of it
	"nominal.w120.dark",
	"danger.w120.dark",
	"pr.w160.dark",
	"deep_path.w85.light",
}

func writeTierGoldenFiles(t *testing.T) {
	t.Helper()
	c := loadCorpus(t)
	byID := map[string]corpus.Case{}
	for _, tc := range c.Cases {
		byID[tc.ID] = tc
	}
	if err := os.RemoveAll(tierGoldenDir); err != nil {
		t.Fatalf("clean %s: %v", tierGoldenDir, err)
	}
	if err := os.MkdirAll(tierGoldenDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	for _, id := range tierGoldenCases {
		tc, ok := byID[id]
		if !ok {
			t.Fatalf("no corpus case %s", id)
		}
		for _, tier := range []caps.Tier{caps.ASCII, caps.Extended, caps.NerdFont} {
			in := inputFor(t, tc)
			in.Caps.Tier = tier
			line := render.Line(in)

			// A golden is only committed once the corpus agrees with it:
			// where the derivation applies, it is checked here, so a golden
			// cannot be written that contradicts the oracle.
			derivation := "rendered; the fitter reshapes this case, so the corpus cannot"
			if tier == caps.NerdFont {
				derivation = "rendered; this tier adds icons rather than swapping glyphs, so the corpus cannot"
			}
			if checkDerivation(t, tc, tier, line) {
				derivation = "checked against " + corpus.Path + " by substituting §6.3's glyphs"
			}
			derivation += ".\n# Every tier is held to the repertoire property in TestTierStaysInsideItsRepertoire"

			var h strings.Builder
			fmt.Fprintf(&h, "# %s at the %s glyph tier (§6.3).\n", id, tier)
			fmt.Fprintf(&h, "# %s\n", derivation)
			fmt.Fprintf(&h, "state: %s\n", tc.State)
			fmt.Fprintf(&h, "payload: %s.json\n", tc.State)
			fmt.Fprintf(&h, "width: %d\n", in.Caps.Width)
			fmt.Fprintf(&h, "padding: %d\n", in.Padding)
			fmt.Fprintf(&h, "appearance: %s\n", in.Caps.Appearance)
			fmt.Fprintf(&h, "depth: %s\n", in.Caps.Depth)
			fmt.Fprintf(&h, "tier: %s\n", tier)
			fmt.Fprintf(&h, "now: %s\n", strconv.FormatFloat(in.Now, 'f', -1, 64))
			fmt.Fprintf(&h, "home: %s\n", in.Home)
			fmt.Fprintf(&h, "git: %s\n", gitFixtureFor(cwdOf(in)))
			renewal := "none"
			if in.Renewal != nil {
				renewal = strconv.Itoa(*in.Renewal)
			}
			fmt.Fprintf(&h, "renewal: %s\n", renewal)
			h.WriteString("---\n")
			h.WriteString(escape(line + "\n"))
			h.WriteString("\n")

			name := fmt.Sprintf("%s.%s.txt", id, tier)
			if err := os.WriteFile(filepath.Join(tierGoldenDir, name), []byte(h.String()), 0o644); err != nil {
				t.Fatalf("write %s: %v", name, err)
			}
		}
	}
	t.Logf("wrote %d tier golden files", len(tierGoldenCases)*3)
}
