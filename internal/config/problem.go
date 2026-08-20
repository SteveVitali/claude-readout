package config

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Severity separates "this file says something this build cannot do" from
// "this file says something this build does not recognise".
//
// The distinction is load-bearing for back-compat: a config written for a
// later version will name keys this binary has never heard of, and refusing to
// run would make every upgrade a two-step. Unknown keys are warnings; values
// this build cannot honour are errors.
type Severity string

const (
	Error   Severity = "error"
	Warning Severity = "warning"
)

// Problem is one thing wrong with a config, located precisely enough to fix.
type Problem struct {
	// Source is the file the problem came from, or "environment" / "flags".
	Source   string
	Key      string
	Message  string
	Severity Severity
}

func (p Problem) String() string {
	var b strings.Builder
	b.WriteString(string(p.Severity))
	b.WriteString(": ")
	if p.Source != "" {
		b.WriteString(p.Source)
		b.WriteString(": ")
	}
	if p.Key != "" {
		b.WriteString(p.Key)
		b.WriteString(": ")
	}
	b.WriteString(p.Message)
	return b.String()
}

// Problems is the collected set, in the order they were found.
type Problems []Problem

// HasErrors reports whether anything in the set would change what renders.
func (ps Problems) HasErrors() bool {
	for _, p := range ps {
		if p.Severity == Error {
			return true
		}
	}
	return false
}

func (ps *Problems) add(source, key, format string, args ...any) {
	*ps = append(*ps, Problem{Source: source, Key: key,
		Message: fmt.Sprintf(format, args...), Severity: Error})
}

func (ps *Problems) warn(source, key, format string, args ...any) {
	*ps = append(*ps, Problem{Source: source, Key: key,
		Message: fmt.Sprintf(format, args...), Severity: Warning})
}

// oneOf renders a closed set the way an error message should: sorted, quoted,
// comma-separated.
func oneOf[T ~string](vals []T) string {
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		out = append(out, strconv.Quote(string(v)))
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}
