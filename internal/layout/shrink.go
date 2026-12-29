package layout

import (
	"cmp"
	"slices"

	"github.com/SteveVitali/claude-readout/internal/segment"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
)

// The shrinking fitter (§13.1).
//
// Everything a line can give up is one step on one ladder: a bar losing a cell,
// a name losing a column, a segment going altogether. The steps are taken in
// rank order, highest first, until the line fits, and no further. Two things
// follow from there being a single fixed order.
//
// Nothing blinks. A wider window takes a subset of the steps a narrower one
// does, so a segment visible at one width is visible at every greater one.
// Dropping segments and then refilling the gaps cannot promise that: whether a
// small segment shows depends on what happened to be left over.
//
// And no segment is hidden to save a column. The steps are mostly one column
// wide, so a line that is one column over loses one column.

// step is one rung: take segment seg to its level-th alternative, or drop it.
type step struct {
	seg, level int // level 0 drops the segment
	rank, cost int
}

// Ranks for the steps that exist only so that the ladder always reaches a line
// that fits. A rank-0 segment is never dropped while anything else is left to
// try; these are what is left.
const (
	rankForced         = -1
	rankForcedIdentity = -2
)

// line is a set of segments part-way down the ladder.
type line struct {
	segs    []segment.Seg
	costs   [][]int // printed width by segment and level; level 0 is natural
	parent  []int   // the segment each one is meaningless without, or -1
	level   []int
	dropped []bool
	divider int
	o       Options
}

func shrink(segs []segment.Seg, budget int, o Options) []segment.Seg {
	l := newLine(segs, o)
	ladder := l.ladder()

	taken := 0
	for ; taken < len(ladder) && l.width() > budget; taken++ {
		l.take(ladder[taken])
	}
	// The last step is usually bigger than the overflow that forced it, when it
	// was a whole segment. Give the difference back to the bars and names, most
	// recently shortened first, so the line fills its width.
	for i := taken - 1; i >= 0; i-- {
		l.undo(ladder[i], budget)
	}
	return l.fitted(budget)
}

func newLine(segs []segment.Seg, o Options) *line {
	l := &line{
		segs:    segs,
		costs:   make([][]int, len(segs)),
		parent:  make([]int, len(segs)),
		level:   make([]int, len(segs)),
		dropped: make([]bool, len(segs)),
		divider: textwidth.Of(Zone(o)),
		o:       o,
	}
	for i, s := range segs {
		l.costs[i] = make([]int, 0, len(s.Alts)+1)
		l.costs[i] = append(l.costs[i], s.Cost())
		for _, a := range s.Alts {
			l.costs[i] = append(l.costs[i], a.Cost())
		}
		// Two rows of one kind share their keys, so a dependent belongs to the
		// nearest segment before it that has the key: the one built with it.
		l.parent[i] = -1
		for j := i - 1; s.Dep != "" && j >= 0; j-- {
			if segs[j].Key == s.Dep {
				l.parent[i] = j
				break
			}
		}
	}
	return l
}

// ladder is every step this line has, in the order they are taken.
//
// Rank decides. Within a rank, shortening comes before dropping, the widest
// thing shortens first — so two long names end up the same length instead of
// one of them paying for both — and then the rightmost goes first, since the
// line reads from the left.
func (l *line) ladder() []step {
	var steps []step
	for i, s := range l.segs {
		for n, a := range s.Alts {
			steps = append(steps, step{seg: i, level: n + 1, rank: a.Rank, cost: l.costs[i][n+1]})
		}
		rank := s.Rank
		if rank <= 0 {
			rank = rankForced
			if s.Kind == segment.KindModel {
				rank = rankForcedIdentity
			}
		}
		steps = append(steps, step{seg: i, rank: rank})
	}
	slices.SortStableFunc(steps, func(a, b step) int {
		return cmp.Or(
			cmp.Compare(b.rank, a.rank),
			cmp.Compare(min(b.level, 1), min(a.level, 1)),
			cmp.Compare(b.cost, a.cost),
			cmp.Compare(b.seg, a.seg),
		)
	})
	return steps
}

// take applies a step. Dropping a segment takes whatever is meaningless without
// it along; the last segment standing is never dropped, only cut (see fitted).
func (l *line) take(s step) {
	if l.dropped[s.seg] {
		return
	}
	if s.level > 0 {
		l.level[s.seg] = max(l.level[s.seg], s.level)
		return
	}
	if l.kept() == 1 {
		return
	}
	l.dropped[s.seg] = true
	for i, p := range l.parent {
		if p == s.seg {
			l.dropped[i] = true
		}
	}
}

// undo takes a shortening back if there is room for it. It never brings back a
// dropped segment or a sticky step, which is what keeps visibility a function
// of width alone.
func (l *line) undo(s step, budget int) {
	if s.level == 0 || l.dropped[s.seg] || l.level[s.seg] != s.level ||
		l.segs[s.seg].Alts[s.level-1].Sticky {
		return
	}
	l.level[s.seg]--
	if l.width() > budget {
		l.level[s.seg]++
	}
}

func (l *line) kept() int {
	n := 0
	for _, d := range l.dropped {
		if !d {
			n++
		}
	}
	return n
}

// width is WidthOf for the line as it stands, without building it: the ladder
// asks after every step, on a path with a 10 ms budget.
func (l *line) width() int {
	total, prev := 0, -1
	for i, s := range l.segs {
		if l.dropped[i] {
			continue
		}
		if prev >= 0 {
			total += l.gap(l.segs[prev], s)
		}
		total += l.costs[i][l.level[i]]
		prev = i
	}
	return total
}

// gap is the width of separator(prev, next).
func (l *line) gap(prev, next segment.Seg) int {
	switch {
	case next.Zone != prev.Zone && l.o.ZoneDivider:
		return l.divider
	case next.Zone != prev.Zone, next.Group != prev.Group:
		return Gap
	}
	return Tight
}

// fitted is the line with every segment in the form it ended up in. If even one
// segment at its shortest is too wide, it is cut: never wrap (§13.9).
func (l *line) fitted(budget int) []segment.Seg {
	out := make([]segment.Seg, 0, len(l.segs))
	for i, s := range l.segs {
		if l.dropped[i] {
			continue
		}
		if n := l.level[i]; n > 0 {
			s.Text, s.Plain = s.Alts[n-1].Text, s.Alts[n-1].Plain
		}
		s.Alts = nil
		out = append(out, s)
	}
	if len(out) == 1 && out[0].Cost() > budget {
		out[0] = truncate(out[0], budget, segment.GlyphsFor(l.o.Tier).Ellipsis)
	}
	return out
}
