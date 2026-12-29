// Package textwidth measures text the way a terminal draws it: in columns.
//
// The budget the fitter treats as inviolable (§5.1) is a column count, so the
// arithmetic that fills it has to be one too. Counting runes is the same thing
// only for text whose characters are all one column wide, which is true of the
// reference's repertoire and of every character this program chooses itself
// (§6.3's tiers are drawn entirely from the narrow and ambiguous ranges) — and
// not true of the text it is handed. A directory named with CJK characters, a
// branch with an emoji in it, a `custom` segment printing either: each occupies
// two columns per character and would be counted as one, and the line would run
// past the edge and wrap. Wrapping is the one unrecoverable visual failure.
//
// The rule is Unicode Annex #11 as terminals implement it:
//
//   - East Asian Wide and Fullwidth: two columns.
//   - Combining marks, and the zero-width formatting characters: none. They
//     compose onto the character before them rather than advancing the cursor.
//   - Everything else, East Asian Ambiguous included: one column. Ambiguous is
//     ambiguous by definition — it is two columns in a legacy CJK font and one
//     everywhere else — and every character in it that this program prints
//     itself (U+2588, U+2592, U+25C6, U+2502, U+00B7, U+2026, U+2192, U+2212)
//     is drawn one column wide in the terminals §7.2 lists. Counting them as
//     one is both the common case and what keeps the frozen corpus arithmetic
//     unchanged.
//
// The table is written out here rather than pulled from golang.org/x/text
// because the dependency budget (§4) is closed and the render path stays
// dependency-light. It is checked against the standard library's own Unicode
// tables in the tests, so a Go release that moves a range moves this too.
package textwidth

import "unicode"

// Of is the number of columns a terminal advances to draw s.
func Of(s string) int {
	n := 0
	for _, r := range s {
		n += Rune(r)
	}
	return n
}

// Rune is the number of columns a terminal advances to draw r: 0, 1 or 2.
func Rune(r rune) int {
	switch {
	case r == 0:
		return 0
	case r < 0x7f:
		// The overwhelmingly common case, and the whole of the corpus.
		return 1
	case zeroWidth(r):
		return 0
	case wide(r):
		return 2
	}
	return 1
}

// zeroWidth is what composes onto the previous character instead of advancing
// the cursor: combining marks, and the format characters that join or separate
// without drawing. A control character has no defined width at all, but it
// never reaches here — text from outside the program has them folded to spaces
// at its boundary (schema.Printable), and this program prints none.
func zeroWidth(r rune) bool {
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
		return true
	}
	switch {
	case r >= 0x200b && r <= 0x200f: // zero-width space through the bidi marks
		return true
	case r >= 0xfe00 && r <= 0xfe0f: // variation selectors
		return true
	case r == 0xfeff: // zero-width no-break space
		return true
	case r >= 0xe0100 && r <= 0xe01ef: // variation selectors, supplement
		return true
	}
	return false
}

