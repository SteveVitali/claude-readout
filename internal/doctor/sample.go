package doctor

import (
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/schema"
)

// sample is a busy session: every segment populated, a deep path, a dirty
// repository, both rate-limit windows under pressure and a pull request open.
//
// The Render section measures against it rather than against whatever this
// machine happens to be doing, because the number worth reporting is the worst
// case — a line that fits when the session is idle and wraps when it is busy
// is a line that fails exactly when someone is looking at it. It is also what
// makes the report reproducible: the same machine gives the same answer twice.
func samplePayload() schema.Payload {
	used := 62.4
	fiveHour, sevenDay := 78.0, 41.0
	fiveReset, sevenReset := sampleNow+2*3600, sampleNow+52*3600
	return schema.Payload{
		SessionID: "doctor-sample",
		Model:     schema.Model{ID: "claude-opus-5[1m]", DisplayName: "Opus 5"},
		Workspace: schema.Workspace{
			CurrentDir: "/home/sample/src/github.com/example/a-fairly-long-project-name",
			Repo:       schema.Repo{Name: "a-fairly-long-project-name"},
		},
		Version: "sample",
		Effort:  schema.Effort{Level: "high"},
		Cost: schema.Cost{
			TotalCostUSD: 4.27, TotalLinesAdded: 1284, TotalLinesRemoved: 396,
		},
		ContextWindow: schema.ContextWindow{
			TotalInputTokens: 124_800, ContextWindowSize: 200_000, UsedPercentage: &used,
		},
		RateLimits: schema.RateLimits{
			FiveHour: schema.Window{UsedPercentage: &fiveHour, ResetsAt: &fiveReset},
			SevenDay: schema.Window{UsedPercentage: &sevenDay, ResetsAt: &sevenReset},
		},
		PR: schema.PullRequest{Number: "428", ReviewState: "approved"},
	}
}

// sampleNow is the sample's clock. Reset countdowns are the only part of the
// line that depends on the wall clock, so the sample carries its own — a
// report is not a thing that should read differently at ten past the hour.
const sampleNow = 1_787_200_000.0

// sampleGit is the repository state the sample session is in: every count
// non-zero, because each one costs columns and the point of the measurement is
// what the line costs when everything is showing at once.
func sampleGit() git.State {
	return git.State{
		Repo: "a-fairly-long-project-name", Branch: "feature/a-descriptive-branch-name",
		Staged: 3, Unstaged: 7, Untracked: 2, Conflict: 1, Ahead: 4, Behind: 2,
	}
}

// sampleRenewal is the subscription countdown, present so the row is measured
// rather than absent.
func sampleRenewal() *int {
	days := 19
	return &days
}
