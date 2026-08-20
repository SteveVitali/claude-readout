package git_test

import (
	"os"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/git"
)

// fakeGit is a git that counts how often it was forked. The point of the cache
// is that this counter stops going up.
type fakeGit struct {
	runs   int
	status string
	err    error
}

func (f *fakeGit) run(_ time.Duration, _ string, args ...string) (string, error) {
	f.runs++
	if f.err != nil {
		return "", f.err
	}
	if args[0] == "rev-parse" {
		return "/repo/project\n", nil
	}
	return f.status, nil
}

// reads is how many uncached reads the counter represents. Without a repo hint
// a read is two forks: the status, and the toplevel for the project's name.
func (f *fakeGit) reads() int { return f.runs / 2 }

const cleanStatus = "# branch.oid abc1234567\n# branch.head main\n"

// newReader is a reader over a throwaway cache directory on the real clock:
// freshness is then a property of the entry, not of a pinned instant that
// might happen to sit either side of it.
func newReader(t *testing.T, g *fakeGit) git.Reader {
	t.Helper()
	return git.Reader{Cache: cache.NewDir(t.TempDir()), Run: g.run}
}

// The second render in the same three seconds costs no fork at all. This is
// the whole reason the package has a cache: at T1 the end-to-end render paid
// ~12 ms, almost all of it one git invocation.
func TestCacheHitSkipsTheFork(t *testing.T) {
	g := &fakeGit{status: cleanStatus}
	r := newReader(t, g)
	req := git.Request{Cwd: "/repo/project", SessionID: "s1"}

	first := r.Read(req)
	second := r.Read(req)

	if g.reads() != 1 {
		t.Errorf("git read %d times; want 1", g.reads())
	}
	if first != second {
		t.Errorf("cached read differs: %+v vs %+v", first, second)
	}
	if second.Branch != "main" {
		t.Errorf("Branch = %q, want main", second.Branch)
	}
}

// Past the TTL the repository is asked again — a commit has to show up while
// you are still looking at the footer.
func TestCacheExpires(t *testing.T) {
	g := &fakeGit{status: cleanStatus}
	now := time.Unix(1_787_200_000, 0)
	store := cache.NewDir(t.TempDir())
	req := git.Request{Cwd: "/repo/project", SessionID: "s1"}

	git.Reader{Cache: store.WithClock(func() time.Time { return now }), Run: g.run}.Read(req)
	// The entry's mtime is the real clock's, so pin it to the pretend one.
	if err := os.Chtimes(store.Path(git.CacheKey(req)), now, now); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}

	later := now.Add(git.DefaultTTL + time.Millisecond)
	git.Reader{Cache: store.WithClock(func() time.Time { return later }), Run: g.run}.Read(req)

	if g.reads() != 2 {
		t.Errorf("git read %d times; want 2 — the entry was past its TTL", g.reads())
	}
}

// A session without an id must not inherit another directory's cached branch,
// and two directories are two repositories.
func TestCacheKeyedBySessionAndDirectory(t *testing.T) {
	base := git.Request{Cwd: "/repo/project", SessionID: "s1"}
	for _, tc := range []struct {
		name string
		req  git.Request
		same bool
	}{
		{"the same request", base, true},
		{"another directory", git.Request{Cwd: "/repo/other", SessionID: "s1"}, false},
		{"another session", git.Request{Cwd: "/repo/project", SessionID: "s2"}, false},
		{"no session at all", git.Request{Cwd: "/repo/project"}, false},
		{"the repo hint is not part of the key", git.Request{Cwd: "/repo/project", SessionID: "s1", RepoHint: "x"}, true},
	} {
		if got := git.CacheKey(tc.req) == git.CacheKey(base); got != tc.same {
			t.Errorf("%s: key equality = %v, want %v", tc.name, got, tc.same)
		}
	}

	// And the keying holds end to end: a second directory forks again.
	g := &fakeGit{status: cleanStatus}
	r := newReader(t, g)
	r.Read(base)
	if got := r.Read(git.Request{Cwd: "/repo/other", SessionID: "s1"}); g.reads() != 2 {
		t.Errorf("git read %d times for two directories; want 2 (got %+v)", g.reads(), got)
	}
}

// A key is a filename, and a session id is someone else's string.
func TestCacheKeyIsASafeFilename(t *testing.T) {
	key := git.CacheKey(git.Request{Cwd: "/repo/project", SessionID: "../../evil id"})
	if key != cache.Key(key) {
		t.Errorf("CacheKey = %q, which is not a sanitised key", key)
	}
}

// The hint arrives from the payload and can change between renders; it is the
// caller's answer, not the cache's.
func TestCachedStateTakesTheFreshHint(t *testing.T) {
	g := &fakeGit{status: cleanStatus}
	r := newReader(t, g)
	r.Read(git.Request{Cwd: "/repo/project", SessionID: "s1"})

	got := r.Read(git.Request{Cwd: "/repo/project", SessionID: "s1", RepoHint: "my-project"})
	if got.Repo != "my-project" {
		t.Errorf("Repo = %q, want the fresh hint", got.Repo)
	}
	if g.runs != 2 {
		t.Errorf("git forked %d times; want the one uncached read (2 forks) and then a cache hit", g.runs)
	}
}