// wideRanges is East Asian Wide + Fullwidth, which is also where the emoji that
// terminals draw double-width live. Sorted; searched by halving.
var wideRanges = [...][2]rune{
	{0x1100, 0x115f},   // Hangul Jamo, initial consonants
	{0x231a, 0x231b},   // watch, hourglass — emoji presentation by default
	{0x2329, 0x232a},   // angle brackets
	{0x23e9, 0x23ec},   // playback symbols with emoji presentation
	{0x23f0, 0x23f0},   // alarm clock
	{0x23f3, 0x23f3},   // hourglass flowing
	{0x25fd, 0x25fe},   // small squares with emoji presentation
	{0x2614, 0x2615},   // umbrella, hot beverage
	{0x2648, 0x2653},   // zodiac
	{0x267f, 0x267f},   // wheelchair
	{0x2693, 0x2693},   // anchor
	{0x26a1, 0x26a1},   // high voltage
	{0x26aa, 0x26ab},   // circles with emoji presentation
	{0x26bd, 0x26be},   // football, baseball
	{0x26c4, 0x26c5},   // snowman, sun behind cloud
	{0x26ce, 0x26ce},   // ophiuchus
	{0x26d4, 0x26d4},   // no entry
	{0x26ea, 0x26ea},   // church
	{0x26f2, 0x26f3},   // fountain, golf
	{0x26f5, 0x26f5},   // sailboat
	{0x26fa, 0x26fa},   // tent
	{0x26fd, 0x26fd},   // fuel pump
	{0x2705, 0x2705},   // check mark button
	{0x270a, 0x270b},   // raised fist, raised hand
	{0x2728, 0x2728},   // sparkles
	{0x274c, 0x274c},   // cross mark
	{0x274e, 0x274e},   // cross mark button
	{0x2753, 0x2755},   // question and exclamation marks
	{0x2757, 0x2757},   // exclamation mark
	{0x2795, 0x2797},   // heavy plus, minus, division
	{0x27b0, 0x27b0},   // curly loop
	{0x27bf, 0x27bf},   // double curly loop
	{0x2b1b, 0x2b1c},   // large squares
	{0x2b50, 0x2b50},   // star
	{0x2b55, 0x2b55},   // hollow red circle
	{0x2e80, 0x303e},   // CJK radicals through CJK symbols (U+303F is narrow)
	{0x3041, 0x33ff},   // kana through CJK compatibility
	{0x3400, 0x4dbf},   // CJK extension A
	{0x4e00, 0x9fff},   // CJK unified ideographs
	{0xa000, 0xa4cf},   // Yi
	{0xa960, 0xa97f},   // Hangul Jamo extended-A
	{0xac00, 0xd7a3},   // Hangul syllables
	{0xf900, 0xfaff},   // CJK compatibility ideographs
	{0xfe10, 0xfe19},   // vertical forms
	{0xfe30, 0xfe6f},   // CJK compatibility forms, small form variants
	{0xff00, 0xff60},   // fullwidth forms
	{0xffe0, 0xffe6},   // fullwidth signs
	{0x16fe0, 0x16ff1}, // ideographic symbols, including the vertical tone marks
	{0x17000, 0x18aff}, // Tangut, Khitan
	{0x1b000, 0x1b16f}, // kana supplement and extended
	{0x1f004, 0x1f004}, // mahjong red dragon
	{0x1f0cf, 0x1f0cf}, // joker
	{0x1f18e, 0x1f18e}, // AB button
	{0x1f191, 0x1f19a}, // squared latin letters
	{0x1f200, 0x1f320}, // enclosed ideographic through emoji
	{0x1f32d, 0x1f335},
	{0x1f337, 0x1f37c},
	{0x1f37e, 0x1f393},
	{0x1f3a0, 0x1f3ca},
	{0x1f3cf, 0x1f3d3},
	{0x1f3e0, 0x1f3f0},
	{0x1f3f4, 0x1f3f4},
	{0x1f3f8, 0x1f43e},
	{0x1f440, 0x1f440},
	{0x1f442, 0x1f4fc},
	{0x1f4ff, 0x1f53d},
	{0x1f54b, 0x1f54e},
	{0x1f550, 0x1f567},
	{0x1f57a, 0x1f57a},
	{0x1f595, 0x1f596},
	{0x1f5a4, 0x1f5a4},
	{0x1f5fb, 0x1f64f},
	{0x1f680, 0x1f6c5},
	{0x1f6cc, 0x1f6cc},
	{0x1f6d0, 0x1f6d2},
	{0x1f6d5, 0x1f6d7},
	{0x1f6eb, 0x1f6ec},
	{0x1f6f4, 0x1f6fc},
	{0x1f7e0, 0x1f7eb},
	{0x1f90c, 0x1f93a},
	{0x1f93c, 0x1f945},
	{0x1f947, 0x1f9ff},
	{0x1fa70, 0x1faff},
	{0x20000, 0x2fffd}, // CJK extensions B onward
	{0x30000, 0x3fffd},
}

func wide(r rune) bool {
	lo, hi := 0, len(wideRanges)-1
	for lo <= hi {
		mid := (lo + hi) / 2
		switch {
		case r < wideRanges[mid][0]:
			hi = mid - 1
		case r > wideRanges[mid][1]:
			lo = mid + 1
		default:
			return true
		}
	}
	return false
}

// Truncate returns the longest prefix of s that fits in budget columns, and the
// columns it takes. It never splits a character, so the result can be narrower
// than the budget by one column where a two-column character did not fit.
func Truncate(s string, budget int) (string, int) {
	if budget <= 0 {
		return "", 0
	}
	n := 0
	for i, r := range s {
		w := Rune(r)
		if n+w > budget {
			return s[:i], n
		}
		n += w
	}
	return s, n
}

// Middle shortens s to at most budget columns by cutting out its middle and
// putting ellipsis there. A string that already fits comes back unchanged.
//
// The middle goes because either end can be the part that tells two names
// apart: "feature/login-form" and "feature/login-page" differ at the end,
// "fix/login" and "feat/login" at the start. The odd column goes to the head.
//
// Like Truncate it never splits a character, so the result can be a column
// narrower than the budget. A mark that composes onto a character that was cut
// goes with it, rather than composing onto the ellipsis.
func Middle(s string, budget int, ellipsis string) string {
	if Of(s) <= budget {
		return s
	}
	keep := budget - Of(ellipsis)
	if keep <= 0 {
		// No room for a name: the marker alone, or what fits of it.
		out, _ := Truncate(ellipsis, budget)
		return out
	}
	tail := keep / 2
	head, _ := Truncate(s, keep-tail)

	runes := []rune(s)
	start, n := len(runes), 0
	for start > 0 && n+Rune(runes[start-1]) <= tail {
		start--
		n += Rune(runes[start])
	}
	for start < len(runes) && Rune(runes[start]) == 0 {
		start++
	}
	return head + ellipsis + string(runes[start:])
}
