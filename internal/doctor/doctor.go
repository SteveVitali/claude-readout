// Package doctor is the diagnosis (§10): what this terminal can do, what
// Claude Code was told to run, what the configuration says, and what the line
// actually costs to draw — each with the evidence that produced it and the
// consequence of it being what it is.
//
// The design rule §10 states is the whole of this package's contract: *name
// the evidence and the consequence, never just a verdict*. "background dark"
// is a verdict. "background #14191E, luminance 0.10, via an OSC 11 query" is a
// diagnosis, and it is the one a user can argue with — which is the point,
// because every one of these axes is a guess that can be wrong, and the
// product's honesty is what makes the guessing acceptable (§7.2: honest
// degradation, loudly reported).
package doctor

import (
	"fmt"
	"sort"
)

// Status is a finding's verdict, and the closed set the `--json` consumer
// switches on.
type Status string

const (
	// OK is a fact with nothing to do about it. Most of a healthy report.
	OK Status = "ok"
	// Warn is something that still renders but was guessed, degraded or
	// pinned to a default. Every warning names the config key that silences
	// it — that is §10's rule and it is enforced by a test.
	Warn Status = "warn"
	// Error is something that will not work as intended. Every error names
	// the exact fix.
	Error Status = "error"
)

// DetailKind separates the two sub-lines §10's report uses: `via`, which names
// the rung that answered, and `note`, which is the consequence in prose. Notes
// are what the summary line counts.
type DetailKind string

const (
	Via  DetailKind = "via"
	Note DetailKind = "note"
)

// Detail is one indented sub-line under a finding.
type Detail struct {
	Kind DetailKind `json:"kind"`
	Text string     `json:"text"`
}

// Finding is one row of the report: D7's model.
//
// ID is stable across releases and across machines, because it is what a CI
// job greps for and what `--fix` addresses a remediation to. Everything else
// is prose about this machine.
type Finding struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Value string `json:"value"`
	// Evidence is the parenthesised proof on the right of the value —
	// "(COLORTERM=truecolor)". It is separate from Value so `--json` can carry
	// the measurement and the proof apart.
	Evidence string   `json:"evidence,omitempty"`
	Status   Status   `json:"status"`
	Details  []Detail `json:"details,omitempty"`
	// Silence is the config key that pins this axis, for a warning that came
	// from a detection default (§10: "every warning names the config key that
	// silences it").
	Silence string `json:"silence,omitempty"`
	// Fix is the remediation, when there is one. Fixes that this program will
	// not apply on its own account still appear here, with their exact edit.
	Fix *Fix `json:"fix,omitempty"`
}

// GlyphRow is the per-codepoint result §6.3 requires the report to print. It
// is not a Finding: a font that lacks the eighth-blocks is not a fault, it is
// the reason a tier is unavailable, and counting four of those as warnings
// would bury the one line that actually needs attention.
type GlyphRow struct {
	// Label is the codepoint and its name — "U+2588 FULL BLOCK", or a range
	// when a run of codepoints shares a verdict.
	Label   string `json:"label"`
	Present bool   `json:"present"`
	// Consequence is what this program does differently because of it.
	Consequence string `json:"consequence,omitempty"`
}

// Section is one heading of §10's report.
type Section struct {
	Title string `json:"title"`
	// Detail is the rest of the heading line — the Font section names the
	// font it measured there rather than in a row.
	Detail   string     `json:"detail,omitempty"`
	Glyphs   []GlyphRow `json:"glyphs,omitempty"`
	Findings []Finding  `json:"findings"`
}

// Report is the whole diagnosis.
type Report struct {
	Sections []Section `json:"sections"`
	Summary  Summary   `json:"summary"`
}

// Summary is §10's last line, counted rather than asserted.
type Summary struct {
	Notes    int `json:"notes"`
	Warnings int `json:"warnings"`
	Errors   int `json:"errors"`
}

// Summarise counts the report. Notes are sub-lines, warnings and errors are
// findings — which is what §10's example line reports.
//
// It is exported because `init` prints its own findings through this model and
// then appends the diagnosis to them (D7); a report assembled from two places
// still has to count as one.
func (r *Report) Summarise() {
	var s Summary
	for _, sec := range r.Sections {
		for _, f := range sec.Findings {
			switch f.Status {
			case Warn:
				s.Warnings++
			case Error:
				s.Errors++
			}
			for _, d := range f.Details {
				if d.Kind == Note {
					s.Notes++
				}
			}
		}
	}
	r.Summary = s
}

// Findings flattens the report in report order, which is the order a fix is
// applied in and the order a test walks.
func (r Report) Findings() []Finding {
	var out []Finding
	for _, sec := range r.Sections {
		out = append(out, sec.Findings...)
	}
	return out
}

// Fixes are the remediations this report carries, in report order.
func (r Report) Fixes() []*Fix {
	var out []*Fix
	for _, f := range r.Findings() {
		if f.Fix != nil {
			out = append(out, f.Fix)
		}
	}
	return out
}

// withValue and withEvidence are the two halves of a row: the measurement and
// the proof of it. They are separate because §10's rule is that a report names
// the evidence, and a field that is easy to leave empty is a field someone
// will leave empty.
func (f Finding) withValue(format string, args ...any) Finding {
	f.Value = fmt.Sprintf(format, args...)
	return f
}

func (f Finding) withEvidence(format string, args ...any) Finding {
	f.Evidence = fmt.Sprintf(format, args...)
	return f
}

// note and via attach a sub-line to a finding.
func (f Finding) note(format string, args ...any) Finding {
	return f.detail(Note, format, args...)
}

func (f Finding) via(format string, args ...any) Finding {
	return f.detail(Via, format, args...)
}

func (f Finding) detail(kind DetailKind, format string, args ...any) Finding {
	f.Details = append(append([]Detail(nil), f.Details...), Detail{Kind: kind, Text: fmt.Sprintf(format, args...)})
	return f
}

// warn marks a finding as a warning and names the config key that pins it.
// The two are one call because a warning without its key is exactly what §10
// forbids, and separating them would let one be written without the other.
func (f Finding) warn(silence, format string, args ...any) Finding {
	f.Status, f.Silence = Warn, silence
	return f.note(format, args...)
}

// fail marks a finding as an error and attaches the fix that resolves it.
func (f Finding) fail(fix *Fix) Finding {
	f.Status, f.Fix = Error, fix
	return f.note("%s", fix.Instruction)
}

// ids reports every finding id, for the test that they are unique.
func (r Report) ids() []string {
	var out []string
	for _, f := range r.Findings() {
		out = append(out, f.ID)
	}
	sort.Strings(out)
	return out
}
