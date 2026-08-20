package caps

import (
	"testing"
)

// The parser, decoded from bytes this package did not encode.
//
// The fixture fonts are transcriptions written by fontfixture_test.go's own
// sfnt writer, so on their own they would prove only that the writer and the
// parser agree with each other. The tables below are laid out by hand, byte by
// byte, against the OpenType specification — offsets computed in the comments
// so a reviewer can check them — which is what makes them an independent
// oracle for the two formats §6.3 names.

// handFormat4 is a format 4 subtable exercising all three ways the format
// declares a mapping:
//
//	segment 0  U+0030..U+0032  idDelta 0xFFCF, so U+0031 lands on glyph 0
//	segment 1  U+0041..U+0043  idDelta 0xFFC0, a plain contiguous run
//	segment 2  U+0058..U+005A  idRangeOffset, glyph array [10, 0, 12]
//	segment 3  U+FFFF          the mandatory sentinel
//
// Both holes matter. A parser that assumes a segment is wholly covered — the
// easy mistake, and the one that would report Monaco as having eighth-blocks —
// reports U+0031 and U+0059 as drawn. They are not.
//
//	 0  format 4              14  endCode[4]      = 0032 0043 005A FFFF
//	 2  length 54             22  reservedPad     = 0000
//	 4  language 0            24  startCode[4]    = 0030 0041 0058 FFFF
//	 6  segCountX2 8          32  idDelta[4]      = FFCF FFC0 0000 0001
//	 8  searchRange 0         40  idRangeOffset[4]= 0000 0000 0004 0000
//	10  entrySelector 0       48  glyphIdArray[3] = 000A 0000 000C
//	12  rangeShift 0
//
// Segment 2's idRangeOffset slot is at 44; 44 + 4 = 48, the first glyph-array
// entry, which is what "offset from its own address" means.
var handFormat4 = []byte{
	0x00, 0x04, 0x00, 0x36, 0x00, 0x00, 0x00, 0x08, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x32, 0x00, 0x43, 0x00, 0x5A, 0xFF, 0xFF,
	0x00, 0x00,
	0x00, 0x30, 0x00, 0x41, 0x00, 0x58, 0xFF, 0xFF,
	0xFF, 0xCF, 0xFF, 0xC0, 0x00, 0x00, 0x00, 0x01,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x04, 0x00, 0x00,
	0x00, 0x0A, 0x00, 0x00, 0x00, 0x0C,
}

// handFormat12 is a format 12 subtable with two groups, one of them starting
// at glyph 0 — a run whose first codepoint is .notdef.
//
//	0  format 12    8  language 0    16  group 0: 0001F600..0001F602 -> glyph 5
//	2  reserved 0  12  nGroups 2     28  group 1: 000F0000..000F0001 -> glyph 0
//	4  length 40
var handFormat12 = []byte{
	0x00, 0x0C, 0x00, 0x00, 0x00, 0x00, 0x00, 0x28,
	0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x02,
	0x00, 0x01, 0xF6, 0x00, 0x00, 0x01, 0xF6, 0x02, 0x00, 0x00, 0x00, 0x05,
	0x00, 0x0F, 0x00, 0x00, 0x00, 0x0F, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00,
}

// wrapCmap puts a subtable in a cmap table with one encoding record.
func wrapCmap(sub []byte, platform, encoding uint16) []byte {
	b := []byte{0x00, 0x00, 0x00, 0x01}
	b = appendU16(b, platform)
	b = appendU16(b, encoding)
	b = appendU32(b, 12)
	return append(b, sub...)
}

// fontWith builds a one-table sfnt around a cmap.
func fontWith(cmap []byte) []byte { return buildSFNT(map[string][]byte{"cmap": cmap}) }

// rebaseTables shifts a face's table offsets by base. A face inside a
// collection keeps its table records' offsets relative to the *file*, not to
// itself, which is the detail that makes a collection more than a concatenation
// — and the detail a test that just appended a face would fail to exercise.
func rebaseTables(face []byte, base uint32) []byte {
	out := append([]byte(nil), face...)
	numTables, _ := u16(out, 4)
	for i := 0; i < int(numTables); i++ {
		field := 12 + i*16 + 8
		off, _ := u32(out, field)
		copy(out[field:], appendU32(nil, off+base))
	}
	return out
}

