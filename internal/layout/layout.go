// Package layout is the fitter: zones, groups, ranks, and the arithmetic that
// makes one line fit one terminal. Wrapping is the one unrecoverable visual
// failure, so the width budget is treated as inviolable (§5.1).
package layout

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/segment"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
)

// Spacing. Whitespace groups; one divider separates zones (§13 rule 6).
const (
	// Tight is the gap within a group.
	Tight = 1
	// Gap is the gap between groups.
	Gap = 3
	// SafetyMargin is the columns held back from the terminal width (§6.4).
	// They are Claude Code's own: it indents the line by two and keeps two on
	// the right, and cuts a longer line short with an ellipsis.
	SafetyMargin = 4
	// MinBudget is the floor below which dropping whole segments stops helping.
	MinBudget = 40
	// MinShrinkBudget is the same floor for a line that can shrink. It is the
	// room a model, its effort and nothing else need, so the promise that
	// effort is never hidden holds at every budget there is.
	MinShrinkBudget = 20
)

// Overflow is `[layout] overflow`: what gives when the line does not fit.
type Overflow string

const (
	// Shrink shortens bars and names as well as dropping segments, one step at
	// a time, in one order (§13.1). The default.
	Shrink Overflow = "shrink"
	// Drop keeps or drops whole segments and never changes one: v0.1's fitter.
	Drop Overflow = "drop"
)

// Overflows is the set an `overflow` value is validated against.
func Overflows() []Overflow { return []Overflow{Shrink, Drop} }

// Options are the [layout] knobs (§8) plus the glyph tier, which the fitter
// needs for the two characters it draws itself. The zero value is not
// meaningful for the knobs — use Defaults(); the config layer always supplies a
// fully-resolved value — but the zero Tier is, and is `unicode`.
type Options struct {
	// ZoneDivider draws "  │  " between the identity zone and the numbers. With
	// it off the zones are still separated, by the same gap that separates two
	// groups: the boundary is a real one whether or not it is decorated.
	ZoneDivider bool
	// Overflow is what gives when the line does not fit.
	Overflow Overflow
	// Tier selects the characters the divider and the truncation marker are
	// drawn from (§6.3, D6). The fitter is the one stage outside internal/
	// segment that prints a glyph of its own, so it needs the same measured
	// answer the segments get.
	Tier caps.Tier
}

// Defaults are §8's [layout] defaults.
func Defaults() Options { return Options{ZoneDivider: true, Overflow: Shrink} }

// Zone is the one divider on the line, between identity/place and the numbers.
func Zone(o Options) string { return "  " + segment.GlyphsFor(o.Tier).Divider + "  " }

// Budget is the printed width one line may occupy: the terminal width, less
// the host's padding, less a safety margin — and never below a floor, because
// a budget small enough to drop everything is not a budget, it is a bug.
//
// The padding comes off twice because the host puts it on both sides. Taking it
// off once leaves a full line `padding` columns too long, and Claude Code cuts
// the end off it.
func Budget(width, padding int, o Options) int {
	floor := MinBudget
	if o.Overflow == Shrink {
		floor = MinShrinkBudget
	}
	return max(width-2*padding-SafetyMargin, floor)
}

// WidthOf is the printed width of a set of segments, including the spacing the
// renderer will insert between them. Measured from uncoloured text only
// (§13.1).
func WidthOf(kept []segment.Seg, o Options) int {
	total := 0
	for i, s := range kept {
		if i > 0 {
			total += textwidth.Of(separator(kept[i-1], s, o))
		}
		total += s.Cost()
	}
	return total
}

// Fit makes the line fit the budget, by whichever rule [layout] overflow names.
func Fit(segs []segment.Seg, budget int, o Options) []segment.Seg {
	if o.Overflow == Shrink {
		return shrink(segs, budget, o)
	}
	return drop(segs, budget, o)
}

