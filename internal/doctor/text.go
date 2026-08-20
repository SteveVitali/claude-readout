package doctor

import (
	"fmt"
	"io"
	"strings"

	"github.com/SteveVitali/claude-readout/internal/textwidth"
)

// §10's report is a fixed set of columns, and they are load-bearing rather
// than decorative: the label says what was measured, the value says what came
// out, the evidence sits against the right margin so a column of proofs can be
// read down, and the verdict is last so a whole report can be scanned for the
// word "warn" without reading any of it.
const (
	indent      = 2
	labelWidth  = 21
	valueWidth  = 42
	detailLabel = 19
	// lineWidth is where prose wraps. It is 78 rather than 80 so that a report
	// pasted into an issue, a diff or a terminal two columns narrower than
	// standard still reads as it was written.
	lineWidth = 78
	// glyphLabelWidth and glyphMarkWidth are the Font section's own columns.
	// It has three of them rather than four: a codepoint has no evidence
	// beyond its own presence.
	glyphLabelWidth = 25
	glyphMarkWidth  = 11
)

// WriteText renders the report as §10 prints it.
func WriteText(w io.Writer, r Report) {
	for i, sec := range r.Sections {
		if i > 0 {
			fmt.Fprintln(w)
		}
		writeSection(w, sec)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, r.Summary.String())
}

func writeSection(w io.Writer, sec Section) {
	heading := sec.Title
	if sec.Detail != "" {
		heading += "  " + sec.Detail
	}
	fmt.Fprintln(w, heading)
	for _, g := range sec.Glyphs {
		writeGlyph(w, g)
	}
	for _, f := range sec.Findings {
		writeFinding(w, f)
	}
}

func writeFinding(w io.Writer, f Finding) {
	fmt.Fprintln(w, strings.TrimRight(
		pad("", indent)+pad(f.Label, labelWidth)+
			padCell(valueColumn(f), valueWidth)+" "+string(f.Status), " "))
	for _, d := range f.Details {
		writeDetail(w, string(d.Kind), d.Text)
	}
	if f.Fix != nil && f.Fix.Outcome != "" {
		writeDetail(w, "fix", f.Fix.Outcome)
	}
}

// valueColumn is the value with its evidence pushed to the right margin of the
// column, which is what lines the proofs up under each other.
func valueColumn(f Finding) string {
	if f.Evidence == "" {
		return f.Value
	}
	evidence := "(" + f.Evidence + ")"
	gap := valueWidth - width(f.Value) - width(evidence)
	if gap < 1 {
		gap = 1
	}
	return f.Value + pad("", gap) + evidence
}

func writeGlyph(w io.Writer, g GlyphRow) {
	mark := "present"
	if !g.Present {
		mark = "MISSING"
	}
	fmt.Fprintln(w, strings.TrimRight(
		pad("", indent)+pad(g.Label, glyphLabelWidth)+pad(mark, glyphMarkWidth)+
			glyphVerdict(g), " "))
}

func glyphVerdict(g GlyphRow) string {
	if g.Present {
		return string(OK)
	}
	return g.Consequence
}

// writeDetail prints a sub-line, wrapped and hung under the value column so
// that prose does not run back under the labels.
func writeDetail(w io.Writer, label, text string) {
	prefix := pad("", indent*2) + pad(label, detailLabel)
	hang := pad("", width(prefix))
	for i, line := range wrap(text, lineWidth-width(prefix)) {
		if i == 0 {
			fmt.Fprintln(w, prefix+line)
			continue
		}
		fmt.Fprintln(w, hang+line)
	}
}

// wrap breaks prose at whitespace. Long words are not broken: a path or a
// command is worth more intact than the right margin is.
func wrap(text string, max int) []string {
	if max < 20 {
		max = 20
	}
	var lines []string
	var line string
	for _, word := range strings.Fields(text) {
		switch {
		case line == "":
			line = word
		case width(line)+1+width(word) <= max:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

// pad fills a column, and keeps two fields two fields when the content is
// wider than the column it was given: a label that overflows pushes the rest
// of the row right rather than colliding with it.
func pad(s string, cols int) string {
	if n := width(s); n < cols {
		return s + strings.Repeat(" ", cols-n)
	}
	return s + " "
}

// padCell is the same for a column whose caller writes the separator itself.
// The value column does, because the verdict after it is what a whole report
// is scanned for and it must start at the same place on every row that fits.
func padCell(s string, cols int) string {
	if n := width(s); n < cols {
		return s + strings.Repeat(" ", cols-n)
	}
	return s
}

// width is printed width, counted in runes rather than bytes: the glyphs in
// this report are three bytes each and the columns are columns (§13.1).
func width(s string) int { return textwidth.Of(s) }

// cacheNote is the consequence of §6.1 rung 2 and §6.3 being split across two
// processes. `doctor` and `init` have a terminal and can measure; `render` has
// none and reads what they left. The name it reads under is derived from
// TERM_PROGRAM and TERM — in *its* environment, which Claude Code supplies,
// not in this command's. Normally they are the same environment and this is
// invisible. When they are not, the lookup misses, the ladder falls through to
// the rungs below, and nothing says so: the line is simply plainer than the
// report promised.
//
// So the report names the key. It is the evidence behind "cached", and it is
// what makes a miss diagnosable instead of mysterious (§10).
func cacheNote(key, pin string) string {
	return fmt.Sprintf("Filed under %q — a name built from TERM_PROGRAM and TERM. "+
		"`render` looks it up in the environment Claude Code gives it, so a different "+
		"terminal (or one that reports itself differently) is a different key and falls "+
		"through to the rungs below rather than failing. Pin %s to skip the lookup.",
		key, pin)
}

// String is §10's last line. The counts are plural-aware because a report that
// says "1 warnings" reads as a program that was not finished.
func (s Summary) String() string {
	return fmt.Sprintf("%s, %s, %s.",
		plural(s.Notes, "note"), plural(s.Warnings, "warning"), plural(s.Errors, "error"))
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}
