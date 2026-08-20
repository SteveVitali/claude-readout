package segment

import (
	"strconv"
	"strings"

	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/schema"
)

// Ranks are sacrifice order under width pressure: the highest goes first, and
// rank 0 is never dropped. What survives at any width is always the same three
// things — which model, where you are, and how full the context is.
//
// They are declared together because they are only meaningful relative to each
// other, and because the fitter's behaviour at every width is a consequence of
// this table alone.
const (
	rankModel    = 0
	rankContext  = 0
	rankPath     = 20
	rankBranch   = 25
	rankCost     = 30
	rankFiveHour = 35
	rankSevenDay = 45
	rankResets   = 50
	rankPR       = 55
	rankBadges   = 60
	rankDrift    = 70
	rankTokens   = 75
	rankLines    = 85
	rankRenewal  = 90
)

// Zones. One divider separates identity and place from the numbers (§13
// rule 6).
const (
	zoneLeft  = "L"
	zoneRight = "R"
)

// Build prices the line. The order segments are appended in is the order they
// are printed in, and the fitter preserves it.
func Build(s Sources, st Style) []Seg {
	var segs []Seg
	cw := s.Payload.ContextWindow
	used := 0.0
	if cw.UsedPercentage != nil {
		used = *cw.UsedPercentage
	}
	size := cw.ContextWindowSize
	if size == 0 {
		size = DefaultContextWindow
	}

	// Zone L: who and where.
	name := modelName(s.Payload)
	if size >= 1_000_000 {
		// The window you configured is part of the model's identity, not a
		// detail — it rides along with the name and never gets dropped.
		name += " 1M"
	}
	model := Diamond + " " + name
	segs = append(segs, Seg{Key: "model", Kind: KindModel, Text: st.accent(model), Plain: model,
		Rank: rankModel, Zone: zoneLeft, Group: "model"})

	var badges []string
	if lvl := s.Payload.Effort.Level; lvl != "" {
		badges = append(badges, lvl)
	}
	if s.Payload.FastMode {
		badges = append(badges, "fast")
	}
	if len(badges) > 0 {
		j := strings.Join(badges, " "+Dot+" ")
		segs = append(segs, Seg{Key: "badges", Kind: KindModel, Text: st.muted(j), Plain: j,
			Rank: rankBadges, Zone: zoneLeft, Group: "model"})
	}

	cwd := s.Payload.Workspace.CurrentDir
	if cwd == "" {
		cwd = s.Payload.Cwd
	}
	if cwd != "" {
		sp := shortPath(cwd, s.Home)
		// Dim the parents, hold the leaf: the folder you are in is the part
		// the eye should land on, not the path that led there (§13 rule 7).
		text := st.location(sp)
		if i := strings.LastIndex(sp, "/"); i > 0 {
			text = st.muted(sp[:i]+"/") + st.location(sp[i+1:])
		}
		segs = append(segs, Seg{Key: "path", Kind: KindPath, Text: text, Plain: sp,
			Rank: rankPath, Zone: zoneLeft, Group: "place"})
	}

	if g := s.Git; g.Branch != "" {
		// The branch does not go green when clean: saturated colour means a
		// meter reading, nothing else (§13 rule 1). The counts are coloured
		// because each one is a number you may need to act on.
		text, plain := st.location(g.Branch), g.Branch
		for _, c := range []struct {
			label string
			count int
			color paint.RGB
		}{
			{"+", g.Staged, st.Palette.Good.Text},
			{"~", g.Unstaged, st.Palette.Warn.Text},
			{"?", g.Untracked, st.Palette.Muted},
			{"!", g.Conflict, st.Palette.Danger.Text},
		} {
			if c.count == 0 {
				continue
			}
			f := c.label + strconv.Itoa(c.count)
			text += " " + st.Painter.Paint(f, c.color)
			plain += " " + f
		}
		segs = append(segs, Seg{Key: "branch", Kind: KindGit, Text: text, Plain: plain,
			Rank: rankBranch, Zone: zoneLeft, Group: "place"})

		var drift []string
		if g.Ahead != 0 {
			drift = append(drift, Ahead+strconv.Itoa(g.Ahead))
		}
		if g.Behind != 0 {
			drift = append(drift, Behind+strconv.Itoa(g.Behind))
		}
		if len(drift) > 0 {
			j := strings.Join(drift, " ")
			segs = append(segs, Seg{Key: "drift", Kind: KindGit, Text: st.secondary(j), Plain: j,
				Rank: rankDrift, Zone: zoneLeft, Group: "place"})
		}
	}

	if pr := s.Payload.PR; pr.Number != "" {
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
		segs = append(segs, Seg{Key: "pr", Kind: KindPR, Text: st.Painter.Paint(f, color), Plain: f,
			Rank: rankPR, Zone: zoneLeft, Group: "pr"})
	}

	// Zone R: the numbers.
	segs = append(segs, Seg{
		Key:  "ctx",
		Kind: KindContext,
		Text: st.muted("ctx ") + st.meter(used, BarContext) + " " + st.pctText(used),
		// The bar costs its cell count and nothing more; measuring the
		// painted text would count escape sequences as columns.
		Plain: "ctx " + strings.Repeat(" ", BarContext) + " " + pctDigits(used),
		Rank:  rankContext, Zone: zoneRight, Group: "ctx",
	})
	if inp := cw.TotalInputTokens; inp != 0 {
		t := compactTokens(inp)
		segs = append(segs, Seg{Key: "tokens", Kind: KindContext, Text: st.muted(t), Plain: t,
			Rank: rankTokens, Zone: zoneRight, Group: "tokens", Dep: "ctx"})
	}

	money := "$" + strconv.FormatFloat(s.Payload.Cost.TotalCostUSD, 'f', 2, 64)
	segs = append(segs, Seg{Key: "cost", Kind: KindCost, Text: st.secondary(money), Plain: money,
		Rank: rankCost, Zone: zoneRight, Group: "cost"})

	added, removed := s.Payload.Cost.TotalLinesAdded, s.Payload.Cost.TotalLinesRemoved
	if added != 0 || removed != 0 {
		var texts, plains []string
		if added != 0 {
			f := "+" + strconv.FormatInt(added, 10)
			texts = append(texts, st.Painter.Paint(f, st.Palette.Good.Text))
			plains = append(plains, f)
		}
		if removed != 0 {
			f := Minus + strconv.FormatInt(removed, 10)
			texts = append(texts, st.Painter.Paint(f, st.Palette.Danger.Text))
			plains = append(plains, f)
		}
		segs = append(segs, Seg{Key: "lines", Kind: KindCost, Text: strings.Join(texts, " "),
			Plain: strings.Join(plains, " "), Rank: rankLines,
			Zone: zoneRight, Group: "cost", Dep: "cost"})
	}

	// The five-hour window is priced first, because it is the one that bites.
	for _, w := range []struct {
		key    string
		label  string
		rank   int
		window schema.Window
	}{
		{"five_hour", "5h", rankFiveHour, s.Payload.RateLimits.FiveHour},
		{"seven_day", "7d", rankSevenDay, s.Payload.RateLimits.SevenDay},
	} {
		if w.window.UsedPercentage == nil {
			continue
		}
		p := *w.window.UsedPercentage
		segs = append(segs, Seg{
			Key:   w.key,
			Kind:  KindRateLimit,
			Text:  st.muted(w.label+" ") + st.meter(p, BarLimit) + " " + st.pctText(p),
			Plain: w.label + " " + strings.Repeat(" ", BarLimit) + " " + pctDigits(p),
			Rank:  w.rank, Zone: zoneRight, Group: w.key,
		})
		// A bare duration next to a meter is ambiguous; the arrow makes it
		// self-identifying — "until this window refills" (§13 rule 8).
		if w.window.ResetsAt != nil && *w.window.ResetsAt != 0 {
			t := Resets + compactTime(*w.window.ResetsAt-s.Now)
			segs = append(segs, Seg{Key: w.key + "-r", Kind: KindRateLimit, Text: st.muted(t), Plain: t,
				Rank: rankResets, Zone: zoneRight, Group: w.key, Dep: w.key})
		}
	}

	if s.Renewal != nil {
		t := "renew " + strconv.Itoa(*s.Renewal) + "d"
		segs = append(segs, Seg{Key: "renew", Kind: KindRenew, Text: st.muted(t), Plain: t,
			Rank: rankRenewal, Zone: zoneRight, Group: "renew"})
	}

	return segs
}
