package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/claudeconf"
	"github.com/SteveVitali/claude-readout/internal/git"
)

// sandbox is a whole pretend machine: its own home, config and cache
// directories, and a working directory that is not a repository. Nothing here
// touches the developer's real ~/.claude.json, ~/.config or ~/.cache.
type sandbox struct {
	home, config, cacheDir, cwd string
}

func newSandbox(t *testing.T) sandbox {
	t.Helper()
	root := t.TempDir()
	s := sandbox{
		home:     filepath.Join(root, "home"),
		config:   filepath.Join(root, "config"),
		cacheDir: filepath.Join(root, "cache"),
		cwd:      filepath.Join(root, "work"),
	}
	for _, d := range []string{s.home, s.config, s.cacheDir, s.cwd} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", s.home)
	// os.UserHomeDir reads USERPROFILE on Windows, so pinning HOME alone would
	// let the CI matrix's Windows job resolve paths in the real home directory.
	t.Setenv("USERPROFILE", s.home)
	t.Setenv("XDG_CONFIG_HOME", s.config)
	t.Setenv("XDG_CACHE_HOME", s.cacheDir)
	t.Setenv("NO_COLOR", "1")
	t.Setenv("CLAUDE_READOUT_WIDTH", "200")
	// The environment must not leak a config path from the developer's shell.
	t.Setenv("CLAUDE_READOUT_CONFIG", "")
	return s
}

func (s sandbox) writeConfig(t *testing.T, body string) {
	t.Helper()
	dir := filepath.Join(s.config, "claude-readout")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (s sandbox) payload() string {
	return fmt.Sprintf(`{
	  "session_id": "session-abc",
	  "model": {"id": "claude-opus-5", "display_name": "Opus"},
	  "workspace": {"current_dir": %q},
	  "context_window": {"used_percentage": 34.1, "context_window_size": 200000}
	}`, s.cwd)
}

func (s sandbox) render(t *testing.T) string {
	t.Helper()
	var out bytes.Buffer
	if code := run([]string{"render"}, strings.NewReader(s.payload()), &out, io.Discard); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	return out.String()
}

func (s sandbox) entries(t *testing.T) []string {
	t.Helper()
	des, err := os.ReadDir(filepath.Join(s.cacheDir, cache.Dir))
	if err != nil {
		return nil
	}
	var names []string
	for _, d := range des {
		names = append(names, d.Name())
	}
	return names
}

// The whole point of the ticket, end to end: the second render in the same few
// seconds does no work at all. At T1 an end-to-end render cost ~12 ms, almost
// all of it one git invocation per frame.
func TestRenderCachesItsExternalReaders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the custom-segment fixture is POSIX shell")
	}
	s := newSandbox(t)
	log := filepath.Join(t.TempDir(), "runs")
	s.writeConfig(t, fmt.Sprintf(`
[[segment]]
kind = "context"
zone = "R"

[[segment]]
kind = "custom"
zone = "R"
rank = 95
command = 'echo run >> %s; echo session-1'
timeout_ms = 500
cache_ttl_s = 60
`, log))

	first := s.render(t)
	if !strings.Contains(first, "session-1") {
		t.Fatalf("line = %q, want the custom segment's output", first)
	}
	second := s.render(t)
	if second != first {
		t.Errorf("second render = %q, want the same line as the first (%q)", second, first)
	}

	// The command ran once for two renders.
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("the custom command never ran: %v", err)
	}
	if n := strings.Count(string(b), "run\n"); n != 1 {
		t.Errorf("the custom command ran %d times for two renders; want 1", n)
	}

	// And every reader left its own explicitly-named entry behind.
	names := s.entries(t)
	want := map[string]bool{
		git.CacheKey(git.Request{Cwd: s.cwd, SessionID: "session-abc"}): false,
		claudeconf.CacheKey: false,
	}
	custom := 0
	for _, n := range names {
		if _, ok := want[n]; ok {
			want[n] = true
		}
		if strings.HasPrefix(n, "custom-") {
			custom++
		}
	}
	for key, found := range want {
		if !found {
			t.Errorf("no cache entry named %q; got %v", key, names)
		}
	}
	if custom != 1 {
		t.Errorf("found %d custom entries in %v; want 1", custom, names)
	}
}

