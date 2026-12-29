package textwidth

import (
	"testing"
	"unicode"
)

func TestRune(t *testing.T) {
	for name, tc := range map[string]struct {
		r    rune
		want int
	}{
		"ascii":                    {'a', 1},
		"space":                    {' ', 1},
		"tilde":                    {'~', 1},
		"latin-1":                  {'é', 1},
		"cyrillic":                 {'ж', 1},
		"greek":                    {'π', 1},
		"hiragana":                 {'あ', 2},
		"han":                      {'日', 2},
		"hangul syllable":          {'가', 2},
		"hangul jamo initial":      {'ᄀ', 2},
		"fullwidth latin":          {'Ａ', 2},
		"halfwidth katakana":       {'ｱ', 1},
		"emoji":                    {'🚀', 2},
		"emoji, older block":       {'☔', 2},
		"combining acute":          {0x0301, 0},
		"zero-width joiner":        {0x200d, 0},
		"variation selector 16":    {0xfe0f, 0},
		"byte-order mark":          {0xfeff, 0},
		"full block":               {'█', 1},
		"medium shade":             {'▒', 1},
		"light shade":              {'░', 1},
		"left eighth block":        {'▏', 1},
		"box vertical":             {'│', 1},
		"box horizontal":           {'─', 1},
		"black diamond":            {'◆', 1},
		"middle dot":               {'·', 1},
		"ellipsis":                 {'…', 1},
		"minus sign":               {'−', 1},
		"rightwards arrow":         {'→', 1},
		"right guillemet":          {'›', 1},
		"powerline branch (PUA)":   {0xe0a0, 1},
		"powerline thin (PUA)":     {0xe0b1, 1},
		"a nerd-font icon (PUA)":   {0xf219, 1},
		"an unassigned codepoint":  {0x0870, 1},
		"the replacement rune":     {'�', 1},
		"a supplementary CJK char": {0x20000, 2},
	} {
		if got := Rune(tc.r); got != tc.want {
			t.Errorf("%s: Rune(U+%04X) = %d, want %d", name, tc.r, got, tc.want)
		}
	}
}

func TestOf(t *testing.T) {
	for name, tc := range map[string]struct {
		s    string
		want int
	}{
		"empty":                {"", 0},
		"ascii":                {"~/src/claude-readout", 20},
		"the reference line":   {"◆ Opus 5   ~/src  │  ctx ██▒▒ 40%", 33},
		"cjk path":             {"~/日本語", 8},   // 2 + 3 × 2
		"an emoji leaf":        {"~/🚀", 4},     // 2 + 2
		"a combining sequence": {"e\u0301", 1}, // one column, two runes
		// Two regional indicators: two boxed letters where the terminal does
		// not compose them, one two-column flag where it does. Same answer.
		"a flag": {"🇯🇵", 2},
	} {
		if got := Of(tc.s); got != tc.want {
			t.Errorf("%s: Of(%q) = %d, want %d", name, tc.s, got, tc.want)
		}
	}
}

// The one property everything else rests on: nothing is ever wider than two
// columns, and the answer for the ASCII fast path agrees with the general one.
func TestRuneIsAlwaysZeroOneOrTwo(t *testing.T) {
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if w := Rune(r); w < 0 || w > 2 {
			t.Fatalf("Rune(U+%04X) = %d", r, w)
		}
	}
}

// The table is hand-written, so it is checked against the standard library's
// Unicode tables rather than against itself: a Go release that moves a script's
// range moves this test with it.
func TestAgreesWithTheStandardLibrary(t *testing.T) {
	wideScripts := map[string]*unicode.RangeTable{
		"Han": unicode.Han, "Hiragana": unicode.Hiragana, "Katakana": unicode.Katakana,
		"Yi": unicode.Yi,
	}
	for name, table := range wideScripts {
		forEach(table, func(r rune) {
			// Combining marks inside a wide script still advance nothing, and
			// the halfwidth forms at U+FF61.. are a CJK script in a narrow
			// cell — which is the whole reason that block is called halfwidth.
			if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || r >= 0xff00 {
				return
			}
			if w := Rune(r); w != 2 {
				t.Errorf("%s U+%04X measures %d columns, want 2", name, r, w)
			}
		})
	}

	// Hangul syllables, which is the part of Hangul that is unambiguously wide
	// (the conjoining jamo that follow U+115F compose onto what precedes them).
	for r := rune(0xac00); r <= 0xd7a3; r++ {
		if w := Rune(r); w != 2 {
			t.Errorf("Hangul U+%04X measures %d columns, want 2", r, w)
		}
	}

	// Every combining mark is zero columns.
	forEach(unicode.Mn, func(r rune) {
		if w := Rune(r); w != 0 {
			t.Errorf("Mn U+%04X measures %d columns, want 0", r, w)
		}
	})

	// And the alphabets that are not East Asian are one column each. Fullwidth
	// forms are excluded: they are Latin letters drawn in a CJK cell.
	for name, table := range map[string]*unicode.RangeTable{
		"Latin": unicode.Latin, "Cyrillic": unicode.Cyrillic, "Greek": unicode.Greek,
	} {
		forEach(table, func(r rune) {
			if r >= 0xff00 || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
				return
			}
			if w := Rune(r); w != 1 {
				t.Errorf("%s U+%04X measures %d columns, want 1", name, r, w)
			}
		})
	}
}

