package segment

import (
	"sort"
	"strconv"
	"strings"

	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/schema"
)

// Sub-ranks. A configured `rank` prices the segment a user actually named; the
// secondary details a segment can also emit — the effort badges beside the
// model, the ahead/behind drift beside the branch — are priced here, because
// they are only meaningful relative to each other and no config key names them.
//
// A detail is never more important than the segment it hangs off, so the
// effective rank is max(configured rank, sub-rank): raising a segment's
// priority raises its details with it, and lowering it leaves the details
// where they were. With §8's default ranks every one of these is already the
// larger value, so the defaults are exactly the reference implementation's.
const (
	rankResets = 50
	rankBadges = 60
	rankDrift  = 70
	rankTokens = 75
	rankLines  = 85
)

// Zones. One divider separates identity and place from the numbers (§13
// rule 6). They are exported because they are `[[segment]]` wire values.
const (
	ZoneLeft  = "L"
	ZoneRight = "R"
)

// builder prices one configured segment. Returning a slice is what lets a
// single `[[segment]]` row emit its secondary details as separately-droppable
// pieces: the fitter can take the drift counts without taking the branch.
type builder func(s Sources, st Style, spec Spec) []Seg

// registry maps §8's `kind` wire names to the code that renders them. It is
// the whole binding between config and the line: adding a kind is adding a row
// here, and a kind that is not here is a validation error rather than a
// silently blank segment.
var registry = map[Kind]builder{
	KindModel:     buildModel,
	KindPath:      buildPath,
	KindGit:       buildGit,
	KindPR:        buildPR,
	KindContext:   buildContext,
	KindCost:      buildCost,
	KindRateLimit: buildRateLimit,
	KindRenew:     buildRenew,
	KindCustom:    buildCustom,
}

// Kinds returns the configurable segment kinds, sorted, for validation
// messages and for `config` output.
func Kinds() []Kind {
	out := make([]Kind, 0, len(registry))
	for k := range registry {
		out = append(out, k)
	}
	sortKinds(out)
	return out
}

// Known reports whether a kind has a builder.
func Known(k Kind) bool { _, ok := registry[k]; return ok }

// Build prices the line from the configured segment list. The order the specs
// are given in is the order the segments are printed in, and the fitter
// preserves it.
func Build(s Sources, st Style, specs []Spec) []Seg {
	var segs []Seg
	for _, spec := range specs {
		b, ok := registry[spec.Kind]
		if !ok {
			// Validation rejects unknown kinds long before here; render is the
			// hot path and never fails loudly, so it simply skips one.
			continue
		}
		segs = append(segs, b(s, st, spec)...)
	}

	// Zones are contiguous, whatever order the list was written in. §13 rule 6
	// puts exactly one divider between identity and numbers, and a config that
	// interleaves — L, R, L, R — would otherwise draw one at every crossing and
	// turn the line's structure into a list of fences. Sorting is stable, so
	// the order within each zone is still the order the user wrote.
	//
	// The built-in presets are all written grouped already, so this changes
	// nothing about the shipped line; it makes the rule true for a config
	// nobody has written yet.
	sort.SliceStable(segs, func(i, j int) bool {
		return zoneRank(segs[i].Zone) < zoneRank(segs[j].Zone)
	})
	return segs
}

// zoneRank orders the zones along the line. An unrecognised zone sorts with the
// left, which is where a segment whose zone was never set already goes.
func zoneRank(zone string) int {
	if zone == ZoneRight {
		return 1
	}
	return 0
}

// rankOf is the effective rank of a secondary detail: never lower-priority
// than the segment it belongs to.
func rankOf(spec Spec, sub int) int {
	if spec.Rank > sub {
		return spec.Rank
	}
	return sub
}

func zoneOf(spec Spec, def string) string {
	if spec.Zone != "" {
		return spec.Zone
	}
	return def
}

