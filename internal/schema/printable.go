package schema

import (
	"strings"
	"unicode/utf8"
)

// Printable makes a string that arrived from outside this program safe to put
// on a line whose width is measured in columns and whose one hard promise is
// that it never wraps (§5.1, §13.9).
//
// Two things in a string can break that promise, and neither is exotic. A
// newline ends the line early — and a directory name on Unix is allowed to
// contain one, so `workspace.current_dir` can carry it in without anybody
// being clever. An escape sequence is worse: it is colour the fitter never
// counted, in a stage that is not the painter (§5.2), and it survives
// `NO_COLOR` because the painter is not what emitted it.
//
// So: escape sequences are removed, and every remaining control character —
// C0, DEL, C1, and the replacement rune left behind by invalid UTF-8 — folds
// to a space. A space is one column wide, which is what the fitter already
// counted, so folding rather than dropping keeps the arithmetic honest as well
// as the line intact.
//
// This is the same treatment `custom` segment output gets, and for the same
// reason: it is the other place where text this program did not write reaches
// the line.
func Printable(s string) string {
	s = stripEscapes(s)
	if !strings.ContainsFunc(s, isControl) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if isControl(r) {
			r = ' '
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isControl(r rune) bool {
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == utf8.RuneError
}

// stripEscapes removes ANSI escape sequences. Nothing outside the painter may
// paint: colour added behind the fitter's back is width it never counted, and
// it is not something `NO_COLOR` can switch off.
func stripEscapes(s string) string {
	if !strings.ContainsRune(s, 0x1b) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			b.WriteByte(s[i])
			i++
			continue
		}
		i++
		if i < len(s) && (s[i] == '[' || s[i] == ']') {
			// CSI and OSC: run to the first terminator.
			opener := s[i]
			i++
			for i < len(s) {
				c := s[i]
				i++
				if opener == '[' && c >= 0x40 && c <= 0x7e {
					break
				}
				if opener == ']' && (c == 0x07 || c == 0x1b) {
					break
				}
			}
			continue
		}
		// A bare escape, or a two-character sequence: drop the next byte too.
		if i < len(s) {
			i++
		}
	}
	return b.String()
}
