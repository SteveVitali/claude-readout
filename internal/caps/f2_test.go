package caps_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/caps"
)

// F2, the second founding bug, as a regression test (§6.3, §12.1).
//
// iTerm was set to Monaco. Monaco's entire Block Elements repertoire is
// U+2588 FULL BLOCK and U+2592 MEDIUM SHADE — no eighth-blocks, no U+2591
// LIGHT SHADE. A meter drawn from eighth-blocks is therefore composed by the
// terminal from a *fallback* font at a different advance width, and the bar
// comes out jagged. That is what produced §13 rule 2, "one glyph per meter",
// and it is why `unicode` is the default tier.
//
// The fixture is a transcription of Monaco's own cmap (testdata/fonts, see
// PROVENANCE.md), and the profile that names it is the same F1 fixture: one
// iTerm profile, two founding bugs.

const f2Home = "/home/f2"

// f2Fonts fakes a macOS home and font directory containing exactly the
// fixtures named. The keys are the family names a terminal would be
// configured with.
func f2Fonts(t *testing.T, installed map[string]string) (func(string) ([]byte, error), func(string) ([]caps.DirEntry, error)) {
	t.Helper()
	const fontDir = "/System/Library/Fonts"
	files := map[string]string{}
	var entries []caps.DirEntry
	for family, fixture := range installed {
		// The filename is the family without spaces, which is how macOS
		// names Monaco.ttf, Menlo.ttc and the rest.
		name := stripSpaces(family) + ".ttf"
		files[filepath.Join(fontDir, name)] = filepath.Join("testdata", "fonts", fixture+".ttf")
		entries = append(entries, caps.DirEntry{Name: name})
	}
	itermPath := filepath.Join(f2Home, "Library", "Preferences", "com.googlecode.iterm2.plist")

	readFile := func(path string) ([]byte, error) {
		if path == itermPath {
			return os.ReadFile(filepath.Join("testdata", "f1", "com.googlecode.iterm2.plist"))
		}
		if src, ok := files[path]; ok {
			return os.ReadFile(src)
		}
		return nil, os.ErrNotExist
	}
	readDir := func(dir string) ([]caps.DirEntry, error) {
		if dir == fontDir {
			return entries, nil
		}
		return nil, os.ErrNotExist
	}
	return readFile, readDir
}

func stripSpaces(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r != ' ' {
			out = append(out, r)
		}
	}
	return string(out)
}

// TestF2MonacoHasNoEighthBlocks is the measurement the bug was a failure to
// take. Every assertion here is a fact about the real Monaco, re-derived from
// the installed font by TestFixturesMatchInstalledFonts wherever it exists.
func TestF2MonacoHasNoEighthBlocks(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "fonts", "monaco.ttf"))
	if err != nil {
		t.Fatalf("read Monaco fixture: %v", err)
	}
	cov, err := caps.ParseFont(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	for _, r := range caps.TierRequires(caps.Unicode) {
		if !cov.Has(r) {
			t.Errorf("Monaco is missing U+%04X, which the `unicode` tier requires", r)
		}
	}
	// The whole of the bug: every glyph `extended` adds is absent.
	for _, r := range []rune{0x2591, 0x258F, 0x258E, 0x258D, 0x258C, 0x258B, 0x258A, 0x2589} {
		if cov.Has(r) {
			t.Errorf("Monaco reported as having U+%04X; it does not, and F2 is back", r)
		}
	}
	// The punctuation the `unicode` tier prints but does not gate on.
	for _, r := range []rune{0x25C6, 0x00B7, 0x2026, 0x2212, 0x2192, 0x203A, 0x2039, 0x2500} {
		if !cov.Has(r) {
			t.Errorf("Monaco is missing U+%04X, which the line prints", r)
		}
	}

	if got := caps.TierFor(cov); got != caps.Unicode {
		t.Fatalf("TierFor(Monaco) = %q, want %q — a jagged meter is the consequence", got, caps.Unicode)
	}
}

