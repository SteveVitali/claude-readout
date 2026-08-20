package caps_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/caps"
)

// §6.3's ladder, rung by rung, and the tier-selection table.

// tierTable is the hand-pinned answer for each fixture font. It is written out
// rather than derived so that a change in TierFor has to be argued for against
// four real fonts, not merely observed.
var tierTable = []struct {
	fixture string
	want    caps.Tier
	why     string
}{
	{"monaco", caps.Unicode, "U+2588/2592/2502 and nothing else in Block Elements — F2"},
	{"dejavu-sans-mono", caps.Extended, "full Block Elements, no patched ranges"},
	{"cascadia-code", caps.Extended, "full Block Elements, no patched ranges"},
	{"cascadia-code-nf", caps.NerdFont, "the patched build: powerline caps and the icons"},
}

func TestTierForFixtureFonts(t *testing.T) {
	for _, tc := range tierTable {
		t.Run(tc.fixture, func(t *testing.T) {
			cov := parseFixture(t, tc.fixture)
			if got := caps.TierFor(cov); got != tc.want {
				t.Errorf("TierFor = %q, want %q (%s)", got, tc.want, tc.why)
			}
		})
	}
}

// An unresolved font is `unicode`, not `ascii`. §6.3 is explicit, and the
// difference matters: dropping a terminal to `#` and `=` because a measurement
// failed would punish a missing answer as if it were a missing glyph.
func TestTierForUnmeasuredFontIsUnicode(t *testing.T) {
	if got := caps.TierFor(caps.Coverage{}); got != caps.Unicode {
		t.Errorf("TierFor(empty) = %q, want %q", got, caps.Unicode)
	}
}

// A font that has been measured and has nothing gets `ascii`, which is the
// difference between "we did not look" and "we looked, and it is not there".
func TestTierForABarrenFontIsASCII(t *testing.T) {
	// A font with Latin and no box drawing at all.
	cov := parseFixture(t, "monaco")
	if !cov.Has(0x2588) {
		t.Fatal("fixture assumption broken")
	}
	barren := coverageOf(t, 'a', 'z')
	if got := caps.TierFor(barren); got != caps.ASCII {
		t.Errorf("TierFor(no block elements) = %q, want %q", got, caps.ASCII)
	}
}

// The requirement sets are §6.3's "Requires" column, and each tier's set must
// contain the one below it: a font that can draw `extended` can necessarily
// draw `unicode`, and a ladder that did not nest could recommend a tier whose
// own prerequisites were unmet.
func TestTierRequirementsNest(t *testing.T) {
	if len(caps.TierRequires(caps.ASCII)) != 0 {
		t.Error("`ascii` requires something; it is the floor and must require nothing")
	}
	tiers := caps.Tiers()
	for i := 1; i < len(tiers); i++ {
		lower, higher := tiers[i-1], tiers[i]
		have := map[rune]bool{}
		for _, r := range caps.TierRequires(higher) {
			have[r] = true
		}
		for _, r := range caps.TierRequires(lower) {
			if !have[r] {
				t.Errorf("%q requires U+%04X but %q does not", lower, r, higher)
			}
		}
	}
	// And every requirement is probed, so `doctor` reports on all of them.
	for _, tier := range tiers {
		probed := map[rune]bool{}
		for _, r := range caps.TierProbes(tier) {
			probed[r] = true
		}
		for _, r := range caps.TierRequires(tier) {
			if !probed[r] {
				t.Errorf("%q requires U+%04X but does not probe it", tier, r)
			}
		}
	}
}

func TestMeasureMarksRequirements(t *testing.T) {
	cov := parseFixture(t, "monaco")
	report := caps.Measure(cov, caps.Extended)
	if len(report) == 0 {
		t.Fatal("empty report")
	}
	seen := map[rune]caps.GlyphSupport{}
	for _, g := range report {
		if _, dup := seen[g.Rune]; dup {
			t.Errorf("U+%04X reported twice", g.Rune)
		}
		seen[g.Rune] = g
	}
	if g := seen[0x2588]; !g.Required || !g.Present {
		t.Errorf("U+2588: %+v; want required and present", g)
	}
	if g := seen[0x2591]; !g.Required || g.Present {
		t.Errorf("U+2591: %+v; want required and absent (F2)", g)
	}
	if g := seen[0x2026]; g.Required || !g.Present {
		t.Errorf("U+2026: %+v; want printed-but-not-required, and present", g)
	}
}