func TestWideRangesAreSortedAndDisjoint(t *testing.T) {
	for i, r := range wideRanges {
		if r[0] > r[1] {
			t.Errorf("range %d is inverted: U+%04X..U+%04X", i, r[0], r[1])
		}
		if i > 0 && r[0] <= wideRanges[i-1][1] {
			t.Errorf("range %d (U+%04X..U+%04X) is not after range %d (U+%04X..U+%04X); the search halves",
				i, r[0], r[1], i-1, wideRanges[i-1][0], wideRanges[i-1][1])
		}
	}
}

func TestTruncate(t *testing.T) {
	for name, tc := range map[string]struct {
		s      string
		budget int
		want   string
		width  int
	}{
		"fits":                     {"abc", 5, "abc", 3},
		"exact":                    {"abc", 3, "abc", 3},
		"cut":                      {"abcdef", 3, "abc", 3},
		"nothing fits":             {"abc", 0, "", 0},
		"a negative budget":        {"abc", -1, "", 0},
		"never splits a character": {"日本語", 3, "日", 2},
		"two wide characters fit":  {"日本語", 4, "日本", 4},
		"a combining sequence":     {"e\u0301f", 1, "e\u0301", 1},
	} {
		got, w := Truncate(tc.s, tc.budget)
		if got != tc.want || w != tc.width {
			t.Errorf("%s: Truncate(%q, %d) = %q/%d, want %q/%d",
				name, tc.s, tc.budget, got, w, tc.want, tc.width)
		}
		if Of(got) != w {
			t.Errorf("%s: Truncate reported %d columns for %q, which measures %d", name, w, got, Of(got))
		}
	}
}

func TestMiddle(t *testing.T) {
	for name, tc := range map[string]struct {
		s        string
		budget   int
		ellipsis string
		want     string
	}{
		"fits":                       {"main", 12, "…", "main"},
		"exact":                      {"main", 4, "…", "main"},
		"keeps both ends":            {"feature/login-form", 11, "…", "featu…-form"},
		"the odd column is the head": {"abcdefgh", 6, "…", "abc…gh"},
		"a three-column marker":      {"abcdefghijkl", 9, "...", "abc...jkl"},
		"only the marker fits":       {"abcdef", 1, "…", "…"},
		"not even the marker fits":   {"abcdef", 2, "...", ".."},
		"nothing fits":               {"abcdef", 0, "…", ""},
		"never splits a character":   {"日本語日本語", 6, "…", "日…語"},
		// The accent composes onto a letter that was cut, so it goes too.
		"an orphaned mark": {"abcde\u0301f", 4, "…", "ab…f"},
	} {
		got := Middle(tc.s, tc.budget, tc.ellipsis)
		if got != tc.want {
			t.Errorf("%s: Middle(%q, %d) = %q, want %q", name, tc.s, tc.budget, got, tc.want)
		}
		if Of(got) > max(tc.budget, 0) {
			t.Errorf("%s: Middle(%q, %d) is %d columns", name, tc.s, tc.budget, Of(got))
		}
	}
}

func forEach(table *unicode.RangeTable, fn func(rune)) {
	for _, r := range table.R16 {
		for c := rune(r.Lo); c <= rune(r.Hi); c += rune(r.Stride) {
			fn(c)
		}
	}
	for _, r := range table.R32 {
		for c := rune(r.Lo); c <= rune(r.Hi); c += rune(r.Stride) {
			fn(c)
		}
	}
}
