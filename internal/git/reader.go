package git

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Timeouts. git is normally instant; these exist so that a network filesystem
// or a lock held by another process degrades the line rather than stalling the
// footer (§5.1).
const (
	topLevelTimeout = 2 * time.Second
	statusTimeout   = 3 * time.Second
)

// Read returns the repository state for cwd. repoHint is the name Claude Code
// already knows, preferred over the directory basename because it is what the
// user calls the project.
//
// This reader is uncached: the caching service with its TTLs is a separate
// concern and arrives with the other external readers. Until then, render
// pays for one git invocation.
func Read(cwd, repoHint string) State {
	if cwd == "" {
		return State{}
	}
	top, err := run(topLevelTimeout, cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return State{}
	}

	var s State
	s.Repo = repoHint
	if s.Repo == "" {
		s.Repo = filepath.Base(strings.TrimSpace(top))
	}

	out, err := run(statusTimeout, cwd, "status", "--porcelain=v2", "--branch")
	if err != nil {
		return s
	}
	Parse(out, &s)
	return s
}

// Parse reads `git status --porcelain=v2 --branch` output into s. Split out
// from Read so the format can be tested against fixtures without a repository.
func Parse(out string, s *State) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSuffix(line, "\r")
		switch {
		case strings.HasPrefix(line, "# branch.head "):
			s.Branch = line[len("# branch.head "):]
		case strings.HasPrefix(line, "# branch.oid "):
			oid := line[len("# branch.oid "):]
			if len(oid) > 7 {
				oid = oid[:7]
			}
			s.OID = oid
		case strings.HasPrefix(line, "# branch.ab "):
			fields := strings.Split(line, " ")
			if len(fields) >= 4 {
				// "+2 -3": ahead of upstream by 2, behind by 3.
				if a, err := strconv.Atoi(fields[2]); err == nil {
					s.Ahead = a
				}
				if b, err := strconv.Atoi(fields[3]); err == nil {
					s.Behind = -b
				}
			}
		case strings.HasPrefix(line, "?"):
			s.Untracked++
		case strings.HasPrefix(line, "u "):
			s.Conflict++
		case strings.HasPrefix(line, "1") || strings.HasPrefix(line, "2"):
			fields := strings.Split(line, " ")
			if len(fields) < 2 || len(fields[1]) < 2 {
				continue
			}
			// The XY field: staged state and worktree state.
			if fields[1][0] != '.' {
				s.Staged++
			}
			if fields[1][1] != '.' {
				s.Unstaged++
			}
		}
	}
	// A detached HEAD has no branch name worth printing; the short oid is the
	// thing that identifies where you are.
	if s.Branch == "(detached)" {
		if s.OID != "" {
			s.Branch = s.OID
		} else {
			s.Branch = "detached"
		}
	}
}

func run(timeout time.Duration, cwd string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", cwd}, args...)...).Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}
