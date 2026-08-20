package caps

import (
	"errors"
	"sort"
	"unicode/utf16"
)

// §6.3's parser, and F2 — the second founding bug.
//
// iTerm was configured with Monaco. Monaco's entire block-drawing repertoire
// is U+2588 FULL BLOCK and U+2592 MEDIUM SHADE: no eighth-blocks, no U+2591
// LIGHT SHADE. A meter drawn from glyphs the font does not have is composed by
// the terminal from a *fallback* font at a different advance width, and the
// bar comes out jagged — the failure that produced §13 rule 2 ("one glyph per
// meter") and this file.
//
// The fix is to stop guessing. A font's `cmap` table is the authoritative
// answer to "do you draw this codepoint", it is a documented binary format,
// and reading it directly costs about two hundred lines and no dependency
// (invariant 11). Formats 4 (BMP) and 12 (full Unicode) are the two that
// matter: every font shipped this century uses one or both for its Unicode
// subtable.
//
// Everything here is bounds-checked and bounded. A font file is data from
// outside this program — the user points it at whatever their terminal is
// configured with — so a corrupt or hostile file must fail the parse, never
// the process (invariant 6), and must never let a declared count drive an
// allocation.

// ErrNoCmap is returned when a file is a font this parser can open but carries
// no Unicode character map in a format it reads.
var ErrNoCmap = errors.New("no cmap subtable in format 4 or 12")

// ErrNotAFont is returned when the bytes are not an sfnt container at all.
var ErrNotAFont = errors.New("not a TrueType/OpenType font")

// Coverage is a font's character map reduced to the one question this program
// asks of it: is this codepoint drawn by a real glyph?
//
// It is kept as sorted ranges rather than a set. A monospace font covers a few
// thousand codepoints in a few hundred runs; the ranges answer in a binary
// search, and the whole structure costs a few kilobytes instead of a map with
// an entry per character.
type Coverage struct {
	ranges []runeRange
}

type runeRange struct{ lo, hi rune }

// Has reports whether the font draws r.
func (c Coverage) Has(r rune) bool {
	i := sort.Search(len(c.ranges), func(i int) bool { return c.ranges[i].hi >= r })
	return i < len(c.ranges) && c.ranges[i].lo <= r
}

// HasAll reports whether the font draws every one of the codepoints.
func (c Coverage) HasAll(rs ...rune) bool {
	for _, r := range rs {
		if !c.Has(r) {
			return false
		}
	}
	return true
}

// Empty reports a coverage that answers no to everything, which is what an
// unparsed or unresolved font yields.
func (c Coverage) Empty() bool { return len(c.ranges) == 0 }

// Count is how many codepoints the font draws. It exists for `doctor`, which
// says which font it tested and how big its repertoire is.
func (c Coverage) Count() int {
	n := 0
	for _, r := range c.ranges {
		n += int(r.hi-r.lo) + 1
	}
	return n
}

// maxCmapWork bounds the codepoint enumeration a single subtable may cost.
// A well-formed BMP subtable visits at most 65 536 codepoints; the ceiling is
// generous enough never to reject a real font and small enough that a
// corrupted table with overlapping full-range segments fails the parse instead
// of spinning.
const maxCmapWork = 1 << 21

// ParseFont reads a TrueType/OpenType font — or the first face of a
// collection — and returns the codepoints it draws.
func ParseFont(data []byte) (Coverage, error) {
	f, err := openSFNT(data)
	if err != nil {
		return Coverage{}, err
	}
	return f.coverage()
}

// FamilyOf reads the font's own family name from its `name` table. It is what
// turns "the terminal is configured with Monaco" into "the file I read really
// is Monaco" — filename matching gets a candidate, this confirms it.
func FamilyOf(data []byte) (string, bool) {
	f, err := openSFNT(data)
	if err != nil {
		return "", false
	}
	return f.family()
}

// sfnt is one face: the byte slice plus its table directory.
type sfnt struct {
	data   []byte
	tables map[string]span
}

type span struct{ off, length int }

// ttcTag marks a font collection — several faces sharing one file, which is
// how macOS ships Menlo and Courier.
const ttcTag = 0x74746366 // 'ttcf'

