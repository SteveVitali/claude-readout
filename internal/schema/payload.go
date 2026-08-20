// Package schema decodes the JSON blob Claude Code hands the status line on
// stdin. That blob is someone else's schema and it will change (§16), so every
// field here is optional and every decode is tolerant: an unknown field is
// ignored, a missing one degrades, and a wrong-typed one is treated as absent.
// Nothing in this package can fail the render.
package schema

// Payload is the whole contract with Claude Code.
type Payload struct {
	SessionID     string
	Model         Model
	Workspace     Workspace
	Cwd           string
	Version       string
	Effort        Effort
	FastMode      bool
	Cost          Cost
	ContextWindow ContextWindow
	RateLimits    RateLimits
	PR            PullRequest
}

type Model struct {
	// ID carries the configured context window as a suffix, e.g.
	// "claude-opus-5[1m]".
	ID          string
	DisplayName string
}

type Workspace struct {
	CurrentDir string
	Repo       Repo
}

type Repo struct{ Name string }

type Effort struct{ Level string }

type Cost struct {
	TotalCostUSD      float64
	TotalLinesAdded   int64
	TotalLinesRemoved int64
}

type ContextWindow struct {
	TotalInputTokens int64
	// ContextWindowSize of zero means the payload did not say; callers apply
	// their own default rather than assuming one here.
	ContextWindowSize int64
	// UsedPercentage is nil when absent or null. Nil and 0.0 are different
	// states: a fresh session reports null and still draws an empty meter.
	UsedPercentage *float64
}

// Window is one rate-limit window.
type Window struct {
	// UsedPercentage nil means the window was not reported at all, which is
	// the difference between "no meter" and "a meter reading zero".
	UsedPercentage *float64
	ResetsAt       *float64
}

type RateLimits struct {
	FiveHour Window
	SevenDay Window
}

type PullRequest struct {
	// Number is kept as text: it is only ever printed, and keeping the
	// original token means an unexpected type cannot change what is shown.
	// Empty means no pull request.
	Number      string
	ReviewState string
	URL         string
}