// drop drops by descending rank until the line fits, then refills from what
// was dropped. It is v0.1's fitter, and what the frozen corpus was made with.
//
// The refill pass is not an optimisation flourish. A plain drop-loop leaves
// whole columns unused, because the last thing removed is usually far larger
// than the overflow that forced it; refill recovered 13 of 96 columns in the
// common case on the reference implementation.
func drop(segs []segment.Seg, budget int, o Options) []segment.Seg {
	order := make(map[string]int, len(segs))
	for i, s := range segs {
		order[s.Key] = i
	}

	kept := append([]segment.Seg(nil), segs...)
	for WidthOf(kept, o) > budget {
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
		if WidthOf(trial, o) <= budget {
			kept = trial
		}
	}
	return clampToBudget(kept, budget, o)
}

// clampToBudget is the last resort, and the reason "never wrap" is a promise
// rather than an aspiration.
//
// The drop loop above stops when only load-bearing segments remain, on the
// theory that a slightly long line beats no model and no context. That theory
// holds while rank-0 segments are small — and config is what makes them not.
// A configured label, a long model display name in the payload, or a
// context meter given 64 cells can each exceed the budget on their own, and
// then the loop above has nothing left to drop.
//
// Wrapping is the one unrecoverable visual failure (§5.1, §13.9), so at this
// point a truncated line beats a wrapped one. Under any configuration whose
// load-bearing segments fit — which includes every default and every corpus
// case — this function is a no-op.
func clampToBudget(kept []segment.Seg, budget int, o Options) []segment.Seg {
	for len(kept) > 1 && WidthOf(kept, o) > budget {
		kept = prune(kept[:len(kept)-1])
	}
	if len(kept) == 1 && kept[0].Cost() > budget {
		kept[0] = truncate(kept[0], budget, segment.GlyphsFor(o.Tier).Ellipsis)
	}
	return kept
}

// truncate cuts a segment to budget printed columns.
//
// It counts printed runes only, stepping over ANSI escape sequences rather
// than through them, and it always ends in a reset — a truncation that cut a
// colour sequence in half would leak that colour into everything the terminal
// printed afterwards.
func truncate(s segment.Seg, budget int, ellipsis string) segment.Seg {
	if budget <= 0 {
		s.Text, s.Plain = "", ""
		return s
	}

	// The columns the ellipsis occupies are spent saying the line was cut. It
	// is one column at every tier but `ascii`, where "..." is three — and a
	// budget too small to hold even the marker leaves no room for anything
	// else, so the marker alone is the whole line.
	keep := budget - textwidth.Of(ellipsis)
	if keep < 0 {
		keep = 0
	}
	var b strings.Builder
	printed, sawEscape := 0, false

	for i := 0; i < len(s.Text); {
		if s.Text[i] == 0x1b {
			// ESC, then the CSI introducer, then parameter and intermediate
			// bytes, then one final byte. The introducer must be stepped over
			// explicitly: "[" is 0x5b, which is inside the final-byte range.
			j := i + 1
			if j < len(s.Text) && s.Text[j] == '[' {
				j++
			}
			for j < len(s.Text) && !isFinalByte(s.Text[j]) {
				j++
			}
			if j < len(s.Text) {
				j++
			}
			b.WriteString(s.Text[i:j])
			sawEscape = true
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s.Text[i:])
		w := textwidth.Rune(r)
		if printed+w > keep {
			break
		}
		b.WriteRune(r)
		printed += w
		i += size
	}

	b.WriteString(ellipsis)
	if sawEscape {
		b.WriteString(paint.Reset)
	}
	s.Text = b.String()
	plain, _ := textwidth.Truncate(s.Plain, keep)
	s.Plain = plain + ellipsis
	return s
}

// isFinalByte reports whether b terminates an ANSI escape sequence. Every
// sequence this program emits is a CSI ending in a byte in @-~.
func isFinalByte(b byte) bool { return b >= 0x40 && b <= 0x7e }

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
func Join(kept []segment.Seg, o Options) string {
	var b strings.Builder
	for i, s := range kept {
		if i > 0 {
			b.WriteString(separator(kept[i-1], s, o))
		}
		b.WriteString(s.Text)
	}
	return b.String()
}

func separator(prev, next segment.Seg, o Options) string {
	switch {
	case next.Zone != prev.Zone:
		if !o.ZoneDivider {
			return strings.Repeat(" ", Gap)
		}
		return Zone(o)
	case next.Group != prev.Group:
		return strings.Repeat(" ", Gap)
	}
	return strings.Repeat(" ", Tight)
}
