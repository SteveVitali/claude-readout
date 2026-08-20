package cache_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
)

func TestPutGetRoundTrips(t *testing.T) {
	s := cache.NewDir(t.TempDir())
	if err := s.Put("git-abc", []byte(`{"branch":"main"}`)); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, ok := s.Get("git-abc", time.Minute)
	if !ok || string(got) != `{"branch":"main"}` {
		t.Fatalf("Get = %q, %v; want the value back", got, ok)
	}
}

// An entry is fresh strictly inside its TTL and a miss at or past it. The
// clock is injected because a TTL test that sleeps is a slow flaky test.
func TestTTL(t *testing.T) {
	now := time.Unix(1_787_200_000, 0)
	dir := t.TempDir()
	s := cache.NewDir(dir).WithClock(func() time.Time { return now })
	if err := s.Put("k", []byte("v")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	// Pin the entry's mtime: the value was written "now".
	if err := os.Chtimes(s.Path("k"), now, now); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}

	for _, tc := range []struct {
		name  string
		after time.Duration
		ttl   time.Duration
		want  bool
	}{
		{"fresh", 0, 3 * time.Second, true},
		{"just inside the ttl", 2999 * time.Millisecond, 3 * time.Second, true},
		{"exactly at the ttl", 3 * time.Second, 3 * time.Second, false},
		{"expired", time.Hour, 3 * time.Second, false},
		{"a zero ttl never hits", 0, 0, false},
		{"a negative ttl never hits", 0, -time.Second, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at := now.Add(tc.after)
			s := cache.NewDir(dir).WithClock(func() time.Time { return at })
			if _, ok := s.Get("k", tc.ttl); ok != tc.want {
				t.Fatalf("Get after %v with ttl %v = %v; want %v", tc.after, tc.ttl, ok, tc.want)
			}
		})
	}
}

// Peek is what doctor reports staleness from: it answers regardless of age and
// says how old the answer is.
func TestPeekReportsAge(t *testing.T) {
	now := time.Unix(1_787_200_000, 0)
	s := cache.NewDir(t.TempDir()).WithClock(func() time.Time { return now.Add(4 * time.Hour) })
	if err := s.Put("renewal", []byte("19")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := os.Chtimes(s.Path("renewal"), now, now); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}

	e, ok := s.Peek("renewal")
	if !ok {
		t.Fatal("Peek missed an entry that exists")
	}
	if string(e.Data) != "19" {
		t.Fatalf("Peek data = %q; want 19", e.Data)
	}
	if e.Age != 4*time.Hour {
		t.Fatalf("Peek age = %v; want 4h", e.Age)
	}
	if _, ok := s.Get("renewal", 6*time.Hour); !ok {
		t.Fatal("a four-hour-old entry should still be fresh against a six-hour TTL")
	}
}

// A clock that jumps backwards must not make every entry look stale — that
// would re-run every reader on every render until the clock caught up.
func TestFutureEntryIsNotStale(t *testing.T) {
	now := time.Unix(1_787_200_000, 0)
	s := cache.NewDir(t.TempDir()).WithClock(func() time.Time { return now })
	if err := s.Put("k", []byte("v")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := os.Chtimes(s.Path("k"), now.Add(time.Hour), now.Add(time.Hour)); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}
	e, ok := s.Peek("k")
	if !ok || e.Age != 0 {
		t.Fatalf("Peek age = %v, %v; want 0 for an entry from the future", e.Age, ok)
	}
}

func TestMissesAreQuiet(t *testing.T) {
	s := cache.NewDir(t.TempDir())
	if _, ok := s.Get("never-written", time.Minute); ok {
		t.Fatal("Get hit on a key that was never written")
	}
	if _, ok := s.Peek("never-written"); ok {
		t.Fatal("Peek hit on a key that was never written")
	}
}

// A nil *Store is a cache that always misses, so a caller with no cache needs
// no branch of its own.
func TestNilStoreIsUsable(t *testing.T) {
	var s *cache.Store
	if _, ok := s.Get("k", time.Minute); ok {
		t.Fatal("a nil store hit")
	}
	if _, ok := s.Peek("k"); ok {
		t.Fatal("a nil store peeked")
	}
	if err := s.Put("k", []byte("v")); err == nil {
		t.Fatal("Put on a nil store should report that there is no cache")
	}
	s.Remove("k")
	if s.Path("k") != "" || s.Root() != "" {
		t.Fatal("a nil store should have no paths")
	}
	if s.WithClock(time.Now) != nil {
		t.Fatal("WithClock on a nil store should stay nil")
	}
}