func TestParseFormat4HandLaidOut(t *testing.T) {
	cov, err := ParseFont(fontWith(wrapCmap(handFormat4, 3, 1)))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	for _, tc := range []struct {
		r    rune
		want bool
		why  string
	}{
		{'0', true, "idDelta run, before the hole"},
		{'1', false, "idDelta sends it to glyph 0"},
		{'2', true, "idDelta run, after the hole"},
		{'A', true, "plain idDelta run"},
		{'C', true, "last of the idDelta run"},
		{'D', false, "outside every segment"},
		{'X', true, "glyph array entry 10"},
		{'Y', false, "glyph array entry 0"},
		{'Z', true, "glyph array entry 12"},
		{'W', false, "before the glyph-array segment"},
		{0xFFFF, false, "the sentinel maps nothing"},
	} {
		if got := cov.Has(tc.r); got != tc.want {
			t.Errorf("Has(U+%04X) = %v, want %v (%s)", tc.r, got, tc.want, tc.why)
		}
	}
	if got, want := cov.Count(), 7; got != want {
		t.Errorf("Count() = %d, want %d", got, want)
	}
}

func TestParseFormat12HandLaidOut(t *testing.T) {
	cov, err := ParseFont(fontWith(wrapCmap(handFormat12, 3, 10)))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	for _, tc := range []struct {
		r    rune
		want bool
		why  string
	}{
		{0x1F5FF, false, "below the first group"},
		{0x1F600, true, "first group, first codepoint"},
		{0x1F602, true, "first group, last codepoint"},
		{0x1F603, false, "above the first group"},
		{0xF0000, false, "the group starts at glyph 0, which is .notdef"},
		{0xF0001, true, "the rest of that group is real"},
		{0xF0002, false, "above the second group"},
	} {
		if got := cov.Has(tc.r); got != tc.want {
			t.Errorf("Has(U+%04X) = %v, want %v (%s)", tc.r, got, tc.want, tc.why)
		}
	}
}

// A collection is how macOS ships Menlo and Courier; face 0 is the regular
// weight, which is the one a terminal draws body text with.
func TestParseFontCollection(t *testing.T) {
	const faceOffset = 16
	var ttc []byte
	ttc = append(ttc, 't', 't', 'c', 'f')
	ttc = appendU32(ttc, 0x00010000)
	ttc = appendU32(ttc, 1)
	ttc = appendU32(ttc, faceOffset)
	ttc = append(ttc, rebaseTables(fontWith(wrapCmap(handFormat4, 3, 1)), faceOffset)...)

	cov, err := ParseFont(ttc)
	if err != nil {
		t.Fatalf("parse collection: %v", err)
	}
	if !cov.Has('A') || cov.Has('Y') {
		t.Error("a collection's face 0 did not decode as the face itself does")
	}
}

// An OTTO container holds CFF outlines rather than TrueType ones. The outlines
// are not this parser's business; the cmap is in the same place.
func TestParseOpenTypeCFFContainer(t *testing.T) {
	font := fontWith(wrapCmap(handFormat4, 3, 1))
	font[0], font[1], font[2], font[3] = 'O', 'T', 'T', 'O'
	if _, err := ParseFont(font); err != nil {
		t.Fatalf("OTTO container rejected: %v", err)
	}
}

// The best subtable wins, and "best" means the one that actually parses: a
// font advertising a full-Unicode record pointing at a format nobody reads
// must fall through to the BMP record rather than reporting no repertoire.
func TestParseSkipsUnreadableSubtableForAReadableOne(t *testing.T) {
	// A format 6 subtable — a legal format this parser does not read.
	format6 := []byte{0x00, 0x06, 0x00, 0x0C, 0x00, 0x00, 0x00, 0x41, 0x00, 0x01, 0x00, 0x07}

	b := []byte{0x00, 0x00, 0x00, 0x02}
	b = appendU16(b, 3) // the preferred record...
	b = appendU16(b, 10)
	b = appendU32(b, 20)
	b = appendU16(b, 3) // ...and the BMP one
	b = appendU16(b, 1)
	b = appendU32(b, uint32(20+len(format6)))
	b = append(b, format6...)
	b = append(b, handFormat4...)

	cov, err := ParseFont(fontWith(b))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !cov.Has('A') {
		t.Error("did not fall through to the readable subtable")
	}
}

