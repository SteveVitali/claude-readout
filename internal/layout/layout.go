// Package layout is the fitter: zones, groups, ranks, and the arithmetic that
// makes one line fit one terminal. Wrapping is the one unrecoverable visual
// failure, so the width budget is treated as inviolable (§5.1).
package layout

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/SteveVitali/claude-readout/internal/segment"
)

// Spacing. Whitespace groups; one divider separates zones (§13 rule 6).
const (
	// Tight is the gap within a group.
	Tight = 1
	// Gap is the gap between groups.
	Gap = 3
	// SafetyMargin is the columns held back from the terminal width so that a
	// line which measures exactly to the edge still cannot wrap (§6.4).
	SafetyMargin = 4
	// MinBudget is the floor below which dropping further stops helping.
	MinBudget = 40
)

// Zone is the one divider on the line, between identity/place and the numbers.
const Zone = "  " + segment.Pipe + "  "

// Budget is the printed width one line may occupy: the terminal width, less
// the host's padding, less a safety margin — and never below a floor, because
// a budget small enough to drop everything is not a budget, it is a bug.
func Budget(width, padding int) int {
	b := width - padding - SafetyMargin
	if b < MinBudget {
		return MinBudget
	}
	return b
}

// WidthOf is the printed width of a set of segments, including the spacing the
// renderer will insert between them. Measured from uncoloured text only
// (§13.1).
func WidthOf(kept []segment.Seg) int {
	total := 0
	for i, s := range kept {
		if i > 0 {
			total += utf8.RuneCountInString(separator(kept[i-1], s))
		}
		total += s.Cost()
	}
	return total
}

// Fit drops by descending rank until the line fits, then refills from what was
// dropped.
//
// The refill pass is not an optimisation flourish. A plain drop-loop leaves
// whole columns unused, because the last thing removed is usually far larger
// than the overflow that forced it; refill recovered 13 of 96 columns in the
// common case on the reference implementation.
func Fit(segs []segment.Seg, budget int) []segment.Seg {
	order := make(map[string]int, len(segs))
	for i, s := range segs {
		order[s.Key] = i
	}

	kept := append([]segment.Seg(nil), segs...)
	for WidthOf(kept) > budget {
		victim := -1
		for i, s := range kept {
			if s.Rank > 0 && (victim < 0 || s.Rank > kept[victim].Rank) {
				victim = i
			}
		}
		if victim < 0 {
			// Only load-bearing segments left. The line is as short as it is
			// allowed to get; showing a slightly over-budget line beats
			// showing no model and no context.
			break
		}
		kept = append(kept[:victim:victim], kept[victim+1:]...)
		kept = prune(kept)
	}

	live := keys(kept)
	var dropped []segment.Seg
	for _, s := range segs {
		if !live[s.Key] {
			dropped = append(dropped, s)
		}
	}
	// Cheapest sacrifice first: the segments we were most reluctant to drop
	// get the first chance to come back.
	sort.SliceStable(dropped, func(i, j int) bool { return dropped[i].Rank < dropped[j].Rank })

	for _, s := range dropped {
		if s.Dep != "" && !keys(kept)[s.Dep] {
			continue
		}
		trial := append(append([]segment.Seg(nil), kept...), s)
		sort.SliceStable(trial, func(i, j int) bool { return order[trial[i].Key] < order[trial[j].Key] })
		if WidthOf(trial) <= budget {
			kept = trial
		}
	}
	return kept
}

// prune removes segments whose dependency is gone. A reset countdown without
// its meter is a bare duration, which is exactly the ambiguity §13 rule 8
// exists to prevent.
func prune(kept []segment.Seg) []segment.Seg {
	live := keys(kept)
	out := make([]segment.Seg, 0, len(kept))
	for _, s := range kept {
		if s.Dep == "" || live[s.Dep] {
			out = append(out, s)
		}
	}
	return out
}

func keys(segs []segment.Seg) map[string]bool {
	m := make(map[string]bool, len(segs))
	for _, s := range segs {
		m[s.Key] = true
	}
	return m
}

// Join renders the kept segments with their spacing. This is the last stage:
// what it returns is what the terminal shows.
func Join(kept []segment.Seg) string {
	var b strings.Builder
	for i, s := range kept {
		if i > 0 {
			b.WriteString(separator(kept[i-1], s))
		}
		b.WriteString(s.Text)
	}
	return b.String()
}

func separator(prev, next segment.Seg) string {
	switch {
	case next.Zone != prev.Zone:
		return Zone
	case next.Group != prev.Group:
		return strings.Repeat(" ", Gap)
	}
	return strings.Repeat(" ", Tight)
}
