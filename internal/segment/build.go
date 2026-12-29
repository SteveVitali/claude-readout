package segment

import (
	"sort"
	"strconv"
	"strings"

	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/schema"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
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

// Shrink ranks: where each way of getting shorter sits on the same scale
// (§13.1). Read top to bottom with the ranks above and in spec.go, they are the
// order a line loses things in as its window narrows.
const (
	// rankBar is first of all: a shorter bar still reads the same, because the
	// number beside it says so.
	rankBar = 100
	// rankLongName is next. A name longer than nameLong still identifies the
	// thing it names once it has been cut to that.
	rankLongName = 98
	// rankLimitBar drops a rate limit's bar and keeps its number, which is a
	// better trade than hiding the limit (45, 35).
	rankLimitBar = 48
	// rankContextBar does the same for the context window, last of the bars
	// because it is the one watched continuously.
	rankContextBar = 28
	// rankCounts takes the branch's dirty counts just before the branch.
	rankCounts = 28
	// rankShortName cuts a name below nameShort columns, where every column
	// costs more of it than the column is worth: the alternative by now is
	// losing the name.
	rankShortName = 27
	// rankModelName is the last resort: a model whose own name is too long for
	// the window gives up its middle before anything else that is never
	// dropped has to go.
	rankModelName = 0
)

// Name lengths. nameLong is where a name stops being information and starts
// being a hog; powerlevel10k's stock configuration cuts branches at the same
// 32 columns. nameShort is where cutting starts to cost the name itself.
// nameMax bounds how much work one absurd name can cause: a longer one is cut
// straight to it, unless its floor is higher still.
const (
	nameLong     = 32
	nameShort    = 16
	nameMax      = 64
	modelNameMin = 8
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

	name, suffix := modelName(s.Payload), ""
	if spec.ShowContextSize {
		size := s.Payload.ContextWindow.ContextWindowSize
		if size == 0 {
			size = DefaultContextWindow
		}
		if size >= 1_000_000 {
			// The window you configured is part of the model's identity, not a
			// detail — it rides along with the name and never gets dropped.
			suffix = " 1M"
		}
	}
	form := func(n string) (text, plain string) {
		plain = st.glyphs().Model + " " + n + suffix
		return st.accent(plain), plain
	}
	text, plain := form(name)
	model := Seg{Key: "model", Kind: KindModel, Text: text, Plain: plain,
		Rank: spec.Rank, Zone: zone, Group: "model"}
	if st.Shrink {
		model.Alts = st.cuts(name, modelNameMin, form,
			func(int) int { return rankOf(spec, rankModelName) })
	}
	return append([]Seg{model}, buildBadges(s, st, spec, zone)...)
}

// buildBadges is how the model is being run: the reasoning effort, and fast
// mode when it is on.
//
// Effort carries its own rank, and by default that rank is 0. It is the one
// thing on the line that is both a setting and a multiplier on everything the
// meters measure, so a line too narrow for it makes room somewhere else.
func buildBadges(s Sources, st Style, spec Spec, zone string) []Seg {
	effort, fast := s.Payload.Effort.Level, ""
	if s.Payload.FastMode {
		fast = "fast"
	}
	seg := Seg{Key: "badges", Kind: KindModel, Rank: rankOf(spec, spec.EffortRank),
		Zone: zone, Group: "model"}
	switch {
	case effort == "" && fast == "":
		return nil
	case effort == "":
		// Fast mode on its own is a detail; it does not inherit effort's rank.
		seg.Plain, seg.Rank = fast, rankOf(spec, rankBadges)
	case fast == "":
		seg.Plain = effort
	default:
		seg.Plain = effort + " " + st.glyphs().Dot + " " + fast
		if st.Shrink {
			seg.Alts = []Alt{{Text: st.muted(effort), Plain: effort,
				Rank: max(seg.Rank, rankBadges), Sticky: true}}
		}
	}
	seg.Text = st.muted(seg.Plain)
	return []Seg{seg}
}

// cuts is every shorter form of a name, one column at a time, down to floor.
//
// One column at a time is what makes the line fill its budget: the fitter
// takes exactly as much of a name as the window is short by. form paints a cut
// name, and rank prices a cut by the columns the name is left with. A form no
// narrower than the one before it is skipped, which is what a two-column
// character at the cut would otherwise produce.
func (st Style) cuts(name string, floor int, form func(string) (text, plain string), rank func(columns int) int) []Alt {
	width := textwidth.Of(name)
	if width <= floor {
		return nil
	}
	_, plain := form(name)
	last := textwidth.Of(plain)
	longest := min(width-1, max(nameMax, floor))
	// Every cut below keeps at most this much of each end, so the middle of a
	// far longer name is thrown away once rather than read again for each.
	name = textwidth.Middle(name, 2*longest, "")
	var alts []Alt
	for n := longest; n >= floor; n-- {
		text, plain := form(textwidth.Middle(name, n, st.glyphs().Ellipsis))
		if w := textwidth.Of(plain); w < last {
			last = w
			alts = append(alts, Alt{Text: text, Plain: plain, Rank: rank(n)})
		}
	}
	return alts
}

// nameRank prices a cut that leaves a name this many columns: down to nameLong
// among the first things to go, down to nameShort at `shrink_rank`, and below
// that only once the segments ranked above rankShortName have gone.
func (st Style) nameRank(spec Spec) func(columns int) int {
	return func(columns int) int {
		switch {
		case columns >= nameLong:
			return rankOf(spec, max(rankLongName, st.ShrinkRank))
		case columns >= nameShort:
			return rankOf(spec, st.ShrinkRank)
		}
		return rankOf(spec, min(rankShortName, st.ShrinkRank))
	}
}

// minWidth is the configured floor for a name, or the default.
func (s Spec) minWidth() int {
	if s.MinWidth > 0 {
		return s.MinWidth
	}
	return NameMin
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
	form := func(p string) (text, plain string) {
		if i := strings.LastIndex(p, "/"); i > 0 && spec.PathStyle != PathPlain {
			return st.muted(p[:i]+"/") + st.location(p[i+1:]), p
		}
		return st.location(p), p
	}
	text, plain := form(sp)
	seg := Seg{Key: "path", Kind: KindPath, Text: text, Plain: plain,
		Rank: spec.Rank, Zone: zoneOf(spec, ZoneLeft), Group: "place"}
	if !st.Shrink {
		return []Seg{seg}
	}

	// A path gets shorter by giving up what led there, then the middle of the
	// folder's own name. The folder is what §13 rule 7 calls the part the eye
	// should land on, so it is the last of the path to be touched.
	rank, floor := st.nameRank(spec), spec.minWidth()
	leaf := sp[strings.LastIndex(sp, "/")+1:]
	last := seg.Cost()
	for _, p := range []string{shortPath(cwd, s.Home, 0, st.glyphs().Ellipsis), leaf} {
		if w := textwidth.Of(p); p != "" && w < last && last > floor {
			last = w
			text, plain := form(p)
			// What led to the folder is worth the same however short the folder
			// is, so this never waits for rankShortName.
			seg.Alts = append(seg.Alts, Alt{Text: text, Plain: plain, Rank: rank(max(w, nameShort))})
		}
	}
	if leaf != "" {
		seg.Alts = append(seg.Alts, st.cuts(leaf, floor, form, rank)...)
	}
	return []Seg{seg}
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
	paintBranch := func(b string) (text, plain string) {
		if gl.Branch != "" {
			b = gl.Branch + " " + b
		}
		return st.location(b), b
	}
	text, plain := paintBranch(g.Branch)
	branch := Seg{Key: "branch", Kind: KindGit, Text: text, Plain: plain,
		Rank: spec.Rank, Zone: zone, Group: "place"}
	if st.Shrink {
		branch.Alts = st.cuts(g.Branch, spec.minWidth(), paintBranch, st.nameRank(spec))
	}

	var texts, plains []string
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
		texts = append(texts, st.Painter.Paint(f, c.color))
		plains = append(plains, f)
	}
	segs := []Seg{branch}
	switch {
	case len(plains) == 0:
	case st.Shrink:
		// A piece of its own, so a line can give up the counts and keep the
		// branch. The two still print exactly as one did: a group's own spacing
		// is the same single space.
		segs = append(segs, Seg{Key: "counts", Kind: KindGit, Text: strings.Join(texts, " "),
			Plain: strings.Join(plains, " "), Rank: rankOf(spec, rankCounts),
			Zone: zone, Group: "place", Dep: "branch"})
	default:
		segs[0].Text += " " + strings.Join(texts, " ")
		segs[0].Plain += " " + strings.Join(plains, " ")
	}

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

	segs := []Seg{st.meterSeg(spec, spec.label("ctx"), used,
		st.Meter.ContextCells, st.Meter.ContextMinCells, rankContextBar)}
	segs[0].Key, segs[0].Kind, segs[0].Zone, segs[0].Group = "ctx", KindContext, zone, "ctx"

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

	segs := []Seg{st.meterSeg(spec, spec.label(name), p,
		st.Meter.LimitCells, st.Meter.LimitMinCells, rankLimitBar)}
	segs[0].Key, segs[0].Kind, segs[0].Zone, segs[0].Group = key, KindRateLimit, zone, key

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