// A font file is data from outside this program. Every one of these must
// return an error and none of them may panic (invariant 6).
func TestParseFontRejectsMalformedInput(t *testing.T) {
	good := fontWith(wrapCmap(handFormat4, 3, 1))

	truncated := func(b []byte, n int) []byte { return append([]byte(nil), b[:n]...) }

	// nGroups declares more groups than the file could possibly hold — the
	// shape of the allocation-driving bug this project has already hit once.
	greedy12 := append([]byte(nil), handFormat12...)
	greedy12[12], greedy12[13], greedy12[14], greedy12[15] = 0x7F, 0xFF, 0xFF, 0xFF

	// segCountX2 is odd, so there is no whole number of segments.
	odd4 := append([]byte(nil), handFormat4...)
	odd4[7] = 0x07

	// A segment whose start is past its end.
	inverted4 := append([]byte(nil), handFormat4...)
	inverted4[24], inverted4[25] = 0x00, 0x99

	for name, data := range map[string][]byte{
		"empty":                nil,
		"three bytes":          {1, 2, 3},
		"not an sfnt":          []byte("#!/bin/sh\necho hello\n"),
		"header only":          truncated(good, 12),
		"table directory cut":  truncated(good, 20),
		"cmap body cut":        truncated(good, len(good)-8),
		"no cmap table":        buildSFNT(map[string][]byte{"name": buildNameTable("Nothing")}),
		"greedy format 12":     fontWith(wrapCmap(greedy12, 3, 10)),
		"odd segCountX2":       fontWith(wrapCmap(odd4, 3, 1)),
		"inverted segment":     fontWith(wrapCmap(inverted4, 3, 1)),
		"collection with none": {'t', 't', 'c', 'f', 0, 1, 0, 0, 0, 0, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			cov, err := ParseFont(data)
			if err == nil {
				t.Fatalf("parsed malformed input as %d codepoints", cov.Count())
			}
			if !cov.Empty() {
				t.Error("a failed parse returned a non-empty coverage")
			}
		})
	}
}

// Fuzzing a real font's bytes is the cheap way to find the read that is not
// bounds-checked. Nothing may panic; anything may fail.
func TestParseFontSurvivesCorruption(t *testing.T) {
	base := fontWith(wrapCmap(handFormat4, 3, 1))
	for i := 0; i < len(base); i++ {
		for _, b := range []byte{0x00, 0x01, 0x7F, 0xFF} {
			data := append([]byte(nil), base...)
			data[i] = b
			ParseFont(data) // must not panic
			FamilyOf(data)
		}
	}
	// And the same with the file cut at every length.
	for n := 0; n <= len(base); n++ {
		ParseFont(base[:n])
		FamilyOf(base[:n])
	}
}

func TestCoverageHasAndCount(t *testing.T) {
	var b coverageBuilder
	// Deliberately out of order and overlapping: build must sort and merge,
	// because Has does a binary search that would quietly lie otherwise.
	b.addRange(0x100, 0x10F)
	b.addRange(0x20, 0x2F)
	b.addRange(0x110, 0x11F)
	b.addRange(0x25, 0x35)
	cov := b.build()

	if got, want := len(cov.ranges), 2; got != want {
		t.Errorf("ranges = %d, want %d (0x20..0x35 and 0x100..0x11F)", got, want)
	}
	for _, tc := range []struct {
		r    rune
		want bool
	}{
		{0x1F, false}, {0x20, true}, {0x30, true}, {0x35, true}, {0x36, false},
		{0xFF, false}, {0x100, true}, {0x11F, true}, {0x120, false},
	} {
		if got := cov.Has(tc.r); got != tc.want {
			t.Errorf("Has(U+%04X) = %v, want %v", tc.r, got, tc.want)
		}
	}
	if got, want := cov.Count(), 0x16+0x20; got != want {
		t.Errorf("Count() = %d, want %d", got, want)
	}
	if (Coverage{}).Has('a') {
		t.Error("the zero Coverage answered yes")
	}
	if !(Coverage{}).Empty() {
		t.Error("the zero Coverage is not empty")
	}
}

func TestFamilyOfPrefersTypographicFamily(t *testing.T) {
	font := buildSFNT(map[string][]byte{
		"cmap": wrapCmap(handFormat4, 3, 1),
		"name": buildNameTable("Cascadia Code NF"),
	})
	got, ok := FamilyOf(font)
	if !ok || got != "Cascadia Code NF" {
		t.Errorf("FamilyOf = %q, %v; want %q", got, ok, "Cascadia Code NF")
	}
	if _, ok := FamilyOf(fontWith(wrapCmap(handFormat4, 3, 1))); ok {
		t.Error("a font with no name table reported a family")
	}
}

func TestDecodeNameStringEncodings(t *testing.T) {
	for _, tc := range []struct {
		name               string
		b                  []byte
		platform, encoding uint16
		want               string
		ok                 bool
	}{
		{"windows utf-16be", []byte{0, 'M', 0, 'o'}, 3, 1, "Mo", true},
		{"unicode utf-16be", []byte{0, 'M', 0, 'o'}, 0, 3, "Mo", true},
		{"mac roman ascii", []byte("Monaco"), 1, 0, "Monaco", true},
		{"mac roman high byte", []byte{'M', 0xA9}, 1, 0, "", false},
		{"odd utf-16 length", []byte{0, 'M', 0}, 3, 1, "", false},
		{"unknown platform", []byte("x"), 7, 0, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := decodeNameString(tc.b, tc.platform, tc.encoding)
			if got != tc.want || ok != tc.ok {
				t.Errorf("= %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}