func openSFNT(data []byte) (sfnt, error) {
	version, ok := u32(data, 0)
	if !ok {
		return sfnt{}, ErrNotAFont
	}
	off := 0
	if version == ttcTag {
		// A collection's faces are listed after the header. Face 0 is the
		// regular weight in every collection macOS ships, and the regular
		// weight is what a terminal draws its body text with, so it is the
		// face whose repertoire decides the tier.
		n, ok := u32(data, 8)
		if !ok || n == 0 {
			return sfnt{}, ErrNotAFont
		}
		first, ok := u32(data, 12)
		if !ok {
			return sfnt{}, ErrNotAFont
		}
		off = int(first)
		version, ok = u32(data, off)
		if !ok {
			return sfnt{}, ErrNotAFont
		}
	}
	switch version {
	case 0x00010000, // TrueType outlines
		0x4f54544f, // 'OTTO' — CFF outlines
		0x74727565: // 'true' — the older Apple spelling
	default:
		return sfnt{}, ErrNotAFont
	}

	numTables, ok := u16(data, off+4)
	if !ok {
		return sfnt{}, ErrNotAFont
	}
	f := sfnt{data: data, tables: make(map[string]span, numTables)}
	for i := 0; i < int(numTables); i++ {
		rec := off + 12 + i*16
		if rec+16 > len(data) {
			return sfnt{}, ErrNotAFont
		}
		tag := string(data[rec : rec+4])
		tOff, _ := u32(data, rec+8)
		tLen, _ := u32(data, rec+12)
		// A table that does not lie inside the file is a corrupt directory
		// entry, not a table: drop it rather than trusting its length.
		if int64(tOff)+int64(tLen) > int64(len(data)) {
			continue
		}
		f.tables[tag] = span{off: int(tOff), length: int(tLen)}
	}
	if len(f.tables) == 0 {
		return sfnt{}, ErrNotAFont
	}
	return f, nil
}

// table returns one table's bytes.
func (f sfnt) table(tag string) ([]byte, bool) {
	s, ok := f.tables[tag]
	if !ok {
		return nil, false
	}
	return f.data[s.off : s.off+s.length], true
}

// encodingScore ranks a cmap subtable's platform/encoding pair.
//
// Higher is better, and the ordering is the usual one: a full-repertoire
// Unicode subtable beats a BMP-only one, and a Unicode-platform subtable beats
// the Windows spelling of the same thing. A pair not listed here is either not
// Unicode (Macintosh script codes) or not a character map at all (encoding 5
// is the variation-sequence table, format 14), and is skipped.
func encodingScore(platform, encoding uint16) int {
	switch {
	case platform == 3 && encoding == 10: // Windows, UCS-4
		return 100
	case platform == 0 && encoding == 6: // Unicode 13.0+, full
		return 96
	case platform == 0 && encoding == 4: // Unicode 2.0+, full
		return 95
	case platform == 3 && encoding == 1: // Windows, BMP
		return 80
	case platform == 0 && encoding == 3: // Unicode 2.0+, BMP
		return 79
	case platform == 0 && (encoding == 0 || encoding == 1 || encoding == 2):
		return 60
	}
	return -1
}

// coverage picks the best Unicode subtable the file offers in a format this
// parser reads, and parses it.
func (f sfnt) coverage() (Coverage, error) {
	cmap, ok := f.table("cmap")
	if !ok {
		return Coverage{}, ErrNoCmap
	}
	numTables, ok := u16(cmap, 2)
	if !ok {
		return Coverage{}, ErrNoCmap
	}

	type candidate struct {
		score int
		off   int
	}
	var candidates []candidate
	for i := 0; i < int(numTables); i++ {
		rec := 4 + i*8
		platform, ok1 := u16(cmap, rec)
		encoding, ok2 := u16(cmap, rec+2)
		off, ok3 := u32(cmap, rec+4)
		if !ok1 || !ok2 || !ok3 {
			break
		}
		score := encodingScore(platform, encoding)
		if score < 0 || int64(off) >= int64(len(cmap)) {
			continue
		}
		candidates = append(candidates, candidate{score: score, off: int(off)})
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].score > candidates[j].score })

	// Best first, and the first one that yields a repertoire wins. Trying
	// rather than assuming matters: plenty of fonts advertise a (3,10) record
	// pointing at a subtable in a format nobody reads any more, with the real
	// map one record further down.
	for _, c := range candidates {
		format, ok := u16(cmap, c.off)
		if !ok {
			continue
		}
		var (
			cov Coverage
			err error
		)
		switch format {
		case 4:
			cov, err = parseCmapFormat4(cmap[c.off:])
		case 12:
			cov, err = parseCmapFormat12(cmap[c.off:])
		default:
			continue
		}
		if err == nil && !cov.Empty() {
			return cov, nil
		}
	}
	return Coverage{}, ErrNoCmap
}