func buildModel(s Sources, st Style, spec Spec) []Seg {
	zone := zoneOf(spec, ZoneLeft)

	name := modelName(s.Payload)
	if spec.ShowContextSize {
		size := s.Payload.ContextWindow.ContextWindowSize
		if size == 0 {
			size = DefaultContextWindow
		}
		if size >= 1_000_000 {
			// The window you configured is part of the model's identity, not a
			// detail — it rides along with the name and never gets dropped.
			name += " 1M"
		}
	}
	model := st.glyphs().Model + " " + name
	segs := []Seg{{Key: "model", Kind: KindModel, Text: st.accent(model), Plain: model,
		Rank: spec.Rank, Zone: zone, Group: "model"}}

	var badges []string
	if lvl := s.Payload.Effort.Level; lvl != "" {
		badges = append(badges, lvl)
	}
	if s.Payload.FastMode {
		badges = append(badges, "fast")
	}
	if len(badges) > 0 {
		j := strings.Join(badges, " "+st.glyphs().Dot+" ")
		segs = append(segs, Seg{Key: "badges", Kind: KindModel, Text: st.muted(j), Plain: j,
			Rank: rankOf(spec, rankBadges), Zone: zone, Group: "model"})
	}
	return segs
}

func buildPath(s Sources, st Style, spec Spec) []Seg {
	cwd := s.Payload.Workspace.CurrentDir
	if cwd == "" {
		cwd = s.Payload.Cwd
	}
	if cwd == "" {
		return nil
	}
	budget := spec.MaxWidth
	if budget <= 0 {
		budget = PathBudget
	}
	sp := shortPath(cwd, s.Home, budget, st.glyphs().Ellipsis)

	// Dim the parents, hold the leaf: the folder you are in is the part the
	// eye should land on, not the path that led there (§13 rule 7).
	text := st.location(sp)
	if i := strings.LastIndex(sp, "/"); i > 0 && spec.PathStyle != PathPlain {
		text = st.muted(sp[:i]+"/") + st.location(sp[i+1:])
	}
	return []Seg{{Key: "path", Kind: KindPath, Text: text, Plain: sp,
		Rank: spec.Rank, Zone: zoneOf(spec, ZoneLeft), Group: "place"}}
}

func buildGit(s Sources, st Style, spec Spec) []Seg {
	g := s.Git
	if g.Branch == "" {
		return nil
	}
	zone := zoneOf(spec, ZoneLeft)
	gl := st.glyphs()

	// The branch does not go green when clean: saturated colour means a meter
	// reading, nothing else (§13 rule 1). The counts are coloured because each
	// one is a number you may need to act on.
	//
	// A tier whose font was measured to have the powerline branch glyph
	// prefixes it (§6.3's `nerdfont` row). Every other tier says "main", which
	// needs no icon to be read as a branch.
	branch := g.Branch
	if gl.Branch != "" {
		branch = gl.Branch + " " + branch
	}
	text, plain := st.location(branch), branch
	for _, c := range []struct {
		show  string
		label string
		count int
		color paint.RGB
	}{
		{ShowStaged, "+", g.Staged, st.Palette.Good.Text},
		{ShowUnstaged, "~", g.Unstaged, st.Palette.Warn.Text},
		{ShowUntracked, "?", g.Untracked, st.Palette.Muted},
		{ShowConflict, "!", g.Conflict, st.Palette.Danger.Text},
	} {
		if c.count == 0 || !spec.shows(c.show) {
			continue
		}
		f := c.label + strconv.Itoa(c.count)
		text += " " + st.Painter.Paint(f, c.color)
		plain += " " + f
	}
	segs := []Seg{{Key: "branch", Kind: KindGit, Text: text, Plain: plain,
		Rank: spec.Rank, Zone: zone, Group: "place"}}

	var drift []string
	if g.Ahead != 0 && spec.shows(ShowAhead) {
		drift = append(drift, gl.Ahead+strconv.Itoa(g.Ahead))
	}
	if g.Behind != 0 && spec.shows(ShowBehind) {
		drift = append(drift, gl.Behind+strconv.Itoa(g.Behind))
	}
	if len(drift) > 0 {
		j := strings.Join(drift, " ")
		segs = append(segs, Seg{Key: "drift", Kind: KindGit, Text: st.secondary(j), Plain: j,
			Rank: rankOf(spec, rankDrift), Zone: zone, Group: "place"})
	}
	return segs
}

func buildPR(s Sources, st Style, spec Spec) []Seg {
	pr := s.Payload.PR
	if pr.Number == "" {
		return nil
	}
	color := st.Palette.Secondary
	switch pr.ReviewState {
	case "approved":
		color = st.Palette.Good.Text
	case "changes_requested":
		color = st.Palette.Danger.Text
	case "draft":
		color = st.Palette.Muted
	}
	f := "#" + pr.Number
	if icon := st.glyphs().PR; icon != "" {
		f = icon + " " + pr.Number
	}
	return []Seg{{Key: "pr", Kind: KindPR, Text: st.Painter.Paint(f, color), Plain: f,
		Rank: spec.Rank, Zone: zoneOf(spec, ZoneLeft), Group: "pr"}}
}

