package doctor_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/doctor"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// A machine is a whole computer described as data: its environment, its files,
// its fonts, whether its terminal answers a probe and how wide it is.
//
// Everything the report reads is injected (see doctor.Deps), which is what
// makes a *report* testable at all. The alternative is a golden that asserts
// this laptop is still this laptop — green until someone else runs it, and
// worthless in CI on three operating systems (§12.1).
type machine struct {
	name string
	goos string
	env  map[string]string
	home string
	// files is the filesystem, by absolute path. A value beginning with
	// "@" names a fixture to serve from disk instead, relative to the repo.
	files map[string]string
	dirs  map[string][]string
	// probe is the terminal's answer to an OSC 11 query. nil means it does
	// not answer; the error is what the report prints.
	probe    *paint.RGB
	probeErr error
	// ttyWidth is what this command's own terminal measures, when it has one.
	ttyWidth int
	// claudeVersion is what `claude --version` prints. Empty means it is not
	// on PATH.
	claudeVersion string
	// missingBinary marks a path that Exists should deny.
	absent map[string]bool
	// cached is what each custom segment's last run cost, seeded into the
	// cache the way `render` would have left it — which is where the report
	// reads it from, rather than by running the command again (§8).
	cached map[string]segment.Result
	// config is the user's config.toml.
	//
	// internal/config reads the filesystem directly rather than through an
	// injected reader, so a machine that has a config file gets a real
	// temporary directory for a home — and every path in `files` written as
	// "~/…" is expanded to it. That keeps the golden free of temporary paths
	// without pretending the file is somewhere it is not: the report
	// contracts a path under the home directory to "~", which is exactly what
	// a real machine prints.
	config  string
	self    string
	payload string
}

// deps turns a machine into what Diagnose reads, plus the cache directory it
// used so a test can look at what was written to it.
func (m *machine) deps(t *testing.T) (doctor.Deps, *cache.Store) {
	t.Helper()
	store := cache.NewDir(t.TempDir())
	for command, result := range m.cached {
		if err := store.Put(segment.CustomCacheKey(command), customResult(t, result)); err != nil {
			t.Fatalf("seed cache: %v", err)
		}
	}

	env := map[string]string{}
	for k, v := range m.env {
		env[k] = v
	}
	if m.config != "" {
		// A real directory, because internal/config reads the real
		// filesystem — and this machine's home, so the report prints it as
		// "~/.config/…" rather than as a temporary path.
		m.home = t.TempDir()
		path := filepath.Join(m.home, ".config", "claude-readout", "config.toml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(m.config), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Never the developer's own config directory, whether or not this machine
	// has a file in it.
	env["XDG_CONFIG_HOME"] = filepath.Join(m.home, ".config")
	m.expandHome()

	self := m.self
	if self == "" {
		self = "/opt/bin/claude-readout"
	}
	d := doctor.Deps{
		Env:      fixedEnv(env),
		Home:     m.home,
		GOOS:     m.goos,
		ReadFile: m.readFile,
		ReadDir:  m.readDir,
		Exists:   m.exists,
		Run:      m.run,
		Cache:    store,
		TTYWidth: func() (int, bool) { return m.ttyWidth, m.ttyWidth > 0 },
		Now:      func() time.Time { return time.Unix(1_787_200_000, 0).UTC() },
		Time:     sequence(2100*time.Microsecond, 900*time.Microsecond),
		Pipeline: func() {},
		Dir:      m.home,
		Version:  "1.2.3",
		Self:     self,
	}
	if m.probe != nil || m.probeErr != nil {
		colour, err := paint.RGB{}, m.probeErr
		if m.probe != nil {
			colour = *m.probe
		}
		d.Probe = func(time.Duration) (paint.RGB, error) { return colour, err }
	}
	if m.payload != "" {
		d.Payload, d.PayloadSource = []byte(m.payload), "sample.json"
	}
	return d, store
}

// sequence hands out a fixed duration per call, so a golden report is a
// description of a machine rather than a benchmark of the one that ran it.
func sequence(durations ...time.Duration) func(func()) time.Duration {
	i := 0
	return func(op func()) time.Duration {
		op()
		d := durations[len(durations)-1]
		if i < len(durations) {
			d = durations[i]
		}
		i++
		return d
	}
}

func fixedEnv(values map[string]string) caps.Env {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

// expandHome rewrites the "~/…" keys of the file map now that the home
// directory is known.
//
// The keys are normalised to forward slashes, because the home they are being
// joined onto may be a real temporary directory on whichever of §12.1's three
// runners is executing — and a machine described half in this host's
// separators and half in its own is a machine that answers neither.
// slashPath is the same normalisation every lookup below applies.
func (m *machine) expandHome() {
	files := make(map[string]string, len(m.files))
	for path, contents := range m.files {
		if rest, ok := strings.CutPrefix(path, "~/"); ok {
			path = slashPath(m.home) + "/" + rest
		}
		files[slashPath(path)] = contents
	}
	m.files = files
}

// slashPath is filepath.ToSlash that also works on a host whose separator is
// already "/" — which is where a *described* Windows path needs converting.
func slashPath(path string) string { return strings.ReplaceAll(path, `\`, "/") }

func (m machine) readFile(path string) ([]byte, error) {
	contents, ok := m.files[slashPath(path)]
	if !ok {
		return nil, os.ErrNotExist
	}
	if fixture, isFixture := strings.CutPrefix(contents, "@"); isFixture {
		return os.ReadFile(filepath.FromSlash(fixture))
	}
	return []byte(contents), nil
}

func (m machine) readDir(dir string) ([]caps.DirEntry, error) {
	names, ok := m.dirs[slashPath(dir)]
	if !ok {
		return nil, os.ErrNotExist
	}
	entries := make([]caps.DirEntry, 0, len(names))
	for _, n := range names {
		entries = append(entries, caps.DirEntry{Name: n})
	}
	return entries, nil
}

func (m machine) exists(path string) bool {
	if m.absent[slashPath(path)] {
		return false
	}
	if _, ok := m.files[slashPath(path)]; ok {
		return true
	}
	// A binary is not in the files map — it is not something this report ever
	// reads — so anything not explicitly absent is present.
	return true
}

func (m machine) run(_ time.Duration, name string, _ ...string) (string, error) {
	if name == "claude" {
		if m.claudeVersion == "" {
			return "", errors.New("executable file not found in $PATH")
		}
		return m.claudeVersion + " (Claude Code)\n", nil
	}
	// fc-match and anything else: this machine has no helpers.
	return "", errors.New("not installed")
}

// fixture paths, relative to this package.
const (
	monacoFont  = "@../caps/testdata/fonts/monaco.ttf"
	cascadiaNF  = "@../caps/testdata/fonts/cascadia-code-nf.ttf"
	itermPlist  = "@../caps/testdata/f1/com.googlecode.iterm2.plist"
	globalsDark = "@../caps/testdata/f1/GlobalPreferences-dark.plist"
)

// customResult is a cached custom-segment run, as internal/segment writes it.
func customResult(t *testing.T, r segment.Result) []byte {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	return b
}
