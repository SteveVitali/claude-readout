package caps

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The fixture fonts §12.1 asks for, and how they are made.
//
// A font file cannot simply be checked in. Monaco — the font F2 is *about* —
// is Apple's and is not redistributable at all, and the two that are freely
// licensed are three quarters of a megabyte each of glyph outlines this
// program never looks at. So the fixtures carry the one thing the parser cares
// about and nothing else: **which codepoints the font maps**, re-encoded into
// a minimal sfnt by the writer below.
//
// That makes them transcriptions of a fact rather than copies of a work — no
// outlines, no hinting, no vendor bytes — and it keeps each one a few
// kilobytes. The fact is checkable: every fixture records the exact source
// file and its SHA-256 in testdata/fonts/PROVENANCE.md, and
// TestFixturesMatchInstalledFonts re-derives any of them whose source is
// present on the machine running the tests.
//
// The one thing a transcription cannot prove is that the parser reads
// *real-world* byte layouts, because the bytes are this package's own. Two
// things close that: the writer deliberately encodes every other format-4
// segment through the glyph-index array (the idRangeOffset path real fonts use
// and a naive encoder never emits), and cmap_test.go decodes hand-computed
// byte tables that no encoder here produced.

var updateFonts = flag.Bool("update-fonts", false,
	"re-transcribe testdata/fonts from the source fonts named in fontSources")

// fontSources are the fonts the fixtures were transcribed from: where the file
// was on the machine that generated them, and what was in it. Regeneration
// re-checks the digest before believing a file, so a different build of the
// same font cannot silently redefine a fixture.
var fontSources = []struct {
	fixture string
	family  string
	// path is where the source font was found. Regeneration also honours
	// CLAUDE_READOUT_FONT_<FIXTURE> for a machine that keeps it elsewhere.
	path   string
	sha256 string
	// format is the cmap format the transcription is written in. Cascadia's
	// nerd-font build needs 12 — it maps codepoints above the BMP — and the
	// rest are written in 4, which is what their sources use.
	format int
	source string
}{
	{
		fixture: "monaco",
		family:  "Monaco",
		path:    "/System/Library/Fonts/Monaco.ttf",
		sha256:  "e110b2fb6248c654878dee87e9805ac0b2afc8fab19099cf92bfe12ea085c028",
		format:  4,
		source:  "macOS 14.4 (Sonoma) system font",
	},
	{
		fixture: "dejavu-sans-mono",
		family:  "DejaVu Sans Mono",
		path:    "/tmp/t5fonts/dejavu-fonts-ttf-2.37/ttf/DejaVuSansMono.ttf",
		sha256:  "b4a6c3e4faab8773f4ff761d56451646409f29abedd68f05d38c2df667d3c582",
		format:  4,
		source:  "dejavu-fonts-ttf-2.37",
	},
	{
		fixture: "cascadia-code",
		family:  "Cascadia Code",
		path:    "/tmp/t5fonts/CascadiaCode.ttf",
		sha256:  "54eae6e26961e980eb3e1ec4ee30f6d3ba7a932a2028832baceb91cc65844a65",
		format:  4,
		source:  "microsoft/cascadia-code v2407.24",
	},
	{
		fixture: "cascadia-code-nf",
		family:  "Cascadia Code NF",
		path:    "/tmp/t5fonts/CascadiaCodeNF.ttf",
		sha256:  "16d00fae9fc289cda8c9ee4c578ccb4d410f3fa54ec0e5a3901c059b0248a970",
		format:  12,
		source:  "microsoft/cascadia-code v2407.24, nerd-font build",
	},
}

func fontFixtureDir() string { return filepath.Join("testdata", "fonts") }

func fixturePath(name string) string {
	return filepath.Join(fontFixtureDir(), name+".ttf")
}