// The ladder: config, then the environment, then a cached measurement, then
// TERM, then the default. Each rung must beat every rung below it.
func TestTierLadderPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name       string
		env        map[string]string
		cached     caps.Tier
		override   string
		want       caps.Tier
		wantSource caps.TierSource
	}{
		{
			name: "nothing at all is the default",
			want: caps.Unicode, wantSource: caps.TierFromDefault,
		},
		{
			name: "TERM=dumb cannot draw box characters whatever the font",
			env:  map[string]string{"TERM": "dumb"},
			want: caps.ASCII, wantSource: caps.TierFromTerm,
		},
		{
			name: "the linux console is the same case",
			env:  map[string]string{"TERM": "linux"},
			want: caps.ASCII, wantSource: caps.TierFromTerm,
		},
		{
			name:   "a measurement beats TERM",
			env:    map[string]string{"TERM": "dumb"},
			cached: caps.Extended,
			want:   caps.Extended, wantSource: caps.TierFromFont,
		},
		{
			name:   "the environment beats a measurement",
			env:    map[string]string{caps.EnvGlyphs: "ascii"},
			cached: caps.NerdFont,
			want:   caps.ASCII, wantSource: caps.TierFromEnv,
		},
		{
			name:     "config beats the environment",
			env:      map[string]string{caps.EnvGlyphs: "ascii"},
			cached:   caps.NerdFont,
			override: "extended",
			want:     caps.Extended, wantSource: caps.TierFromConfig,
		},
		{
			name: "a TERM this program does not recognise is not guessed at",
			env:  map[string]string{"TERM": "vt220"},
			want: caps.Unicode, wantSource: caps.TierFromDefault,
		},
		{
			name: "an unknown environment value is ignored, not rejected",
			env:  map[string]string{caps.EnvGlyphs: "emoji"},
			want: caps.Unicode, wantSource: caps.TierFromDefault,
		},
		{
			name:     "`auto` is the absence of a pin",
			cached:   caps.Extended,
			override: "auto",
			want:     caps.Extended, wantSource: caps.TierFromFont,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newMemStore()
			if tc.cached != "" {
				if err := caps.CacheTier(store, env(tc.env), tc.cached); err != nil {
					t.Fatalf("CacheTier: %v", err)
				}
			}
			d := caps.Detect(caps.Options{
				Env: env(tc.env), Cache: store, GOOS: "darwin",
				ReadFile: noFile, ReadDir: noDir, Run: noRun,
			}).Apply(caps.Override{Tier: tc.override})
			if d.Tier != tc.want {
				t.Errorf("tier = %q, want %q", d.Tier, tc.want)
			}
			if d.TierSource != tc.wantSource {
				t.Errorf("source = %q, want %q", d.TierSource, tc.wantSource)
			}
		})
	}
}

