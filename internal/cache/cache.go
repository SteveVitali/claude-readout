// Package cache is the one place this program writes to disk on the hot path.
//
// §5.1 gives it its reason to exist: the status line re-renders on every UI
// event, so anything expensive — a `git status`, a font file, a terminal that
// has to be asked what colour it is — is computed once and cached to
// `$XDG_CACHE_HOME/claude-readout/` with an explicit TTL. The TTL is named by
// the reader, not by the store, because how long an answer stays true is a
// property of the question: a repository changes every few seconds, a
// subscription renewal date every few hours, a font almost never.
//
// Three properties the callers depend on:
//
//   - **Atomic.** An entry is written to a temporary file and renamed into
//     place, so a concurrent reader sees either the old value or the new one
//     and never a half-written one. Two `claude-readout render` processes
//     racing on the same key is the normal case, not the exotic one.
//   - **Silent.** Nothing here can fail a render. An unwritable cache
//     directory, a corrupt entry, a cache that does not exist at all: every
//     one of them is a miss, and a miss just means the reader does its work.
//   - **Nil-safe.** A *Store may be nil, which is a cache that always misses.
//     That is what lets a test or a benchmark run the readers with no cache at
//     all without a branch at every call site.
package cache

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SteveVitali/claude-readout/internal/caps"
)

// Dir is the subdirectory of the user's cache directory that belongs to us.
const Dir = "claude-readout"

// Store is a directory of cache entries. The zero value is not usable; use New
// or NewDir.
type Store struct {
	dir string
	// now is the clock freshness is measured against. Injected so a TTL test
	// does not have to sleep.
	now func() time.Time
}

// New resolves the cache directory from the environment: `$XDG_CACHE_HOME`, or
// `~/.cache` when it is unset, plus `claude-readout/`. The directory is not
// created until something is written, so a render that only reads never leaves
// a trace.
func New(env caps.Env, home string) *Store {
	if env == nil {
		env = caps.OSEnv
	}
	base, ok := env("XDG_CACHE_HOME")
	if !ok || base == "" {
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		if home == "" {
			// No home and no XDG variable: there is nowhere this user's cache
			// could legitimately live, and inventing a path would write
			// somewhere surprising. Run without a cache instead.
			return nil
		}
		base = filepath.Join(home, ".cache")
	}
	return NewDir(filepath.Join(base, Dir))
}

// NewDir is a store rooted at an explicit directory. Tests use it; so does any
// caller that has already resolved the path.
func NewDir(dir string) *Store {
	if dir == "" {
		return nil
	}
	return &Store{dir: dir, now: time.Now}
}

// WithClock returns a copy of s that measures freshness against now. The
// caller's clock is the same seam the renderer uses for reset countdowns, so a
// test can pin both to the same instant.
func (s *Store) WithClock(now func() time.Time) *Store {
	if s == nil || now == nil {
		return s
	}
	c := *s
	c.now = now
	return &c
}

// Path is where the entry for key lives, whether or not it exists. doctor
// prints it; nothing else should need it.
func (s *Store) Path(key string) string {
	if s == nil {
		return ""
	}
	return filepath.Join(s.dir, Key(key))
}

// Root is the cache directory. Empty when there is no cache.
func (s *Store) Root() string {
	if s == nil {
		return ""
	}
	return s.dir
}

// Entry is a cached value and how old it is.
type Entry struct {
	Data []byte
	// Age is how long ago the entry was written. It is what lets doctor say
	// "this answer is four hours old" rather than only "cached".
	Age time.Duration
}

// Get returns the entry for key when it exists and is younger than ttl.
//
// A ttl of zero or less is always a miss, which is how `cache_ttl_s = 0`
// spells "do not cache this" without a special case anywhere else.
func (s *Store) Get(key string, ttl time.Duration) ([]byte, bool) {
	if ttl <= 0 {
		return nil, false
	}
	e, ok := s.Peek(key)
	if !ok || e.Age >= ttl {
		return nil, false
	}
	return e.Data, true
}

// Peek returns the entry for key regardless of age. It exists for doctor,
// which reports staleness rather than hiding it, and for a reader that would
// rather serve a stale answer than none.
func (s *Store) Peek(key string) (Entry, bool) {
	if s == nil {
		return Entry{}, false
	}
	p := s.Path(key)
	fi, err := os.Stat(p)
	if err != nil || fi.IsDir() {
		return Entry{}, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return Entry{}, false
	}
	age := s.now().Sub(fi.ModTime())
	if age < 0 {
		// A clock that moved backwards, or a file written by a machine whose
		// clock is ahead. Treat it as brand new rather than as infinitely
		// stale: the alternative re-runs every reader on every render.
		age = 0
	}
	return Entry{Data: data, Age: age}, true
}

// Put writes data under key, atomically: a temporary file in the same
// directory, then a rename. Every error is returned for the caller that wants
// to log it and safely ignored by the caller that does not — a cache that
// cannot be written is a cache that always misses, not a failed render.
func (s *Store) Put(key string, data []byte) error {
	if s == nil {
		return errors.New("cache: no cache directory")
	}
	// 0700: cache entries carry the shape of the user's work — repository
	// names, branch names, the output of their own commands — and nothing here
	// is anyone else's business.
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // no-op once the rename has succeeded

	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	// Rename is atomic within a directory on every filesystem this program
	// targets, which is what makes a torn read impossible.
	return replace(tmp, s.Path(key))
}