// The end-to-end shape of F2: an iTerm profile that says Monaco, a Monaco on
// disk, and a tier that must come out `unicode`.
func TestF2EndToEndFromTheITermProfile(t *testing.T) {
	readFile, readDir := f2Fonts(t, map[string]string{
		"Monaco":           "monaco",
		"DejaVu Sans Mono": "dejavu-sans-mono",
	})
	o := caps.Options{
		Env:      env(map[string]string{"TERM_PROGRAM": "iTerm.app"}),
		Home:     f2Home,
		GOOS:     "darwin",
		ReadFile: readFile,
		ReadDir:  readDir,
		Run:      noRun,
	}
	m, ok := o.MeasureTier()
	if !ok {
		t.Fatalf("measurement failed: font %+v", m.Font)
	}
	if m.Font.Family != "Monaco" {
		t.Errorf("family = %q, want Monaco (from %s)", m.Font.Family, m.Font.Source)
	}
	if m.Font.Source != caps.FontFromITerm {
		t.Errorf("source = %q, want %q", m.Font.Source, caps.FontFromITerm)
	}
	if m.Tier != caps.Unicode {
		t.Errorf("tier = %q, want %q", m.Tier, caps.Unicode)
	}

	// And the report §6.3 asks doctor to print: which codepoint, and whether
	// it is a requirement or merely printed.
	missing := map[rune]bool{}
	for _, g := range caps.Measure(m.Coverage, caps.Extended) {
		if !g.Present {
			missing[g.Rune] = true
		}
		if g.Present && g.Rune == 0x2591 {
			t.Error("the per-codepoint report disagrees with the coverage")
		}
	}
	for _, r := range []rune{0x2591, 0x2589, 0x258F} {
		if !missing[r] {
			t.Errorf("the report does not name U+%04X as missing", r)
		}
	}
}

// The contrast case: the same machinery, a font that does have them. Without
// this, "always answer unicode" would pass the test above.
func TestF2AFontWithEighthBlocksGetsExtended(t *testing.T) {
	for _, tc := range []struct {
		family  string
		fixture string
		want    caps.Tier
	}{
		{"Monaco", "monaco", caps.Unicode},
		{"DejaVu Sans Mono", "dejavu-sans-mono", caps.Extended},
		{"Cascadia Code", "cascadia-code", caps.Extended},
		{"Cascadia Code NF", "cascadia-code-nf", caps.NerdFont},
	} {
		t.Run(tc.family, func(t *testing.T) {
			readFile, readDir := f2Fonts(t, map[string]string{tc.family: tc.fixture})
			o := caps.Options{
				Env: env(map[string]string{
					"TERM_PROGRAM": "ghostty",
					"HOME":         f2Home,
				}),
				Home:     f2Home,
				GOOS:     "darwin",
				ReadFile: withGhosttyConfig(readFile, f2Home, tc.family),
				ReadDir:  readDir,
				Run:      noRun,
			}
			m, ok := o.MeasureTier()
			if !ok {
				t.Fatalf("measurement failed: font %+v", m.Font)
			}
			if m.Tier != tc.want {
				t.Errorf("tier = %q, want %q (font %s at %s)", m.Tier, tc.want, m.Font.Family, m.Font.Path)
			}
		})
	}
}

// withGhosttyConfig adds a Ghostty config naming a font family to a fake
// filesystem.
func withGhosttyConfig(base func(string) ([]byte, error), home, family string) func(string) ([]byte, error) {
	path := filepath.Join(home, ".config", "ghostty", "config")
	return func(p string) ([]byte, error) {
		if p == path {
			return []byte("font-family = " + family + "\n"), nil
		}
		return base(p)
	}
}

// noRun is an Options.Run that refuses to execute anything. Every test in this
// package passes it: a unit test must never be able to reach fc-match, or the
// answer depends on the machine it runs on.
func noRun(time.Duration, string, ...string) (string, error) {
	return "", errors.New("no subprocess in tests")
}
