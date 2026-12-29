package segment

// Spec is one configured segment: §8's `[[segment]]` row, resolved. It is the
// registry's input, and it lives here rather than in internal/config because
// the registry is what consumes it — config binds TOML to these fields, it does
// not define what a segment is.
//
// Every option is a plain value with a default, so a config that names only
// `kind` renders that segment exactly as the default line does.
type Spec struct {
	Kind Kind
	// Zone is "L" (identity and place) or "R" (the numbers).
	Zone string
	// Rank is sacrifice order under width pressure: the highest goes first,
	// and rank 0 is never dropped.
	Rank int

	// ShowContextSize appends the configured window to the model's name when
	// it is a million tokens or more (kind = "model").
	ShowContextSize bool
	// EffortRank is the reasoning effort's own sacrifice order (kind =
	// "model"). It is separate from Rank because effort is a setting the user
	// chose and pays for, not a detail of the model's name: 0, the default,
	// means it is never hidden.
	EffortRank int

	// PathStyle is "leaf-emphasis" — dim the parents, hold the leaf (§13
	// rule 7) — or "plain" (kind = "path").
	PathStyle string
	// MaxWidth is the width at which a path collapses to first/…/leaf.
	MaxWidth int
	// MinWidth is the shortest a name is cut to when the line is out of room
	// (kind = "path", "git"). At or above the name's own length it means "do
	// not cut this one".
	MinWidth int

	// Show names the git counts to render, from
	// {staged, unstaged, untracked, conflict, ahead, behind} (kind = "git").
	Show []string

	// Label prefixes a meter. Empty means the kind's own default: "ctx" for
	// the context window, the window name for a rate limit.
	Label string

	// Window is "5h" or "7d" (kind = "rate_limit").
	Window string
	// ShowReset draws the "→2h" countdown beside the meter (§13 rule 8).
	ShowReset bool

	// Command is the shell-out for kind = "custom". The fields are parsed and
	// validated here; running them is internal/segment/custom.go's job, which
	// arrives with the cache service it depends on.
	Command   string
	TimeoutMS int
	CacheTTLS int
}

// Path styles.
const (
	PathLeafEmphasis = "leaf-emphasis"
	PathPlain        = "plain"
)

// Git counts, by their config spelling.
const (
	ShowStaged    = "staged"
	ShowUnstaged  = "unstaged"
	ShowUntracked = "untracked"
	ShowConflict  = "conflict"
	ShowAhead     = "ahead"
	ShowBehind    = "behind"
)

// AllGitCounts is the default `show` list, and the set a config value is
// validated against.
func AllGitCounts() []string {
	return []string{ShowStaged, ShowUnstaged, ShowUntracked, ShowConflict, ShowAhead, ShowBehind}
}

// Windows are the rate-limit windows Claude Code reports.
const (
	WindowFiveHour = "5h"
	WindowSevenDay = "7d"
)

// AllWindows is the set a `window` value is validated against.
func AllWindows() []string { return []string{WindowFiveHour, WindowSevenDay} }

func (s Spec) shows(count string) bool {
	for _, c := range s.Show {
		if c == count {
			return true
		}
	}
	return false
}

// label is the configured label, or the kind's default when none is set.
func (s Spec) label(def string) string {
	if s.Label != "" {
		return s.Label
	}
	return def
}

// Default ranks for §8's segment list. Rank is sacrifice order under width
// pressure: the highest goes first, and rank 0 is never dropped. What survives
// at any width is always the same three things — which model, where you are,
// and how full the context is.
//
// They live beside the registry rather than in internal/config because they
// are a property of what a segment *is*, not of how it is configured: a
// `[[segment]]` row naming only its kind has to resolve to something, and this
// is that something.
const (
	RankModel        = 0
	RankContext      = 0
	RankPath         = 20
	RankGit          = 25
	RankCost         = 30
	RankFiveHour     = 35
	RankSevenDay     = 45
	RankPR           = 55
	RankRenew        = 90
	RankCustom       = 95
	DefaultTimeoutMS = 50
	DefaultCacheTTLS = 10
)

// Shrinking defaults (§13.1).
const (
	// DefaultShrinkRank puts shortening names after the small details have gone
	// (ahead/behind at 70 is the last of them) and before anything with a rank
	// of its own in the list above.
	DefaultShrinkRank = 65
	// NameMin is the default `min_width`: enough for five or six characters at
	// each end of a name, which is where names differ.
	NameMin = 12
	// EffortRankClassic is where v0.1 ranked the effort level, and what the
	// `classic` preset restores.
	EffortRankClassic = rankBadges
)

// DefaultSpecs is §8's default segment list. The order here is print order.
//
// It carries two kinds §8's table does not name — `pr` and `renew` — because
// the reference implementation renders both, and dropping them to match the
// table would be a visible regression rather than a spec fix. They are
// ordinary configurable rows: a user who does not want them deletes them.
func DefaultSpecs() []Spec {
	return []Spec{
		{Kind: KindModel, Zone: ZoneLeft, Rank: RankModel, ShowContextSize: true},
		{Kind: KindPath, Zone: ZoneLeft, Rank: RankPath,
			PathStyle: PathLeafEmphasis, MaxWidth: PathBudget, MinWidth: NameMin},
		{Kind: KindGit, Zone: ZoneLeft, Rank: RankGit, Show: AllGitCounts(), MinWidth: NameMin},
		{Kind: KindPR, Zone: ZoneLeft, Rank: RankPR},
		{Kind: KindContext, Zone: ZoneRight, Rank: RankContext, Label: "ctx"},
		{Kind: KindCost, Zone: ZoneRight, Rank: RankCost},
		{Kind: KindRateLimit, Zone: ZoneRight, Rank: RankFiveHour,
			Window: WindowFiveHour, ShowReset: true},
		{Kind: KindRateLimit, Zone: ZoneRight, Rank: RankSevenDay,
			Window: WindowSevenDay, ShowReset: true},
		{Kind: KindRenew, Zone: ZoneRight, Rank: RankRenew},
	}
}

// DefaultSpecFor is the row a `[[segment]]` naming only its kind resolves to.
// Falling back to the zero value instead would make an omitted `rank` mean 0 —
// never dropped — which is the opposite of harmless.
//
// window disambiguates the two rate-limit rows; an empty window means the
// five-hour one, which is the one that bites.
func DefaultSpecFor(kind Kind, window string) Spec {
	if kind == KindRateLimit && window == "" {
		window = WindowFiveHour
	}
	for _, s := range DefaultSpecs() {
		if s.Kind != kind {
			continue
		}
		if kind == KindRateLimit && s.Window != window {
			continue
		}
		return s
	}
	switch kind {
	case KindRateLimit:
		// A window this build does not know; the caller reports that.
		return Spec{Kind: kind, Zone: ZoneRight, Rank: RankFiveHour, ShowReset: true}
	case KindCustom:
		return Spec{Kind: kind, Zone: ZoneRight, Rank: RankCustom,
			TimeoutMS: DefaultTimeoutMS, CacheTTLS: DefaultCacheTTLS}
	}
	return Spec{Kind: kind, Zone: ZoneRight, Rank: RankCustom}
}
