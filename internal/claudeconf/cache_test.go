package claudeconf_test

import (
	"os"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/claudeconf"
)

const subscribed = `{"oauthAccount":{"subscriptionCreatedAt":"2025-03-10T12:00:00Z"}}`

// The renewal date moves once a month; reading and parsing the whole of
// ~/.claude.json on every UI event to learn that is the work the cache exists
// to skip.
func TestDaysIsCached(t *testing.T) {
	home := writeConfig(t, subscribed)
	store := cache.NewDir(t.TempDir())
	r := claudeconf.Reader{Cache: store}
	now := at(t, "2026-08-19T12:00:00Z")

	first := r.Days(home, now)
	if first == nil || *first != 22 {
		t.Fatalf("Days = %v, want 22", first)
	}

	// Take the file away: a cached answer must not depend on it any more.
	if err := os.Remove(home + "/.claude.json"); err != nil {
		t.Fatal(err)
	}
	second := r.Days(home, now)
	if second == nil || *second != 22 {
		t.Fatalf("Days = %v after the file went away; want the cached 22", second)
	}
}

// "Not knowable" is an answer too, and caching it is what stops a machine with
// no subscription record re-reading the file on every render.
func TestUnknownIsCached(t *testing.T) {
	home := t.TempDir() // no ~/.claude.json at all
	store := cache.NewDir(t.TempDir())
	r := claudeconf.Reader{Cache: store}
	now := at(t, "2026-08-19T12:00:00Z")

	if got := r.Days(home, now); got != nil {
		t.Fatalf("Days = %v, want nil", got)
	}
	data, ok := store.Get(claudeconf.CacheKey, time.Minute)
	if !ok {
		t.Fatal("the unknown answer was not cached")
	}
	if string(data) != `{"days":null}` {
		t.Errorf("cache entry = %s, want {\"days\":null}", data)
	}

	// And the cached nil is returned rather than re-derived.
	writeInto(t, home, subscribed)
	if got := r.Days(home, now); got != nil {
		t.Errorf("Days = %v; want the cached nil", got)
	}
}

func TestCacheExpires(t *testing.T) {
	home := writeConfig(t, subscribed)
	store := cache.NewDir(t.TempDir())
	now := at(t, "2026-08-19T12:00:00Z")

	if got := (claudeconf.Reader{Cache: store}).Days(home, now); got == nil || *got != 22 {
		t.Fatalf("Days = %v, want 22", got)
	}
	if err := os.Chtimes(store.Path(claudeconf.CacheKey), now, now); err != nil {
		t.Fatal(err)
	}

	// Past the TTL the file is read again — and the file now says something
	// else, which is how we can tell.
	writeInto(t, home, `{"oauthAccount":{"subscriptionCreatedAt":"2025-03-20T12:00:00Z"}}`)
	later := now.Add(claudeconf.DefaultTTL + time.Second)
	stale := store.WithClock(func() time.Time { return later })
	if got := (claudeconf.Reader{Cache: stale}).Days(home, later); got == nil || *got != 1 {
		t.Fatalf("Days = %v after the TTL, want the re-read 1", got)
	}
}

// A corrupt entry is a miss, not a crash — and it is replaced.
func TestCorruptEntryIsRewritten(t *testing.T) {
	home := writeConfig(t, subscribed)
	store := cache.NewDir(t.TempDir())
	if err := store.Put(claudeconf.CacheKey, []byte("{not json")); err != nil {
		t.Fatal(err)
	}
	now := at(t, "2026-08-19T12:00:00Z")

	if got := (claudeconf.Reader{Cache: store}).Days(home, now); got == nil || *got != 22 {
		t.Fatalf("Days = %v, want 22", got)
	}
	data, _ := store.Get(claudeconf.CacheKey, time.Minute)
	if string(data) != `{"days":22}` {
		t.Errorf("the corrupt entry was not replaced: %s", data)
	}
}

// No cache is a supported configuration: the file is read every time.
func TestUncachedReader(t *testing.T) {
	home := writeConfig(t, subscribed)
	now := at(t, "2026-08-19T12:00:00Z")
	if got := (claudeconf.Reader{}).Days(home, now); got == nil || *got != 22 {
		t.Fatalf("Days = %v, want 22", got)
	}
	writeInto(t, home, `{"oauthAccount":{"subscriptionCreatedAt":"2025-03-20T12:00:00Z"}}`)
	if got := (claudeconf.Reader{}).Days(home, now); got == nil || *got != 1 {
		t.Fatalf("Days = %v, want the re-read 1", got)
	}
}

// A negative TTL bypasses the cache without deleting it, for a caller that
// wants the truth rather than what was true.
func TestNegativeTTLBypassesTheCache(t *testing.T) {
	home := writeConfig(t, subscribed)
	store := cache.NewDir(t.TempDir())
	now := at(t, "2026-08-19T12:00:00Z")

	(claudeconf.Reader{Cache: store}).Days(home, now)
	writeInto(t, home, `{"oauthAccount":{"subscriptionCreatedAt":"2025-03-20T12:00:00Z"}}`)
	if got := (claudeconf.Reader{Cache: store, TTL: -1}).Days(home, now); got == nil || *got != 1 {
		t.Fatalf("Days = %v; a negative TTL must re-read the file", got)
	}
}

func writeInto(t *testing.T, home, body string) {
	t.Helper()
	if err := os.WriteFile(home+"/.claude.json", []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
