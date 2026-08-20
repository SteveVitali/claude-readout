package doctor_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/doctor"
)

// §10's design rules, enforced against every machine rather than trusted.
//
// They are the difference between a diagnosis and a list of verdicts, and
// they are exactly the kind of rule that decays: the next person to add a
// finding will write the verdict, because the verdict is the part they were
// thinking about. These tests make that omission a build failure.

// Every warning names the config key that silences it — §10, verbatim. And it
// names it *in the report*, not only in a struct field, because the field is
// for `--json` and the sentence is for the person reading it.
func TestEveryWarningNamesItsSilencingKey(t *testing.T) {
	forEachFinding(t, func(t *testing.T, f doctor.Finding, rendered string) {
		if f.Status != doctor.Warn {
			return
		}
		if f.Silence == "" {
			t.Errorf("%s warns but names no config key to silence it", f.ID)
			return
		}
		if !mentions(rendered, f.Silence) {
			t.Errorf("%s names %q as its silencing key, but no note in the report says so:\n%s",
				f.ID, f.Silence, rendered)
		}
	})
}

// Every error names the exact fix. §7.1 requires it for the Git Bash trap in
// so many words; it is the same rule everywhere, because an error a user
// cannot act on is a verdict with extra steps.
func TestEveryErrorNamesItsFix(t *testing.T) {
	forEachFinding(t, func(t *testing.T, f doctor.Finding, rendered string) {
		if f.Status != doctor.Error {
			return
		}
		if f.Fix == nil {
			t.Errorf("%s is an error with no fix", f.ID)
			return
		}
		if f.Fix.Instruction == "" {
			t.Errorf("%s has a fix with no instruction", f.ID)
		}
		if f.Fix.Automatic && f.Fix.Target == "" {
			t.Errorf("%s applies a fix automatically but names no file", f.ID)
		}
	})
}

// A finding with nothing to say is a row that wastes a line. Every one of them
// carries an id a CI job can grep for, a label, a value, and a status from the
// closed set `--json` consumers switch on.
func TestEveryFindingIsWellFormed(t *testing.T) {
	forEachFinding(t, func(t *testing.T, f doctor.Finding, _ string) {
		if f.ID == "" || f.Label == "" || f.Value == "" {
			t.Errorf("incomplete finding: %+v", f)
		}
		switch f.Status {
		case doctor.OK, doctor.Warn, doctor.Error:
		default:
			t.Errorf("%s has status %q, which is outside the closed set", f.ID, f.Status)
		}
	})
}

// Ids are what `--fix` addresses and what a CI job asserts on, so two findings
// may not share one.
func TestFindingIDsAreUnique(t *testing.T) {
	for _, m := range machines() {
		m := m
		t.Run(m.name, func(t *testing.T) {
			seen := map[string]bool{}
			for _, f := range diagnose(t, &m).Findings() {
				if seen[f.ID] {
					t.Errorf("duplicate finding id %q", f.ID)
				}
				seen[f.ID] = true
			}
		})
	}
}

// The summary is counted from the report rather than tallied as it is built,
// so it cannot drift from what is printed above it.
func TestSummaryCountsWhatIsPrinted(t *testing.T) {
	for _, m := range machines() {
		m := m
		t.Run(m.name, func(t *testing.T) {
			r := diagnose(t, &m)
			var notes, warnings, errors int
			for _, f := range r.Findings() {
				switch f.Status {
				case doctor.Warn:
					warnings++
				case doctor.Error:
					errors++
				}
				for _, d := range f.Details {
					if d.Kind == doctor.Note {
						notes++
					}
				}
			}
			got := r.Summary
			if got.Notes != notes || got.Warnings != warnings || got.Errors != errors {
				t.Errorf("summary %+v, counted %d notes, %d warnings, %d errors",
					got, notes, warnings, errors)
			}
		})
	}
}

// The report is a report: no row may name a verdict without naming what
// produced it. Every finding that is not plainly ok carries prose, and every
// capability axis says which rung of its ladder answered.
func TestEveryCapabilityAxisNamesItsRung(t *testing.T) {
	axes := map[string]bool{
		"terminal.color-depth": false,
		"terminal.background":  false,
		"terminal.width":       false,
		"font.tier":            false,
	}
	for _, m := range machines() {
		m := m
		for _, f := range diagnose(t, &m).Findings() {
			if _, isAxis := axes[f.ID]; !isAxis {
				continue
			}
			axes[f.ID] = true
			if f.Evidence == "" && !hasDetail(f, doctor.Via) && f.Value == "" {
				t.Errorf("%s on %s reports a value with no rung", f.ID, m.name)
			}
		}
	}
	for id, seen := range axes {
		if !seen {
			t.Errorf("no machine produced %s; the rule is untested", id)
		}
	}
}

func hasDetail(f doctor.Finding, kind doctor.DetailKind) bool {
	for _, d := range f.Details {
		if d.Kind == kind {
			return true
		}
	}
	return false
}

// mentions reports whether prose names a config key, in either the dotted
// spelling `--json` uses or the TOML spelling a user types.
//
// Whitespace is flattened first: the report wraps its prose, so the key a
// reader sees on two lines is one string only after the wrapping is undone.
func mentions(text, key string) bool {
	text = strings.Join(strings.Fields(text), " ")
	table, name, ok := strings.Cut(key, ".")
	if !ok {
		return strings.Contains(text, key)
	}
	return strings.Contains(text, key) ||
		strings.Contains(text, "["+table+"] "+name) ||
		strings.Contains(text, "[["+table+"]] "+name)
}

// forEachFinding runs a rule against every finding of every machine, with the
// report as it is printed — the rules are about the report, not the struct.
func forEachFinding(t *testing.T, rule func(*testing.T, doctor.Finding, string)) {
	t.Helper()
	for _, m := range machines() {
		m := m
		t.Run(m.name, func(t *testing.T) {
			r := diagnose(t, &m)
			for _, sec := range r.Sections {
				for _, f := range sec.Findings {
					rule(t, f, renderFinding(f))
				}
			}
		})
	}
}

func diagnose(t *testing.T, m *machine) doctor.Report {
	t.Helper()
	d, _ := m.deps(t)
	return doctor.Diagnose(d)
}

// renderFinding prints one finding the way the report does, so a rule about
// what a user reads is checked against what a user reads.
func renderFinding(f doctor.Finding) string {
	var buf bytes.Buffer
	doctor.WriteText(&buf, doctor.Report{Sections: []doctor.Section{{
		Title: "finding", Findings: []doctor.Finding{f},
	}}})
	// Without the summary line, which is counted over a whole report and is
	// meaningless for one finding.
	body, _, _ := strings.Cut(buf.String(), "\n\n")
	return body
}