// The renewal reader caches "not knowable" too: a machine with no
// ~/.claude.json must not re-read it on every frame to be told nothing.
func TestRenderCachesTheUnknownRenewal(t *testing.T) {
	s := newSandbox(t)
	s.render(t)

	data, err := os.ReadFile(filepath.Join(s.cacheDir, cache.Dir, claudeconf.CacheKey))
	if err != nil {
		t.Fatalf("the renewal answer was not cached: %v", err)
	}
	if string(data) != `{"days":null}` {
		t.Errorf("renewal entry = %s, want the cached unknown", data)
	}
}

// Writes stay inside $XDG_CACHE_HOME/claude-readout/ (invariant 12). render
// writes nothing anywhere else — not in the home directory, not in the config
// directory, not in the directory it is describing.
func TestRenderWritesOnlyInsideTheCacheDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the custom-segment fixture is POSIX shell")
	}
	s := newSandbox(t)
	s.writeConfig(t, `
[[segment]]
kind = "custom"
zone = "R"
command = "echo hello"
timeout_ms = 500
cache_ttl_s = 10
`)
	before := tree(t, s.home, s.config, s.cwd)
	s.render(t)
	after := tree(t, s.home, s.config, s.cwd)

	if before != after {
		t.Errorf("render touched something outside the cache directory:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if len(s.entries(t)) == 0 {
		t.Error("nothing was cached at all, so this proves nothing")
	}
}

// A cache directory that cannot be written costs a fork per render and nothing
// else: the line still renders.
func TestRenderSurvivesAnUnwritableCache(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	if runtime.GOOS == "windows" {
		// Chmod only toggles the read-only bit there, which does not stop a
		// directory from being written to; there is no unwritable state to set up.
		t.Skip("directory permissions are not modelled this way on Windows")
	}
	s := newSandbox(t)
	if err := os.Chmod(s.cacheDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(s.cacheDir, 0o700) })

	if got := s.render(t); !strings.Contains(got, "Opus") {
		t.Errorf("line = %q, want a rendered line despite the unwritable cache", got)
	}
}

// A stale entry from a previous build must never crash the renderer.
func TestRenderSurvivesACorruptCache(t *testing.T) {
	s := newSandbox(t)
	dir := filepath.Join(s.cacheDir, cache.Dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		git.CacheKey(git.Request{Cwd: s.cwd, SessionID: "session-abc"}),
		claudeconf.CacheKey,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{not json at all"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.render(t); !strings.Contains(got, "Opus") {
		t.Errorf("line = %q, want a rendered line despite the corrupt entries", got)
	}
}

// The cached git state is the one the line is drawn from — including its
// absence, which is what a plain directory looks like.
func TestGitStateRoundTripsThroughTheCache(t *testing.T) {
	s := newSandbox(t)
	s.render(t)

	name := git.CacheKey(git.Request{Cwd: s.cwd, SessionID: "session-abc"})
	data, err := os.ReadFile(filepath.Join(s.cacheDir, cache.Dir, name))
	if err != nil {
		t.Fatalf("the git answer was not cached: %v", err)
	}
	var state git.State
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("the cached git entry does not decode: %v (%s)", err, data)
	}
	if state != (git.State{}) {
		t.Errorf("cached state = %+v, want the zero value for a directory that is not a repository", state)
	}
}

// tree is a stable listing of a set of directories: names, sizes and
// modification times, so "nothing was touched" is a comparison rather than a
// guess.
func tree(t *testing.T, dirs ...string) string {
	t.Helper()
	var b strings.Builder
	for _, dir := range dirs {
		err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			fmt.Fprintf(&b, "%s %d %s\n", path, info.Size(), info.ModTime().Format(time.RFC3339Nano))
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

// The cache is bounded: one entry per session per directory would otherwise
// accumulate in the user's home for as long as the program is installed.
func TestRenderSweepsTheCache(t *testing.T) {
	s := newSandbox(t)
	dir := filepath.Join(s.cacheDir, cache.Dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	dead := filepath.Join(dir, "git-old-session-deadbeef")
	if err := os.WriteFile(dead, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(dead, old, old); err != nil {
		t.Fatal(err)
	}

	if got := s.render(t); !strings.Contains(got, "Opus") {
		t.Fatalf("line = %q", got)
	}

	if _, err := os.Stat(dead); err == nil {
		t.Error("a week-old entry survived the sweep")
	}
	// This render's own entries are not swept out from under it.
	live := git.CacheKey(git.Request{Cwd: s.cwd, SessionID: "session-abc"})
	if _, err := os.Stat(filepath.Join(dir, live)); err != nil {
		t.Errorf("the sweep removed a live entry: %v", err)
	}
}