// The cache is the whole path between the command that can afford to measure a
// font and the render that cannot (§6.3, D4) — the same split §6.1 rung 2
// makes for the background probe.
func TestCacheTierRoundTrip(t *testing.T) {
	e := env(map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM": "xterm-256color"})
	store := newMemStore()

	if err := caps.CacheTier(nil, e, caps.Extended); err == nil {
		t.Error("caching to no store reported success")
	}
	if err := caps.CacheTier(store, e, caps.Tier("wingdings")); err == nil {
		t.Error("cached a tier that is not a tier")
	}
	if err := caps.CacheTier(store, e, caps.NerdFont); err != nil {
		t.Fatalf("CacheTier: %v", err)
	}

	d := caps.Detect(caps.Options{Env: e, Cache: store, ReadFile: noFile, ReadDir: noDir, Run: noRun})
	if d.Tier != caps.NerdFont || d.TierSource != caps.TierFromFont {
		t.Errorf("tier = %q from %q; want %q from a measurement", d.Tier, d.TierSource, caps.NerdFont)
	}

	// Two terminals on one machine keep different fonts; one's answer must not
	// become the other's.
	other := env(map[string]string{"TERM_PROGRAM": "Apple_Terminal", "TERM": "xterm-256color"})
	d = caps.Detect(caps.Options{Env: other, Cache: store, ReadFile: noFile, ReadDir: noDir, Run: noRun})
	if d.Tier != caps.Unicode {
		t.Errorf("a second terminal inherited the first's tier: %q", d.Tier)
	}

	// And an entry past its TTL is not an answer.
	store.age = caps.TierTTL + time.Minute
	d = caps.Detect(caps.Options{Env: e, Cache: store, ReadFile: noFile, ReadDir: noDir, Run: noRun})
	if d.Tier != caps.Unicode || d.TierSource != caps.TierFromDefault {
		t.Errorf("a stale measurement was still believed: %q from %q", d.Tier, d.TierSource)
	}
}

// A cache entry holding something that is not a tier is ignored, not obeyed.
func TestDetectIgnoresACorruptCacheEntry(t *testing.T) {
	e := env(map[string]string{"TERM": "xterm-256color"})
	store := newMemStore()
	store.data[caps.TierKey(e)] = []byte("\x00\xff not a tier")
	d := caps.Detect(caps.Options{Env: e, Cache: store, ReadFile: noFile, ReadDir: noDir, Run: noRun})
	if d.Tier != caps.Unicode || d.TierSource != caps.TierFromDefault {
		t.Errorf("tier = %q from %q", d.Tier, d.TierSource)
	}
}

// render must not resolve a font: it has a 10 ms budget and font resolution is
// filesystem work (invariant 5). Detect reads the cache and nothing else.
func TestDetectDoesNotTouchTheFilesystemForFonts(t *testing.T) {
	var reads, dirs, runs int
	caps.Detect(caps.Options{
		Env:      env(map[string]string{"TERM_PROGRAM": "iTerm.app"}),
		Home:     "/home/u",
		GOOS:     "darwin",
		ReadFile: func(p string) ([]byte, error) { reads++; return nil, errNotExist },
		ReadDir:  func(string) ([]caps.DirEntry, error) { dirs++; return nil, errNotExist },
		Run:      func(time.Duration, string, ...string) (string, error) { runs++; return "", errNotExist },
	})
	// The appearance ladder reads the terminal's preferences file, which is
	// one small read and is §6.1's business. Neither a directory listing nor a
	// subprocess belongs on this path.
	if dirs != 0 {
		t.Errorf("Detect listed %d directories", dirs)
	}
	if runs != 0 {
		t.Errorf("Detect ran %d subprocesses", runs)
	}
	if reads > 4 {
		t.Errorf("Detect made %d file reads; the appearance ladder should need a handful", reads)
	}
}

// ---------------------------------------------------------------------------
// Helpers.

// memStore is a cache that round-trips, which is what the tier ladder needs:
// the command writes and a later Detect reads. age drives every entry at once
// so a test can expire the lot.
type memStore struct {
	data map[string][]byte
	age  time.Duration
}

func newMemStore() *memStore { return &memStore{data: map[string][]byte{}} }

func (s *memStore) Get(key string, ttl time.Duration) ([]byte, bool) {
	v, ok := s.data[key]
	if !ok || s.age >= ttl {
		return nil, false
	}
	return v, true
}

func (s *memStore) Put(key string, data []byte) error {
	s.data[key] = append([]byte(nil), data...)
	return nil
}

var errNotExist = os.ErrNotExist

func noFile(string) ([]byte, error)         { return nil, errNotExist }
func noDir(string) ([]caps.DirEntry, error) { return nil, errNotExist }

func parseFixture(t *testing.T, name string) caps.Coverage {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "fonts", name+".ttf"))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	cov, err := caps.ParseFont(data)
	if err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	return cov
}

// coverageOf builds a font mapping exactly one run of codepoints, for the
// cases where the question is about the ladder and not about a real font.
func coverageOf(t *testing.T, lo, hi rune) caps.Coverage {
	t.Helper()
	var b []byte
	b = appendBE16(b, 0)
	b = appendBE16(b, 1)
	b = appendBE16(b, 3)
	b = appendBE16(b, 10)
	b = appendBE32(b, 12)
	// One format 12 group.
	b = appendBE16(b, 12)
	b = appendBE16(b, 0)
	b = appendBE32(b, 28)
	b = appendBE32(b, 0)
	b = appendBE32(b, 1)
	b = appendBE32(b, uint32(lo))
	b = appendBE32(b, uint32(hi))
	b = appendBE32(b, 1)

	font := []byte{0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}
	font = append(font, 'c', 'm', 'a', 'p')
	font = appendBE32(font, 0)
	font = appendBE32(font, 28)
	font = appendBE32(font, uint32(len(b)))
	font = append(font, b...)

	cov, err := caps.ParseFont(font)
	if err != nil {
		t.Fatalf("build coverage: %v", err)
	}
	return cov
}

func appendBE16(b []byte, v uint16) []byte { return append(b, byte(v>>8), byte(v)) }
func appendBE32(b []byte, v uint32) []byte {
	return append(b, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}