// parseCmapFormat4 reads the segmented BMP mapping — the format every font in
// the last thirty years carries, Monaco included.
//
// The awkward part of format 4 is idRangeOffset: a non-zero value is a byte
// offset *from its own address* into a glyph-index array that follows the
// segment arrays. It has to be followed rather than skipped, because a segment
// that spans a gap in the font's repertoire maps the missing codepoints to
// glyph 0 through exactly that array — and glyph 0 is `.notdef`, the empty box.
// Treating a segment as wholly covered is how a parser reports that Monaco has
// eighth-blocks.
func parseCmapFormat4(t []byte) (Coverage, error) {
	length, ok := u16(t, 2)
	if ok && int(length) <= len(t) && length >= 14 {
		t = t[:length]
	}
	segCountX2, ok := u16(t, 6)
	if !ok || segCountX2 == 0 || segCountX2%2 != 0 {
		return Coverage{}, ErrNoCmap
	}
	segCount := int(segCountX2) / 2

	// The four parallel arrays, in the order format 4 lays them out. The
	// reservedPad between endCode and startCode is the +2.
	const endBase = 14
	startBase := endBase + int(segCountX2) + 2
	deltaBase := startBase + int(segCountX2)
	rangeBase := deltaBase + int(segCountX2)
	if rangeBase+int(segCountX2) > len(t) {
		return Coverage{}, ErrNoCmap
	}

	var b coverageBuilder
	work := 0
	for i := 0; i < segCount; i++ {
		end, ok1 := u16(t, endBase+i*2)
		start, ok2 := u16(t, startBase+i*2)
		delta, ok3 := u16(t, deltaBase+i*2)
		rangeOff, ok4 := u16(t, rangeBase+i*2)
		if !ok1 || !ok2 || !ok3 || !ok4 || start > end {
			return Coverage{}, ErrNoCmap
		}
		// The final segment is the mandatory 0xFFFF..0xFFFF sentinel.
		if start == 0xFFFF {
			continue
		}
		if work += int(end) - int(start) + 1; work > maxCmapWork {
			return Coverage{}, ErrNoCmap
		}

		if rangeOff == 0 {
			// A whole run mapped by one addition. The only codepoint in it
			// that is *not* drawn is the one the addition sends to glyph 0.
			hole := rune(uint16(0-delta) & 0xFFFF)
			if hole >= rune(start) && hole <= rune(end) {
				b.addRange(rune(start), hole-1)
				b.addRange(hole+1, rune(end))
			} else {
				b.addRange(rune(start), rune(end))
			}
			continue
		}
		// Follow the glyph-index array. The offset is relative to the address
		// of this segment's own idRangeOffset entry, which is why the base is
		// recomputed per segment rather than taken from the array's start.
		for c := int(start); c <= int(end); c++ {
			addr := rangeBase + i*2 + int(rangeOff) + (c-int(start))*2
			g, ok := u16(t, addr)
			if !ok || g == 0 {
				continue
			}
			b.add(rune(c))
		}
	}
	return b.build(), nil
}

// parseCmapFormat12 reads the segmented full-Unicode mapping, which is how a
// font declares anything above the BMP — the plane-15 private-use range a
// patched nerd font puts its later icons in, for instance.
func parseCmapFormat12(t []byte) (Coverage, error) {
	length, ok := u32(t, 4)
	if ok && int64(length) <= int64(len(t)) && length >= 16 {
		t = t[:length]
	}
	nGroups, ok := u32(t, 12)
	if !ok {
		return Coverage{}, ErrNoCmap
	}
	// The declared count may not drive the read: a corrupt header must fail
	// the parse, not size a loop. Every group is exactly 12 bytes, so the
	// file itself says how many there can be.
	if int64(nGroups) > int64((len(t)-16)/12) {
		return Coverage{}, ErrNoCmap
	}

	var b coverageBuilder
	for i := 0; i < int(nGroups); i++ {
		rec := 16 + i*12
		start, ok1 := u32(t, rec)
		end, ok2 := u32(t, rec+4)
		glyph, ok3 := u32(t, rec+8)
		if !ok1 || !ok2 || !ok3 || start > end || end > 0x10FFFF {
			return Coverage{}, ErrNoCmap
		}
		lo := rune(start)
		if glyph == 0 {
			// The run's first codepoint maps to .notdef; the rest are real.
			lo++
		}
		b.addRange(lo, rune(end))
	}
	return b.build(), nil
}

