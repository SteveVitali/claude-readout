package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
)

// Timeouts. git is normally instant; these exist so that a network filesystem
// or a lock held by another process degrades the line rather than stalling the
// footer (§5.1).
const (
	topLevelTimeout = 2 * time.Second
	statusTimeout   = 3 * time.Second
)

// DefaultTTL is how long a repository's state is assumed to hold. The status
// line re-renders far more often than a repository changes, and three seconds
// is short enough that a commit shows up before you have finished looking at
// the footer — the value the reference implementation settled on.
const DefaultTTL = 3 * time.Second

// Request is what identifies a read: where to look, what to call the
// repository, and whose session is asking.
type Request struct {
	// Cwd is the directory to describe. Empty means there is nothing to say.
	Cwd string
	// RepoHint is the name Claude Code already knows, preferred over the
	// directory basename because it is what the user calls the project.
	RepoHint string
	// SessionID keys the cache alongside Cwd. A session without an id must not
	// inherit another one's cached branch.
	SessionID string
}

// Reader reads repository state, through a cache.
//
// The zero Reader works and is uncached: it forks git on every call. That is
// the shape tests and benchmarks want; `render` builds one with a cache.
type Reader struct {
	// Cache is where answers are kept. nil runs uncached.
	Cache *cache.Store
	// TTL is how long a cached answer is used for. Zero means DefaultTTL; a
	// negative TTL disables the cache without removing it, which is what
	// `doctor` wants when it is reporting on the real repository rather than
	// on what the cache remembers.
	TTL time.Duration
	// Run executes git. nil means the real one. It is injected so the parser
	// and the caching can be tested without a repository on disk.
	Run func(timeout time.Duration, cwd string, args ...string) (string, error)
}

// Read returns the repository state for the request, from the cache when it is
// fresh and from git otherwise. Every failure — no git on PATH, not a
// repository, a timeout, an unreadable cache — is the same answer: the least
// state we can honestly claim.
func (r Reader) Read(req Request) State {
	if req.Cwd == "" {
		return State{}
	}
	key := CacheKey(req)
	if data, ok := r.Cache.Get(key, r.ttl()); ok {
		var s State
		if json.Unmarshal(data, &s) == nil {
			// The hint can change between renders — Claude Code learns the
			// repository name after the first payload — and it is the caller's
			// answer, not the cache's.
			if req.RepoHint != "" {
				s.Repo = req.RepoHint
			}
			return s
		}
		// A corrupt entry is a miss, and one that is about to be overwritten.
	}

	s := r.read(req)
	if data, err := json.Marshal(s); err == nil {
		// A cache that cannot be written costs a fork on the next render and
		// nothing else.
		_ = r.Cache.Put(key, data)
	}
	return s
}

func (r Reader) ttl() time.Duration {
	if r.TTL == 0 {
		return DefaultTTL
	}
	return r.TTL
}

// read is the uncached read: the git invocations and the parse.
//
// A git invocation costs ~5 ms — measured, on a warm page cache, and it is the
// entire cost of this reader — so the order here matters. `status` answers
// both "is this a repository at all?" and everything the line shows, so it is
// the one invocation we always pay for. The toplevel is a second fork for one
// thing only: the repository's name when Claude Code did not tell us it, which
// in practice it does.
func (r Reader) read(req Request) State {
	run := r.Run
	if run == nil {
		run = runGit
	}
	out, err := run(statusTimeout, req.Cwd, "status", "--porcelain=v2", "--branch")
	if err != nil {
		return State{}
	}

	var s State
	s.Repo = req.RepoHint
	if s.Repo == "" {
		if top, err := run(topLevelTimeout, req.Cwd, "rev-parse", "--show-toplevel"); err == nil {
			s.Repo = filepath.Base(strings.TrimSpace(top))
		}
	}
	Parse(out, &s)
	return s
}

// CacheKey names the entry for a request: the session and the directory, both,
// because a session without an id must not inherit another directory's cached
// branch and two sessions in the same directory are looking at the same
// repository from different windows.
//
// The directory is hashed rather than spelled out: a path is not a filename,
// and a hash keeps the key one bounded, harmless token.
func CacheKey(req Request) string {
	session := req.SessionID
	if session == "" {
		session = "x"
	}
	sum := sha256.Sum256([]byte(req.Cwd))
	return cache.Key("git", session, hex.EncodeToString(sum[:8]))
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

func runGit(timeout time.Duration, cwd string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", cwd}, args...)...)
	// By default `git status` holds .git/index.lock while it scans, so that it
	// can save what it learned. Killed at the timeout, it leaves the lock
	// behind, and every later commit or merge in that repository fails until
	// somebody deletes the file. An environment variable rather than
	// --no-optional-locks: a git too old for it (before 2.15) ignores it.
	cmd.Env = append(cmd.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}