func buildContext(s Sources, st Style, spec Spec) []Seg {
	zone := zoneOf(spec, ZoneRight)
	cw := s.Payload.ContextWindow
	used := 0.0
	if cw.UsedPercentage != nil {
		used = *cw.UsedPercentage
	}

	text, plain := st.meterField(spec.label("ctx"), used, st.Meter.ContextCells)
	segs := []Seg{{Key: "ctx", Kind: KindContext, Text: text, Plain: plain,
		Rank: spec.Rank, Zone: zone, Group: "ctx"}}

	if inp := cw.TotalInputTokens; inp != 0 {
		t := compactTokens(inp)
		segs = append(segs, Seg{Key: "tokens", Kind: KindContext, Text: st.muted(t), Plain: t,
			Rank: rankOf(spec, rankTokens), Zone: zone, Group: "tokens", Dep: "ctx"})
	}
	return segs
}

func buildCost(s Sources, st Style, spec Spec) []Seg {
	zone := zoneOf(spec, ZoneRight)

	money := "$" + strconv.FormatFloat(s.Payload.Cost.TotalCostUSD, 'f', 2, 64)
	segs := []Seg{{Key: "cost", Kind: KindCost, Text: st.secondary(money), Plain: money,
		Rank: spec.Rank, Zone: zone, Group: "cost"}}

	added, removed := s.Payload.Cost.TotalLinesAdded, s.Payload.Cost.TotalLinesRemoved
	if added == 0 && removed == 0 {
		return segs
	}
	var texts, plains []string
	if added != 0 {
		f := "+" + strconv.FormatInt(added, 10)
		texts = append(texts, st.Painter.Paint(f, st.Palette.Good.Text))
		plains = append(plains, f)
	}
	if removed != 0 {
		f := st.glyphs().Minus + strconv.FormatInt(removed, 10)
		texts = append(texts, st.Painter.Paint(f, st.Palette.Danger.Text))
		plains = append(plains, f)
	}
	return append(segs, Seg{Key: "lines", Kind: KindCost, Text: strings.Join(texts, " "),
		Plain: strings.Join(plains, " "), Rank: rankOf(spec, rankLines),
		Zone: zone, Group: "cost", Dep: "cost"})
}

func buildRateLimit(s Sources, st Style, spec Spec) []Seg {
	var (
		key    string
		name   string
		window schema.Window
	)
	// The five-hour window is the default because it is the one that bites.
	switch spec.Window {
	case WindowSevenDay:
		key, name, window = "seven_day", WindowSevenDay, s.Payload.RateLimits.SevenDay
	default:
		key, name, window = "five_hour", WindowFiveHour, s.Payload.RateLimits.FiveHour
	}
	if window.UsedPercentage == nil {
		return nil
	}
	zone := zoneOf(spec, ZoneRight)
	p := *window.UsedPercentage

	text, plain := st.meterField(spec.label(name), p, st.Meter.LimitCells)
	segs := []Seg{{Key: key, Kind: KindRateLimit, Text: text, Plain: plain,
		Rank: spec.Rank, Zone: zone, Group: key}}

	// A bare duration next to a meter is ambiguous; the arrow makes it
	// self-identifying — "until this window refills" (§13 rule 8).
	if spec.ShowReset && window.ResetsAt != nil && *window.ResetsAt != 0 {
		t := st.glyphs().Resets + compactTime(*window.ResetsAt-s.Now)
		segs = append(segs, Seg{Key: key + "-r", Kind: KindRateLimit, Text: st.muted(t), Plain: t,
			Rank: rankOf(spec, rankResets), Zone: zone, Group: key, Dep: key})
	}
	return segs
}

func buildRenew(s Sources, st Style, spec Spec) []Seg {
	if s.Renewal == nil {
		return nil
	}
	t := "renew " + strconv.Itoa(*s.Renewal) + "d"
	return []Seg{{Key: "renew", Kind: KindRenew, Text: st.muted(t), Plain: t,
		Rank: spec.Rank, Zone: zoneOf(spec, ZoneRight), Group: "renew"}}
}

func sortKinds(ks []Kind) {
	sort.Slice(ks, func(i, j int) bool { return ks[i] < ks[j] })
}