// replace renames tmp over dst, retrying briefly.
//
// The retry is Windows. There, a rename over a file another process holds open
// fails outright with "Access is denied" rather than replacing it — and two
// `claude-readout render` processes racing on the same key is the normal case
// (§5.1: the status line re-renders on every UI event), so the loser is a
// reader that has this exact entry open. POSIX has no such rule and this loop
// never runs a second time there.
//
// The budget is deliberately tiny. A failed Put is a cache miss, which is only
// ever a reader doing its work again; a render that blocks is invariant 5.
// Whoever holds the file open is doing a single ReadFile of a few kilobytes,
// so the contention lasts microseconds and a few short sleeps clear it.
func replace(tmp, dst string) error {
	err := os.Rename(tmp, dst)
	for backoff := renameBackoff; err != nil && backoff <= maxRenameBackoff; backoff *= 2 {
		time.Sleep(backoff)
		err = os.Rename(tmp, dst)
	}
	return err
}

// renameBackoff is the first wait and maxRenameBackoff the last, so the ladder
// is 0.5 + 1 + 2 + 4 ms: five attempts over about eight milliseconds.
//
// That is a lot next to invariant 5's ten, and it is the right trade anyway.
// The sleeping only ever happens after a rename has already been refused,
// which on this program's hot path means another render process is reading the
// entry this one just recomputed. Losing the write there costs the *next*
// render a `git status` — tens of milliseconds — so a few spent waiting is the
// cheaper of the two. An uncontended Put never sleeps at all, which is what
// the benchmark measures.
const (
	renameBackoff    = 500 * time.Microsecond
	maxRenameBackoff = 4 * time.Millisecond
)

// sweepKey is the entry whose age says when the last sweep happened. It is an
// ordinary entry, which is what keeps "at most once a day" true across
// processes without a lock.
const sweepKey = "last-sweep"

// SweepDaily deletes entries older than maxAge, at most once a day.
//
// Nothing else ever removes an entry, and the keys are open-ended — one per
// session per directory for git alone — so without this the directory grows
// for as long as the program is installed. Every TTL in the program is hours
// at most, so anything older than maxAge is certainly dead.
//
// The common case costs one stat: the sentinel is younger than a day and the
// call returns. Callers should still run it *after* writing their output —
// tidying is never worth a frame of latency.
func (s *Store) SweepDaily(maxAge time.Duration) {
	if s == nil {
		return
	}
	if _, ok := s.Get(sweepKey, sweepEvery); ok {
		return
	}
	// Written before the walk, not after: if the sweep fails halfway through
	// on a directory we cannot read, retrying it on every render is worse than
	// waiting another day.
	if err := s.Put(sweepKey, nil); err != nil {
		return
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	now := s.now()
	for _, e := range entries {
		if e.Name() == sweepKey || e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		age := now.Sub(info.ModTime())
		if strings.HasPrefix(e.Name(), ".tmp-") {
			// A temporary file this old belongs to a process that died
			// between CreateTemp and Rename.
			if age > time.Hour {
				os.Remove(filepath.Join(s.dir, e.Name()))
			}
			continue
		}
		if age > maxAge {
			os.Remove(filepath.Join(s.dir, e.Name()))
		}
	}
}

// sweepEvery is how often a sweep is worth doing, and DefaultMaxAge is how old
// an entry has to be to be certainly dead: the longest TTL in the program is
// six hours.
const (
	sweepEvery    = 24 * time.Hour
	DefaultMaxAge = 7 * 24 * time.Hour
)

// Remove deletes the entry for key. A missing entry is not an error.
func (s *Store) Remove(key string) {
	if s == nil {
		return
	}
	os.Remove(s.Path(key))
}

// Key makes a filename out of the parts of a cache key.
//
// Keys are named explicitly by their readers — "git-<session>-<cwd hash>",
// "renewal", "custom-<command hash>" — and this is the guard that keeps a name
// built from user data (a session id, a branch, a command) from escaping the
// cache directory or colliding with the temporary files Put creates. Anything
// outside [a-z0-9._-] becomes "_", "." and ".." are neutralised, and the
// result is bounded.
func Key(parts ...string) string {
	joined := strings.Join(parts, "-")
	var b strings.Builder
	b.Grow(len(joined))
	for _, r := range joined {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			// Case-folded: two keys differing only in case would be the same
			// file on macOS and Windows and different files on Linux, and a
			// cache that behaves differently per platform is a bug waiting for
			// a bug report.
			b.WriteRune(r + ('a' - 'A'))
		case r == '.':
			b.WriteRune('.')
		default:
			b.WriteRune('_')
		}
	}
	key := b.String()
	// A leading dot would collide with Put's ".tmp-*" files and with the
	// convention that dotfiles are ours, not entries.
	key = strings.TrimLeft(key, ".")
	for strings.Contains(key, "..") {
		key = strings.ReplaceAll(key, "..", ".")
	}
	if key == "" {
		key = "unnamed"
	}
	if len(key) > maxKeyLen {
		key = key[:maxKeyLen]
	}
	return key
}

// maxKeyLen keeps a key inside the shortest filename limit this program
// targets (255 bytes on ext4, APFS and NTFS alike), with room to spare.
const maxKeyLen = 120