// "Not a repository" is an answer worth remembering: without it, every render
// in a plain directory pays a fork to be told nothing.
func TestNegativeResultIsCached(t *testing.T) {
	g := &fakeGit{err: os.ErrNotExist}
	r := newReader(t, g)
	req := git.Request{Cwd: "/not/a/repo", SessionID: "s1"}

	if got := r.Read(req); got != (git.State{}) {
		t.Errorf("Read = %+v, want the zero value", got)
	}
	g.err = nil
	g.status = cleanStatus
	if got := r.Read(req); got != (git.State{}) {
		t.Errorf("Read = %+v, want the cached zero value", got)
	}
	if g.runs != 1 {
		t.Errorf("git forked %d times; a failed status is one fork, and the second read a cache hit", g.runs)
	}
}

// A corrupt entry is a miss, not a crash — and it is replaced.
func TestCorruptEntryIsRewritten(t *testing.T) {
	g := &fakeGit{status: cleanStatus}
	store := cache.NewDir(t.TempDir())
	r := git.Reader{Cache: store, Run: g.run}
	req := git.Request{Cwd: "/repo/project", SessionID: "s1"}

	if err := store.Put(git.CacheKey(req), []byte("{not json")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if got := r.Read(req); got.Branch != "main" {
		t.Errorf("Branch = %q; a corrupt entry should have been ignored", got.Branch)
	}
	if got := r.Read(req); got.Branch != "main" || g.reads() != 1 {
		t.Errorf("the corrupt entry was not replaced: %+v after %d reads", got, g.reads())
	}
}

// A negative TTL is how a caller that wants the truth — doctor — turns the
// cache off without deleting anyone's entries.
func TestNegativeTTLBypassesTheCache(t *testing.T) {
	g := &fakeGit{status: cleanStatus}
	store := cache.NewDir(t.TempDir())
	r := git.Reader{Cache: store, TTL: -1, Run: g.run}
	req := git.Request{Cwd: "/repo/project", SessionID: "s1"}

	r.Read(req)
	r.Read(req)
	if g.reads() != 2 {
		t.Errorf("git read %d times; a negative TTL must not use the cache", g.reads())
	}
}

// No cache at all is a supported configuration: every read forks, nothing is
// written, and the answer is the same.
func TestUncachedReaderWritesNothing(t *testing.T) {
	g := &fakeGit{status: cleanStatus}
	r := git.Reader{Run: g.run}
	req := git.Request{Cwd: "/repo/project", SessionID: "s1"}

	if got := r.Read(req); got.Branch != "main" {
		t.Errorf("Branch = %q, want main", got.Branch)
	}
	r.Read(req)
	if g.reads() != 2 {
		t.Errorf("git read %d times; an uncached reader forks every time", g.reads())
	}
}

// The cached JSON is a wire format: an entry written by one build is read by
// the next.
func TestCacheWireFormatIsStable(t *testing.T) {
	g := &fakeGit{status: "# branch.oid abc1234567\n# branch.head main\n# branch.ab +1 -2\n? new.go\n"}
	store := cache.NewDir(t.TempDir())
	req := git.Request{Cwd: "/repo/project", SessionID: "s1"}
	git.Reader{Cache: store, Run: g.run}.Read(req)

	data, ok := store.Get(git.CacheKey(req), time.Minute)
	if !ok {
		t.Fatal("nothing was cached")
	}
	const want = `{"repo":"project","branch":"main","oid":"abc1234","untracked":1,"ahead":1,"behind":2}`
	if string(data) != want {
		t.Errorf("cache entry =\n%s\nwant\n%s", data, want)
	}
}

// A git invocation is ~5 ms — the entire cost of this reader — so the reader
// pays for the second one only when it has to. `status` answers both "is this
// a repository?" and everything the line shows; the toplevel is needed for one
// thing, the project's name, and Claude Code usually tells us that already.
func TestTheRepoHintSavesAFork(t *testing.T) {
	for _, tc := range []struct {
		name  string
		req   git.Request
		forks int
		repo  string
	}{
		{"with a hint", git.Request{Cwd: "/repo/project", RepoHint: "my-project"}, 1, "my-project"},
		{"without one", git.Request{Cwd: "/repo/project"}, 2, "project"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &fakeGit{status: cleanStatus}
			got := git.Reader{Run: g.run}.Read(tc.req)
			if g.runs != tc.forks {
				t.Errorf("git forked %d times, want %d", g.runs, tc.forks)
			}
			if got.Repo != tc.repo {
				t.Errorf("Repo = %q, want %q", got.Repo, tc.repo)
			}
		})
	}
}

// A directory that is not a repository costs exactly one fork to find out —
// and then, for three seconds, none at all.
func TestNonRepositoryCostsOneFork(t *testing.T) {
	g := &fakeGit{err: os.ErrNotExist}
	if got := (git.Reader{Run: g.run}).Read(git.Request{Cwd: "/tmp"}); got != (git.State{}) {
		t.Errorf("Read = %+v, want the zero value", got)
	}
	if g.runs != 1 {
		t.Errorf("git forked %d times to learn it was not a repository; want 1", g.runs)
	}
}