// A cache directory that cannot be created costs the caller its cache and
// nothing else.
func TestUnwritableDirDegrades(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	if runtime.GOOS == "windows" {
		// Chmod only toggles the read-only bit there, which does not stop a
		// directory from being written to; there is no unwritable state to set up.
		t.Skip("directory permissions are not modelled this way on Windows")
	}
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	t.Cleanup(func() { os.Chmod(parent, 0o700) })

	s := cache.NewDir(filepath.Join(parent, "claude-readout"))
	if err := s.Put("k", []byte("v")); err == nil {
		t.Fatal("Put into an unwritable directory should report the error")
	}
	if _, ok := s.Get("k", time.Minute); ok {
		t.Fatal("Get should miss when nothing could be written")
	}
}

// The write is atomic, so a reader racing a writer sees one whole value or the
// other and never a torn one. Run under -race, this is also the concurrency
// test for the store itself.
func TestConcurrentReadersNeverSeeATornWrite(t *testing.T) {
	s := cache.NewDir(t.TempDir())
	const (
		writers = 4
		rounds  = 60
	)
	values := [][]byte{
		[]byte(strings.Repeat("a", 4096)),
		[]byte(strings.Repeat("b", 4096)),
	}
	if err := s.Put("k", values[0]); err != nil {
		t.Fatalf("Put: %v", err)
	}

	var wg sync.WaitGroup
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < rounds; i++ {
				if err := s.Put("k", values[(w+i)%len(values)]); err != nil {
					t.Errorf("Put: %v", err)
					return
				}
			}
		}(w)
	}
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < rounds; i++ {
				got, ok := s.Get("k", time.Minute)
				if !ok {
					continue // a miss is allowed; a torn read is not
				}
				if string(got) != string(values[0]) && string(got) != string(values[1]) {
					t.Errorf("torn read: %d bytes, %q…", len(got), got[:min(8, len(got))])
					return
				}
			}
		}()
	}
	wg.Wait()

	// The temporary files Put creates are all cleaned up.
	entries, err := os.ReadDir(s.Root())
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Errorf("left a temporary file behind: %s", e.Name())
		}
	}
}

func TestRemove(t *testing.T) {
	s := cache.NewDir(t.TempDir())
	if err := s.Put("k", []byte("v")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	s.Remove("k")
	if _, ok := s.Peek("k"); ok {
		t.Fatal("Remove left the entry behind")
	}
	s.Remove("k") // removing what is not there is not an error
}

// A key is built from user data — a session id, a working directory, a command
// — so it has to stay a single harmless filename.
func TestKeySanitises(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"renewal", "renewal"},
		{"git-abc123", "git-abc123"},
		{"UPPER", "upper"},
		{"../../etc/passwd", "_._etc_passwd"},
		{"a/b", "a_b"},
		{"a\x00b", "a_b"},
		{"..", "unnamed"},
		{"", "unnamed"},
		{"branch feature/thing", "branch_feature_thing"},
	} {
		if got := cache.Key(tc.in); got != tc.want {
			t.Errorf("Key(%q) = %q; want %q", tc.in, got, tc.want)
		}
	}
	if got := cache.Key(strings.Repeat("x", 500)); len(got) > 120 {
		t.Errorf("Key did not bound a long key: %d bytes", len(got))
	}
	if got := cache.Key("git", "session", "hash"); got != "git-session-hash" {
		t.Errorf("Key parts = %q; want git-session-hash", got)
	}
}

// A key that tries to escape must land inside the cache directory anyway.
func TestKeyCannotEscapeTheCacheDirectory(t *testing.T) {
	dir := t.TempDir()
	s := cache.NewDir(filepath.Join(dir, "cache"))
	if err := s.Put("../../escaped", []byte("v")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "escaped")); err == nil {
		t.Fatal("a key escaped the cache directory")
	}
	if _, ok := s.Get("../../escaped", time.Minute); !ok {
		t.Fatal("the sanitised key should still round-trip")
	}
}

