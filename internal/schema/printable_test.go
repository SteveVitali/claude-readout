package schema

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// The payload is the largest piece of text this program prints that it did not
// write. These are the shapes that break a one-line promise.
func TestPrintable(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"leaves ordinary text alone":  {"~/src/claude-readout", "~/src/claude-readout"},
		"leaves the glyphs alone":     {"◆ █▒ › —", "◆ █▒ › —"},
		"a newline becomes a space":   {"one\ntwo", "one two"},
		"a carriage return likewise":  {"one\rtwo", "one two"},
		"a tab likewise":              {"one\ttwo", "one two"},
		"DEL likewise":                {"one\x7ftwo", "one two"},
		"a C1 control likewise":       {"one\u0085two", "one two"},
		"an SGR sequence goes":        {"a\x1b[31mRED\x1b[0m", "aRED"},
		"an OSC sequence goes":        {"a\x1b]0;title\x07b", "ab"},
		"a bare escape goes":          {"a\x1bXb", "ab"},
		"an unterminated CSI goes":    {"a\x1b[31", "a"},
		"invalid UTF-8 folds":         {"a\xffb", "a b"},
		"an empty string stays empty": {"", ""},
	} {
		if got := Printable(tc.in); got != tc.want {
			t.Errorf("%s: Printable(%q) = %q, want %q", name, tc.in, got, tc.want)
		}
	}
}

// The two properties everything downstream depends on: what comes back can be
// printed on one line, and it is never wider than what went in — the fitter
// measured the input, so a sanitiser that grew the string would move the
// arithmetic out from under it.
func TestPrintableNeverWrapsAndNeverGrows(t *testing.T) {
	for _, in := range []string{
		"", "plain", "one\ntwo\nthree", "\x1b[38;2;255;0;0mpainted\x1b[0m",
		"\x00\x01\x02\x1f", "\r\n\r\n", "◆ ~/…/project main ›1", "\xff\xfe\xfd",
		strings.Repeat("a\nb\x1b[31m", 100),
	} {
		got := Printable(in)
		if strings.ContainsAny(got, "\n\r") {
			t.Errorf("Printable(%q) still contains a line break: %q", in, got)
		}
		if strings.ContainsRune(got, 0x1b) {
			t.Errorf("Printable(%q) still contains an escape: %q", in, got)
		}
		for _, r := range got {
			if isControl(r) {
				t.Errorf("Printable(%q) left U+%04X in %q", in, r, got)
			}
		}
		if utf8.RuneCountInString(got) > utf8.RuneCountInString(in) {
			t.Errorf("Printable(%q) grew from %d to %d columns",
				in, utf8.RuneCountInString(in), utf8.RuneCountInString(got))
		}
	}
}

// And the boundary is the decoder, not each of its callers: a field nobody
// thought about is cleaned because of where the cleaning happens.
func TestDecodeCleansEveryStringField(t *testing.T) {
	p, ok := Decode([]byte(`{
		"session_id": "a\nb",
		"cwd": "/tmp/two\nlines",
		"version": "1.0\u001b[31m",
		"model": {"id": "m\ru", "display_name": "Opus\n5"},
		"workspace": {"current_dir": "/tmp/two\nlines", "repo": {"name": "r\tepo"}},
		"pr": {"number": "12\n3"}
	}`))
	if !ok {
		t.Fatal("valid JSON did not decode")
	}
	for name, got := range map[string]string{
		"session_id":              p.SessionID,
		"cwd":                     p.Cwd,
		"version":                 p.Version,
		"model.id":                p.Model.ID,
		"model.display_name":      p.Model.DisplayName,
		"workspace.current_dir":   p.Workspace.CurrentDir,
		"workspace.repo.name":     p.Workspace.Repo.Name,
		"pr.number (scalar text)": p.PR.Number,
	} {
		if strings.ContainsAny(got, "\n\r\t\x1b") {
			t.Errorf("%s survived decoding as %q", name, got)
		}
		if got == "" {
			t.Errorf("%s was dropped entirely rather than cleaned", name)
		}
	}
}
