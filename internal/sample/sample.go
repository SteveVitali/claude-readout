// Package sample is the built-in sessions this program renders when there is
// no real one: `doctor`'s measurement of what the line costs, and `preview`'s
// answer to "what will this look like".
//
// They are shared rather than duplicated because they are a *fixture*, and two
// copies of a fixture drift until the two commands describe different
// programs. They are also frozen — one clock, one home directory, no reading
// of the machine they run on — so that a report is not a thing that reads
// differently at ten past the hour, and a preview of a light palette differs
// from the dark one in the palette and nothing else.
package sample

import (
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/schema"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// Now is the sample clock. Reset countdowns are the only part of the line that
// depends on the wall clock, so the samples carry their own.
const Now = 1_787_200_000.0

// Home is the sample home directory, which is what the path segment
// contracts against.
const Home = "/home/sample"

// A Session is one sample: a payload, the repository it is in, and the
// subscription countdown beside it.
type Session struct {
	// Name is what `preview --state` takes.
	Name string
	// Description is one line about what this session is, printed above the
	// rendered line so a preview says what it is showing.
	Description string
	Payload     schema.Payload
	Git         git.State
	Renewal     *int
}

// Sources is what the segment builder reads, with the frozen clock and home
// applied.
func (s Session) Sources() segment.Sources {
	return segment.Sources{
		Payload: s.Payload,
		Git:     s.Git,
		Renewal: s.Renewal,
		Now:     Now,
		Home:    Home,
	}
}

// Sessions are the built-in states, in the order a preview prints them:
// increasing pressure, then the degenerate case.
//
// They are chosen to answer the questions someone actually has before they
// install this. What does an ordinary session look like? What does it look
// like when everything is at once — which is when a line wraps, if it is going
// to? What does the first frame of a new session look like, before any of the
// numbers exist? And what happens when Claude Code sends something this
// program cannot use?
func Sessions() []Session {
	return []Session{cold(), nominal(), pressure(), empty()}
}

// Names is every sample state, for `--state`'s error message and its
// completion.
func Names() []string {
	sessions := Sessions()
	out := make([]string, 0, len(sessions))
	for _, s := range sessions {
		out = append(out, s.Name)
	}
	return out
}

// Find is `--state NAME`.
func Find(name string) (Session, bool) {
	for _, s := range Sessions() {
		if s.Name == name {
			return s, true
		}
	}
	return Session{}, false
}

// Pressure is the busy session: every segment populated, a deep path, a dirty
// repository, both rate-limit windows under pressure and a pull request open.
//
// `doctor` measures against this one rather than against whatever this machine
// happens to be doing, because the number worth reporting is the worst case —
// a line that fits when the session is idle and wraps when it is busy is a
// line that fails exactly when someone is looking at it.
func Pressure() Session { return pressure() }

func pressure() Session {
	used := 62.4
	fiveHour, sevenDay := 78.0, 41.0
	fiveReset, sevenReset := Now+2*3600, Now+52*3600
	return Session{
		Name:        "pressure",
		Description: "a busy session: deep path, dirty repository, both limit windows hot",
		Payload: schema.Payload{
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
		},
		// Every count non-zero, because each one costs columns and the point
		// of the measurement is what the line costs when everything is
		// showing at once.
		Git: git.State{
			Repo: "a-fairly-long-project-name", Branch: "feature/a-descriptive-branch-name",
			Staged: 3, Unstaged: 7, Untracked: 2, Conflict: 1, Ahead: 4, Behind: 2,
		},
		Renewal: days(19),
	}
}

// nominal is an ordinary working session: some context used, no pressure on
// either limit window, a clean repository on a short branch name. It is what
// most of the day looks like.
func nominal() Session {
	used := 31.0
	fiveHour, sevenDay := 22.0, 14.0
	fiveReset, sevenReset := Now+3*3600, Now+96*3600
	return Session{
		Name:        "nominal",
		Description: "an ordinary session: clean repository, room on every meter",
		Payload: schema.Payload{
			SessionID: "sample-nominal",
			Model:     schema.Model{ID: "claude-sonnet-5", DisplayName: "Sonnet 5"},
			Workspace: schema.Workspace{
				CurrentDir: "/home/sample/src/claude-readout",
				Repo:       schema.Repo{Name: "claude-readout"},
			},
			Version: "sample",
			Effort:  schema.Effort{Level: "medium"},
			Cost: schema.Cost{
				TotalCostUSD: 0.42, TotalLinesAdded: 96, TotalLinesRemoved: 12,
			},
			ContextWindow: schema.ContextWindow{
				TotalInputTokens: 62_000, ContextWindowSize: 200_000, UsedPercentage: &used,
			},
			RateLimits: schema.RateLimits{
				FiveHour: schema.Window{UsedPercentage: &fiveHour, ResetsAt: &fiveReset},
				SevenDay: schema.Window{UsedPercentage: &sevenDay, ResetsAt: &sevenReset},
			},
		},
		Git:     git.State{Repo: "claude-readout", Branch: "main"},
		Renewal: days(19),
	}
}

// cold is the first frame of a new session: the model is known and nothing
// else is yet. It is worth previewing because it is the state a user sees
// first, and a line that looks broken when it is merely empty is a line that
// loses them at the first frame.
func cold() Session {
	used := 0.0
	return Session{
		Name:        "cold",
		Description: "the first frame of a session, before any of the numbers exist",
		Payload: schema.Payload{
			SessionID: "sample-cold",
			Model:     schema.Model{ID: "claude-opus-5", DisplayName: "Opus 5"},
			Workspace: schema.Workspace{CurrentDir: "/home/sample"},
			Version:   "sample",
			ContextWindow: schema.ContextWindow{
				ContextWindowSize: 200_000, UsedPercentage: &used,
			},
		},
	}
}

// empty is a payload with nothing in it — what a malformed or unrecognised
// message degrades to (§13.9, §16). The line it produces is the promise that
// this program never fails loudly, and it is worth being able to look at.
func empty() Session {
	return Session{
		Name:        "empty",
		Description: "a payload with nothing this program recognises in it",
	}
}

func days(n int) *int { return &n }
