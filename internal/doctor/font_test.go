package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
)

// §6.3 asks `doctor` to print the per-codepoint result and to name the font it
// tested. These are the rules that make that report worth reading: every
// codepoint the program can draw appears exactly once, a run of them that
// shares a verdict is one row rather than seven, and a missing one names the
// consequence rather than only the absence.

func fixtureCoverage(t *testing.T, name string) caps.Coverage {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "caps", "testdata", "fonts", name+".ttf"))
	if err != nil {
		t.Fatalf("fixture font: %v", err)
	}
	cov, err := caps.ParseFont(data)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return cov
}

// F2, as the report prints it: Monaco has the three characters `unicode` needs
// and none of the eighth-blocks, and the row says what that costs.
func TestGlyphRowsForMonaco(t *testing.T) {
	rows := glyphRows(fixtureCoverage(t, "monaco"))
	byLabel := map[string]GlyphRow{}
	for _, r := range rows {
		byLabel[r.Label] = r
	}

	for _, label := range []string{"U+2588 FULL BLOCK", "U+2592 MEDIUM SHADE", "U+2502 BOX VERTICAL"} {
		row, ok := byLabel[label]
		if !ok {
			t.Fatalf("no row for %s", label)
		}
		if !row.Present {
			t.Errorf("%s should be present in Monaco", label)
		}
		if row.Consequence != "" {
			t.Errorf("%s is present but names a consequence: %q", label, row.Consequence)
		}
	}

	// The seven eighth-blocks are one row, because seven rows saying the same
	// thing is not seven times the information.
	eighths, ok := byLabel["U+258F..U+2589 eighths"]
	if !ok {
		t.Fatalf("the eighth-blocks were not collapsed into one row: %+v", rows)
	}
	if eighths.Present {
		t.Error("Monaco does not have the eighth-blocks; that is what F2 was")
	}
	if !strings.Contains(eighths.Consequence, `tier "extended" unavailable`) {
		t.Errorf("consequence = %q, want the tier it costs", eighths.Consequence)
	}
}

// A patched font has everything, so no row names a consequence and the tier
// that follows is the top one.
func TestGlyphRowsForAPatchedFont(t *testing.T) {
	cov := fixtureCoverage(t, "cascadia-code-nf")
	for _, row := range glyphRows(cov) {
		if !row.Present {
			t.Errorf("%s is missing from a nerd font", row.Label)
		}
		if row.Consequence != "" {
			t.Errorf("%s names a consequence on a font that has everything", row.Label)
		}
	}
	if got := caps.TierFor(cov); got != caps.NerdFont {
		t.Fatalf("fixture assumption broken: tier = %q", got)
	}
}

// Every codepoint this program can draw is reported, exactly once. The two
// lists — what caps measures and what the report prints — are in different
// packages for good reasons (one is measurement, the other is presentation),
// and this is what keeps them in step.
func TestEveryProbedCodepointIsReportedOnce(t *testing.T) {
	rows := glyphRows(fixtureCoverage(t, "monaco"))
	seen := map[rune]int{}
	for _, row := range rows {
		for _, r := range runesIn(row.Label) {
			seen[r]++
		}
	}
	for _, r := range caps.TierProbes(caps.NerdFont) {
		switch seen[r] {
		case 1:
		case 0:
			t.Errorf("U+%04X is measured but never reported", r)
		default:
			t.Errorf("U+%04X is reported %d times", r, seen[r])
		}
	}
	for r, n := range seen {
		if n > 0 && !probed(r) {
			t.Errorf("U+%04X is reported but not measured", r)
		}
	}
}

// Every row names a character, not a number: "U+2591" alone is a hex code, and
// "U+2591 LIGHT SHADE" is a thing a user can look up and recognise.
func TestEveryGlyphRowIsNamed(t *testing.T) {
	for _, row := range glyphRows(fixtureCoverage(t, "monaco")) {
		if strings.Contains(row.Label, "?") {
			t.Errorf("%q has no name; add it to glyphNames", row.Label)
		}
		if width(row.Label) > glyphLabelWidth {
			t.Errorf("%q is %d columns wide and the column is %d; the row will not line up",
				row.Label, width(row.Label), glyphLabelWidth)
		}
	}
}

// An unresolved font produces no rows at all — the report says it could not
// measure, which is a different statement from "the font has nothing".
func TestNoGlyphRowsWithoutAMeasurement(t *testing.T) {
	if rows := glyphRows(caps.Coverage{}); len(rows) != 0 {
		t.Errorf("an unmeasured font produced %d rows", len(rows))
	}
}

// runesIn extracts the codepoints a row label names, including both ends of a
// range and everything between them.
func runesIn(label string) []rune {
	var out []rune
	for _, field := range strings.FieldsFunc(label, func(r rune) bool {
		return r == ' ' || r == '.'
	}) {
		hex, ok := strings.CutPrefix(field, "U+")
		if !ok {
			continue
		}
		var r rune
		for _, c := range hex {
			d := strings.IndexRune("0123456789ABCDEF", c)
			if d < 0 {
				return out
			}
			r = r*16 + rune(d)
		}
		out = append(out, r)
	}
	if len(out) == 2 {
		lo, hi := out[0], out[1]
		if lo > hi {
			lo, hi = hi, lo
		}
		out = out[:0]
		for r := lo; r <= hi; r++ {
			out = append(out, r)
		}
	}
	return out
}

func probed(r rune) bool {
	for _, p := range caps.TierProbes(caps.NerdFont) {
		if p == r {
			return true
		}
	}
	return false
}