// loadFixture parses a committed fixture font.
func loadFixture(t *testing.T, name string) Coverage {
	t.Helper()
	data, err := os.ReadFile(fixturePath(name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	cov, err := ParseFont(data)
	if err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	return cov
}

// TestFixtureFontsParse is the floor: every committed fixture opens, names
// itself, and maps a plausible repertoire.
func TestFixtureFontsParse(t *testing.T) {
	if *updateFonts {
		writeFontFixtures(t)
	}
	for _, src := range fontSources {
		t.Run(src.fixture, func(t *testing.T) {
			data, err := os.ReadFile(fixturePath(src.fixture))
			if err != nil {
				t.Fatalf("read: %v (regenerate with: go test ./internal/caps -update-fonts)", err)
			}
			family, ok := FamilyOf(data)
			if !ok || family != src.family {
				t.Errorf("family = %q, %v; want %q", family, ok, src.family)
			}
			cov, err := ParseFont(data)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			// Every one of these is a monospace font with a Latin repertoire;
			// a transcription that lost its table would fail here first.
			if !cov.HasAll('a', 'Z', '0', ' ') {
				t.Error("fixture does not map basic Latin")
			}
			if n := cov.Count(); n < 500 {
				t.Errorf("coverage = %d codepoints, want a real repertoire", n)
			}
		})
	}
}

// TestFixturesMatchInstalledFonts re-derives a fixture from its source font
// when that font is on this machine, which is what keeps a transcription
// honest. It skips where the source is absent — a fixture whose source cannot
// be found is verified by its recorded digest and by nothing else, and saying
// so is better than pretending otherwise.
func TestFixturesMatchInstalledFonts(t *testing.T) {
	checked := 0
	for _, src := range fontSources {
		path := sourcePath(src.fixture, src.path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Logf("%s: source not on this machine (%s) — fixture unverified here", src.fixture, path)
			continue
		}
		if got := digest(data); got != src.sha256 {
			t.Logf("%s: %s is a different build (sha256 %s) — not comparing", src.fixture, path, got)
			continue
		}
		want, err := ParseFont(data)
		if err != nil {
			t.Errorf("%s: real font does not parse: %v", src.fixture, err)
			continue
		}
		got := loadFixture(t, src.fixture)
		if diff := coverageDiff(want, got, src.format); diff != "" {
			t.Errorf("%s: fixture has drifted from the real font: %s", src.fixture, diff)
		}
		checked++
	}
	t.Logf("%d of %d fixtures re-derived from their source font on this machine", checked, len(fontSources))
}

func sourcePath(fixture, def string) string {
	key := "CLAUDE_READOUT_FONT_" + strings.ToUpper(strings.ReplaceAll(fixture, "-", "_"))
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// coverageDiff compares two coverages over the range the fixture can express.
// A format-4 transcription cannot carry codepoints above the BMP, so those are
// excluded rather than reported as loss.
func coverageDiff(want, got Coverage, format int) string {
	limit := rune(0x10FFFF)
	if format == 4 {
		limit = 0xFFFE
	}
	var missing, extra []rune
	for _, r := range want.ranges {
		for c := r.lo; c <= r.hi && c <= limit; c++ {
			if !got.Has(c) {
				missing = append(missing, c)
			}
		}
	}
	for _, r := range got.ranges {
		for c := r.lo; c <= r.hi; c++ {
			if !want.Has(c) {
				extra = append(extra, c)
			}
		}
	}
	if len(missing) == 0 && len(extra) == 0 {
		return ""
	}
	return fmt.Sprintf("%d codepoints missing (first %s), %d extra (first %s)",
		len(missing), sampleRunes(missing), len(extra), sampleRunes(extra))
}

func sampleRunes(rs []rune) string {
	var parts []string
	for i, r := range rs {
		if i == 4 {
			break
		}
		parts = append(parts, fmt.Sprintf("U+%04X", r))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, " ")
}

// writeFontFixtures re-transcribes every fixture whose source font is present
// and matches its recorded digest, and rewrites PROVENANCE.md.
func writeFontFixtures(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(fontFixtureDir(), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	var provenance strings.Builder
	provenance.WriteString(`# testdata/fonts

Transcribed character maps, not fonts. Each file is a minimal sfnt carrying a
` + "`cmap`" + ` and a ` + "`name`" + ` table and nothing else: no outlines, no hinting, no
bytes from the source file. They record **which codepoints the source font
maps**, which is the only question ` + "`internal/caps`" + ` asks a font (§6.3).

Regenerate with:

    go test ./internal/caps -update-fonts

The source fonts are not in this repository. Point the generator at your own
copies with ` + "`CLAUDE_READOUT_FONT_<FIXTURE>`" + ` (e.g.
` + "`CLAUDE_READOUT_FONT_CASCADIA_CODE`" + `); it refuses any file whose SHA-256 does
not match the one recorded below.

| Fixture | Family | Source | SHA-256 of source | cmap format |
|---|---|---|---|---|
`)
	written := 0
	for _, src := range fontSources {
		path := sourcePath(src.fixture, src.path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Logf("%s: source absent (%s), keeping the committed fixture", src.fixture, path)
		} else if got := digest(data); got != src.sha256 {
			t.Fatalf("%s: %s has sha256 %s, want %s — refusing to redefine a fixture from a different build",
				src.fixture, path, got, src.sha256)
		} else {
			cov, err := ParseFont(data)
			if err != nil {
				t.Fatalf("%s: %v", src.fixture, err)
			}
			out := buildFixtureFont(cov, src.family, src.format)
			if err := os.WriteFile(fixturePath(src.fixture), out, 0o644); err != nil {
				t.Fatalf("write %s: %v", src.fixture, err)
			}
			t.Logf("%s: %d codepoints, %d bytes", src.fixture, cov.Count(), len(out))
			written++
		}
		fmt.Fprintf(&provenance, "| `%s.ttf` | %s | %s | `%s` | %d |\n",
			src.fixture, src.family, src.source, src.sha256, src.format)
	}
	provenance.WriteString(`
` + "`monaco.ttf`" + ` is the F2 fixture: Monaco maps U+2588, U+2592 and U+2502 and
none of the eighth-blocks or U+2591, which is why a meter drawn from
eighth-blocks came out jagged and why ` + "`unicode`" + ` is the default tier.
`)
	if err := os.WriteFile(filepath.Join(fontFixtureDir(), "PROVENANCE.md"), []byte(provenance.String()), 0o644); err != nil {
		t.Fatalf("write PROVENANCE.md: %v", err)
	}
	t.Logf("re-transcribed %d of %d fixtures", written, len(fontSources))
}

// ---------------------------------------------------------------------------
// The sfnt writer. It exists only to make fixtures; nothing outside a test
// builds a font.

func buildFixtureFont(cov Coverage, family string, format int) []byte {
	var cmap []byte
	if format == 12 {
		cmap = buildCmap(cov, buildSubtable12, 3, 10)
	} else {
		cmap = buildCmap(cov, buildSubtable4, 3, 1)
	}
	return buildSFNT(map[string][]byte{
		"cmap": cmap,
		"name": buildNameTable(family),
	})
}

// buildCmap wraps one subtable in a cmap header with a single encoding record.
func buildCmap(cov Coverage, sub func(Coverage) []byte, platform, encoding uint16) []byte {
	body := sub(cov)
	var b []byte
	b = appendU16(b, 0) // version
	b = appendU16(b, 1) // numTables
	b = appendU16(b, platform)
	b = appendU16(b, encoding)
	b = appendU32(b, 12) // offset to the subtable
	return append(b, body...)
}

// buildSubtable4 writes the segmented BMP mapping.
//
// Every other segment is written through the glyph-index array rather than
// with an idDelta, because that is the path real fonts use for any segment
// with a hole in it and the path a naive encoder never exercises. The parser
// has to agree with both or this fixture fails.
func buildSubtable4(cov Coverage) []byte {
	type seg struct {
		start, end uint16
		glyph      uint16
	}
	var segs []seg
	glyph := uint16(1)
	for _, r := range cov.ranges {
		if r.lo > 0xFFFE {
			break
		}
		hi := r.hi
		if hi > 0xFFFE {
			hi = 0xFFFE
		}
		segs = append(segs, seg{start: uint16(r.lo), end: uint16(hi), glyph: glyph})
		glyph += uint16(hi-r.lo) + 1
		if glyph == 0 {
			glyph = 1 // never let a run start at .notdef
		}
	}
	segs = append(segs, seg{start: 0xFFFF, end: 0xFFFF, glyph: 1})

	n := len(segs)
	// The glyph-index array follows the four parallel arrays; a segment
	// written through it points forward from its own idRangeOffset slot.
	var glyphArray []uint16
	idDelta := make([]uint16, n)
	idRangeOffset := make([]uint16, n)
	for i, s := range segs {
		useArray := i%2 == 1 && s.start != 0xFFFF
		if !useArray {
			idDelta[i] = s.glyph - s.start
			continue
		}
		// bytes from this slot to the array's first entry for this segment
		offset := (n-i)*2 + len(glyphArray)*2
		idRangeOffset[i] = uint16(offset)
		for c := s.start; ; c++ {
			glyphArray = append(glyphArray, s.glyph+(c-s.start))
			if c == s.end {
				break
			}
		}
	}

	length := 14 + 2*2*n + 2 + 2*2*n + len(glyphArray)*2
	var b []byte
	b = appendU16(b, 4)
	b = appendU16(b, uint16(length))
	b = appendU16(b, 0) // language
	b = appendU16(b, uint16(2*n))
	b = appendU16(b, 0) // searchRange — the parser does not use the search hints
	b = appendU16(b, 0) // entrySelector
	b = appendU16(b, 0) // rangeShift
	for _, s := range segs {
		b = appendU16(b, s.end)
	}
	b = appendU16(b, 0) // reservedPad
	for _, s := range segs {
		b = appendU16(b, s.start)
	}
	for _, d := range idDelta {
		b = appendU16(b, d)
	}
	for _, o := range idRangeOffset {
		b = appendU16(b, o)
	}
	for _, g := range glyphArray {
		b = appendU16(b, g)
	}
	return b
}

// buildSubtable12 writes the segmented full-Unicode mapping.
func buildSubtable12(cov Coverage) []byte {
	var groups []byte
	glyph := uint32(1)
	n := 0
	for _, r := range cov.ranges {
		groups = appendU32(groups, uint32(r.lo))
		groups = appendU32(groups, uint32(r.hi))
		groups = appendU32(groups, glyph)
		glyph += uint32(r.hi-r.lo) + 1
		n++
	}
	var b []byte
	b = appendU16(b, 12)
	b = appendU16(b, 0)
	b = appendU32(b, uint32(16+len(groups)))
	b = appendU32(b, 0) // language
	b = appendU32(b, uint32(n))
	return append(b, groups...)
}

// buildNameTable writes the two name records this program reads, in the
// Windows-Unicode encoding, plus a description recording what the file is.
func buildNameTable(family string) []byte {
	records := []struct {
		id    uint16
		value string
	}{
		{1, family},
		{10, "Transcribed character map for claude-readout tests. Not a font: no outlines."},
		{16, family},
	}
	var storage []byte
	type rec struct{ id, length, offset uint16 }
	var recs []rec
	for _, r := range records {
		encoded := utf16BE(r.value)
		recs = append(recs, rec{id: r.id, length: uint16(len(encoded)), offset: uint16(len(storage))})
		storage = append(storage, encoded...)
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].id < recs[j].id })

	storageOffset := 6 + 12*len(recs)
	var b []byte
	b = appendU16(b, 0)
	b = appendU16(b, uint16(len(recs)))
	b = appendU16(b, uint16(storageOffset))
	for _, r := range recs {
		b = appendU16(b, 3)      // platform: Windows
		b = appendU16(b, 1)      // encoding: BMP
		b = appendU16(b, 0x0409) // language: en-US
		b = appendU16(b, r.id)
		b = appendU16(b, r.length)
		b = appendU16(b, r.offset)
	}
	return append(b, storage...)
}

// buildSFNT assembles a table directory. Checksums are written as zero: this
// parser ignores them, and a fixture that claimed a checksum it had not
// computed would be worse than one that claims nothing.
func buildSFNT(tables map[string][]byte) []byte {
	tags := make([]string, 0, len(tables))
	for tag := range tables {
		tags = append(tags, tag)
	}
	sort.Strings(tags)

	headerLen := 12 + 16*len(tags)
	offset := headerLen
	offsets := make(map[string]int, len(tags))
	for _, tag := range tags {
		offsets[tag] = offset
		offset += (len(tables[tag]) + 3) &^ 3
	}

	var b []byte
	b = appendU32(b, 0x00010000)
	b = appendU16(b, uint16(len(tags)))
	b = appendU16(b, 0) // searchRange
	b = appendU16(b, 0) // entrySelector
	b = appendU16(b, 0) // rangeShift
	for _, tag := range tags {
		b = append(b, tag...)
		b = appendU32(b, 0)
		b = appendU32(b, uint32(offsets[tag]))
		b = appendU32(b, uint32(len(tables[tag])))
	}
	for _, tag := range tags {
		b = append(b, tables[tag]...)
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
	}
	return b
}

func utf16BE(s string) []byte {
	var out []byte
	for _, r := range s {
		if r > 0xFFFF {
			r = 0xFFFD
		}
		out = append(out, byte(r>>8), byte(r))
	}
	return out
}

func appendU16(b []byte, v uint16) []byte { return append(b, byte(v>>8), byte(v)) }

func appendU32(b []byte, v uint32) []byte {
	return append(b, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}