// New resolves $XDG_CACHE_HOME, then ~/.cache, and gives up rather than
// guessing when there is neither.
func TestNewResolvesTheCacheDirectory(t *testing.T) {
	env := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	if got := cache.New(env(map[string]string{"XDG_CACHE_HOME": "/xdg"}), "/home/u").Root(); got != filepath.Join("/xdg", "claude-readout") {
		t.Errorf("XDG_CACHE_HOME ignored: %q", got)
	}
	if got := cache.New(env(nil), "/home/u").Root(); got != filepath.Join("/home/u", ".cache", "claude-readout") {
		t.Errorf("home fallback wrong: %q", got)
	}
	if got := cache.New(env(map[string]string{"XDG_CACHE_HOME": ""}), "/home/u").Root(); got != filepath.Join("/home/u", ".cache", "claude-readout") {
		t.Errorf("an empty XDG_CACHE_HOME should fall back to ~/.cache: %q", got)
	}
}

// Nothing else ever removes an entry and the keys are open-ended — one per
// session per directory for git alone — so the directory has to be bounded
// somewhere.
func TestSweepRemovesDeadEntries(t *testing.T) {
	now := time.Unix(1_787_200_000, 0)
	dir := t.TempDir()
	s := cache.NewDir(dir).WithClock(func() time.Time { return now })

	age := func(name string, d time.Duration) {
		t.Helper()
		at := now.Add(-d)
		if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"fresh", "ancient"} {
		if err := s.Put(name, []byte("v")); err != nil {
			t.Fatal(err)
		}
	}
	age("fresh", time.Hour)
	age("ancient", 8*24*time.Hour)

	// Two leftovers from processes that died between CreateTemp and Rename.
	for _, name := range []string{".tmp-recent", ".tmp-abandoned"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	age(".tmp-recent", time.Minute)
	age(".tmp-abandoned", 2*time.Hour)

	s.SweepDaily(cache.DefaultMaxAge)

	for _, tc := range []struct {
		name string
		want bool
	}{
		{"fresh", true},
		{"ancient", false},
		{".tmp-recent", true},
		{".tmp-abandoned", false},
	} {
		_, err := os.Stat(filepath.Join(dir, tc.name))
		if got := err == nil; got != tc.want {
			t.Errorf("%s exists = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// At most once a day, because the walk is not free and the entries it removes
// have been dead for a week already.
func TestSweepRunsAtMostDaily(t *testing.T) {
	// Relative to the real clock, not to a fixed instant: the sentinel this
	// test is about is a real file, and its age is measured against the
	// filesystem's own timestamps. A frozen "now" drifts away from those by a
	// day for every day that passes, and the test starts failing on a date
	// rather than on a change.
	now := time.Now()
	dir := t.TempDir()
	clockAt := func(at time.Time) *cache.Store {
		return cache.NewDir(dir).WithClock(func() time.Time { return at })
	}

	s := clockAt(now)
	if err := s.Put("ancient", []byte("v")); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "ancient"), old, old); err != nil {
		t.Fatal(err)
	}
	s.SweepDaily(cache.DefaultMaxAge)

	// A second dead entry arrives; the sweep that just ran must not run again.
	if err := s.Put("ancient2", []byte("v")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(dir, "ancient2"), old, old); err != nil {
		t.Fatal(err)
	}
	clockAt(now.Add(time.Hour)).SweepDaily(cache.DefaultMaxAge)
	if _, err := os.Stat(filepath.Join(dir, "ancient2")); err != nil {
		t.Errorf("the sweep ran twice within a day")
	}

	// A day later it does.
	clockAt(now.Add(25 * time.Hour)).SweepDaily(cache.DefaultMaxAge)
	if _, err := os.Stat(filepath.Join(dir, "ancient2")); err == nil {
		t.Errorf("the sweep did not run after a day")
	}
}

// A sweep must never be the reason a render fails, and a store with no
// directory has nothing to sweep.
func TestSweepIsHarmlessWithoutADirectory(t *testing.T) {
	var nilStore *cache.Store
	nilStore.SweepDaily(cache.DefaultMaxAge)
	cache.NewDir(filepath.Join(t.TempDir(), "never-created")).SweepDaily(cache.DefaultMaxAge)
}