// coverageBuilder accumulates codepoints and coalesces them into runs.
type coverageBuilder struct {
	ranges []runeRange
}

func (b *coverageBuilder) add(r rune) { b.addRange(r, r) }

func (b *coverageBuilder) addRange(lo, hi rune) {
	if lo > hi || lo < 0 {
		return
	}
	if n := len(b.ranges); n > 0 && lo <= b.ranges[n-1].hi+1 && lo >= b.ranges[n-1].lo {
		// Contiguous with, or inside, the run being built.
		if hi > b.ranges[n-1].hi {
			b.ranges[n-1].hi = hi
		}
		return
	}
	b.ranges = append(b.ranges, runeRange{lo: lo, hi: hi})
}

// build sorts and merges. The subtable formats emit ascending runs already, so
// this is normally a no-op — but "normally" is not a guarantee a font file
// makes, and Has does a binary search that would quietly lie on unsorted input.
func (b *coverageBuilder) build() Coverage {
	if len(b.ranges) == 0 {
		return Coverage{}
	}
	sort.Slice(b.ranges, func(i, j int) bool { return b.ranges[i].lo < b.ranges[j].lo })
	out := b.ranges[:1]
	for _, r := range b.ranges[1:] {
		last := &out[len(out)-1]
		if r.lo <= last.hi+1 {
			if r.hi > last.hi {
				last.hi = r.hi
			}
			continue
		}
		out = append(out, r)
	}
	return Coverage{ranges: out}
}

// family reads the font's family name.
//
// nameID 16 is the "typographic family" — the name a font uses when its
// four-style family name would be misleading — and it is preferred when
// present. nameID 1 is the family every font has.
func (f sfnt) family() (string, bool) {
	name, ok := f.table("name")
	if !ok {
		return "", false
	}
	count, ok1 := u16(name, 2)
	storage, ok2 := u16(name, 4)
	if !ok1 || !ok2 {
		return "", false
	}

	best, bestScore := "", -1
	for i := 0; i < int(count); i++ {
		rec := 6 + i*12
		platform, ok1 := u16(name, rec)
		encoding, ok2 := u16(name, rec+2)
		nameID, ok3 := u16(name, rec+6)
		length, ok4 := u16(name, rec+8)
		offset, ok5 := u16(name, rec+10)
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
			break
		}
		if nameID != 1 && nameID != 16 {
			continue
		}
		start := int(storage) + int(offset)
		if start+int(length) > len(name) {
			continue
		}
		s, ok := decodeNameString(name[start:start+int(length)], platform, encoding)
		if !ok || s == "" {
			continue
		}
		// Typographic family first, then any family; a Windows-Unicode record
		// beats a Macintosh one because the latter is not always Latin.
		score := 0
		if nameID == 16 {
			score += 10
		}
		if platform == 3 || platform == 0 {
			score += 5
		}
		if score > bestScore {
			best, bestScore = s, score
		}
	}
	return best, bestScore >= 0
}

// decodeNameString turns a name record's bytes into a string. Unicode
// platforms store UTF-16BE; the Macintosh platform's Roman encoding is ASCII
// for every character a font family name uses in practice.
func decodeNameString(b []byte, platform, encoding uint16) (string, bool) {
	if platform == 1 && encoding == 0 {
		for _, c := range b {
			if c >= 0x80 {
				return "", false
			}
		}
		return string(b), true
	}
	if platform != 0 && platform != 3 {
		return "", false
	}
	if len(b)%2 != 0 {
		return "", false
	}
	units := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		units = append(units, uint16(b[i])<<8|uint16(b[i+1]))
	}
	return string(utf16.Decode(units)), true
}

// Bounds-checked big-endian reads. Every multi-byte field in an sfnt file is
// big-endian, and every one of them comes from outside this program.

func u16(b []byte, off int) (uint16, bool) {
	if off < 0 || off+2 > len(b) {
		return 0, false
	}
	return uint16(b[off])<<8 | uint16(b[off+1]), true
}

func u32(b []byte, off int) (uint32, bool) {
	if off < 0 || off+4 > len(b) {
		return 0, false
	}
	return uint32(b[off])<<24 | uint32(b[off+1])<<16 | uint32(b[off+2])<<8 | uint32(b[off+3]), true
}
