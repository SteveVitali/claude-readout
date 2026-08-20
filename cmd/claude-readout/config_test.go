package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/config"
)

// cli runs the command tree against a temporary HOME and an isolated
// environment. Nothing in this file may touch the developer's real config or
// the real ~/.claude — the whole build is under an invariant that the user's
// live status line keeps working throughout.
type cli struct {
	t      *testing.T
	home   string
	dir    string
	stdout bytes.Buffer
	stderr bytes.Buffer
}

func newCLI(t *testing.T) *cli {
	t.Helper()
	c := &cli{t: t, home: t.TempDir(), dir: t.TempDir()}
	// Point every path-resolving lookup at the fixture. t.Setenv restores the
	// previous value when the test ends, and forbids parallel tests.
	t.Setenv("HOME", c.home)
	t.Setenv("USERPROFILE", c.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(c.home, ".config"))
	for _, k := range append(config.EnvKeys(), "NO_COLOR", "COLUMNS", "VISUAL", "EDITOR") {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	// The project-config search starts at the process's directory, so the
	// fixture has to be the process's directory — and has to be given back
	// afterwards, or every later test resolves paths somewhere unexpected.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(c.dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	return c
}

func (c *cli) run(args ...string) int {
	c.t.Helper()
	c.stdout.Reset()
	c.stderr.Reset()
	return run(args, strings.NewReader(""), &c.stdout, &c.stderr)
}

func (c *cli) configPath() string {
	return filepath.Join(c.home, ".config", "claude-readout", "config.toml")
}

func (c *cli) writeConfig(body string) {
	c.t.Helper()
	p := c.configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		c.t.Fatal(err)
	}
}

func TestConfigPathReportsExistence(t *testing.T) {
	c := newCLI(t)

	if code := c.run("config", "path"); code != 0 {
		t.Fatalf("exit %d: %s", code, c.stderr.String())
	}
	out := c.stdout.String()
	if !strings.Contains(out, c.configPath()) {
		t.Errorf("config path printed %q, want it to name %q", out, c.configPath())
	}
	if !strings.Contains(out, "not present") {
		t.Errorf("config path did not say the file is absent: %q", out)
	}

	c.writeConfig("[theme]\nappearance = \"light\"\n")
	c.run("config", "path")
	if !strings.Contains(c.stdout.String(), "(exists)") {
		t.Errorf("config path did not report an existing file: %q", c.stdout.String())
	}
}

// A project config is part of the answer to "where does my config come from",
// so `config path` has to name it too.
func TestConfigPathReportsTheProjectFile(t *testing.T) {
	c := newCLI(t)
	project := filepath.Join(c.dir, config.ProjectFile)
	if err := os.WriteFile(project, []byte("[meter]\nlimit_cells = 4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.run("config", "path")
	if !strings.Contains(c.stdout.String(), project) {
		t.Errorf("config path did not name the project file: %q", c.stdout.String())
	}
}

func TestConfigDumpRoundTripsThroughTheCLI(t *testing.T) {
	c := newCLI(t)
	c.writeConfig("[meter]\ncontext_cells = 9\n[layout]\nwidth = 137\n")

	if code := c.run("config", "dump"); code != 0 {
		t.Fatalf("exit %d: %s", code, c.stderr.String())
	}
	got, ps := config.Parse("dump.toml", c.stdout.Bytes())
	if len(ps) != 0 {
		t.Fatalf("dumped config does not re-parse cleanly: %v", ps)
	}
	if got.Meter.ContextCells != 9 {
		t.Errorf("dump lost context_cells: %+v", got.Meter)
	}
	if got.Layout.Width.Cols != 137 {
		t.Errorf("dump lost the width: %+v", got.Layout)
	}
}

func TestConfigValidate(t *testing.T) {
	t.Run("clean config exits zero", func(t *testing.T) {
		c := newCLI(t)
		c.writeConfig("[theme]\nappearance = \"light\"\n")
		if code := c.run("config", "validate"); code != 0 {
			t.Fatalf("exit %d: %s", code, c.stderr.String())
		}
		if !strings.Contains(c.stdout.String(), "ok") {
			t.Errorf("validate said %q", c.stdout.String())
		}
	})

	t.Run("bad value exits non-zero and names the key", func(t *testing.T) {
		c := newCLI(t)
		c.writeConfig("[theme]\npalette = \"nord\"\n")
		if code := c.run("config", "validate"); code == 0 {
			t.Fatal("validate accepted an unavailable palette")
		}
		if !strings.Contains(c.stderr.String(), "theme.palette") {
			t.Errorf("validate did not name the key: %q", c.stderr.String())
		}
	})

	t.Run("unknown key is a warning, not a failure", func(t *testing.T) {
		c := newCLI(t)
		c.writeConfig("[theme]\nfrom_the_future = 1\n")
		if code := c.run("config", "validate"); code != 0 {
			t.Fatalf("an unknown key failed validation: %s", c.stderr.String())
		}
		if !strings.Contains(c.stderr.String(), "warning") {
			t.Errorf("no warning emitted: %q", c.stderr.String())
		}
	})
}

// `config edit` writes a starter file when there is none, and only ever under
// the config directory.
func TestConfigEditCreatesAStarterFile(t *testing.T) {
	c := newCLI(t)
	edited := ""
	d := configDeps{
		env:     func(k string) (string, bool) { v, ok := os.LookupEnv(k); return v, ok },
		home:    c.home,
		getwd:   func() (string, error) { return c.dir, nil },
		edit:    func(_, path string) error { edited = path; return nil },
		lookup:  func(string) (string, error) { return "", os.ErrNotExist },
		globals: &globals{},
	}
	t.Setenv("EDITOR", "fake-editor")

	if err := runConfigEdit(d, &c.stderr); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if edited != c.configPath() {
		t.Errorf("opened %q, want %q", edited, c.configPath())
	}
	body, err := os.ReadFile(c.configPath())
	if err != nil {
		t.Fatalf("starter file not written: %v", err)
	}
	if _, ps := config.Parse("starter", body); len(ps) != 0 {
		t.Errorf("the starter file does not validate: %v", ps)
	}
}

// Running edit twice must not overwrite what the user wrote the first time.
func TestConfigEditDoesNotClobberAnExistingFile(t *testing.T) {
	c := newCLI(t)
	const mine = "# mine\n[meter]\nlimit_cells = 4\n"
	c.writeConfig(mine)

	d := configDeps{
		env:     func(k string) (string, bool) { v, ok := os.LookupEnv(k); return v, ok },
		home:    c.home,
		getwd:   func() (string, error) { return c.dir, nil },
		edit:    func(string, string) error { return nil },
		lookup:  func(string) (string, error) { return "", os.ErrNotExist },
		globals: &globals{},
	}
	t.Setenv("EDITOR", "fake-editor")

	if err := runConfigEdit(d, &c.stderr); err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(c.configPath())
	if string(body) != mine {
		t.Errorf("edit rewrote an existing config:\n%s", body)
	}
}

// --config points every layer at one explicit file, which is what makes the
// whole config surface testable without a home directory at all.
func TestConfigFlagOverridesTheDefaultPath(t *testing.T) {
	c := newCLI(t)
	explicit := filepath.Join(c.dir, "elsewhere.toml")
	if err := os.WriteFile(explicit, []byte("[meter]\ncontext_cells = 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.writeConfig("[meter]\ncontext_cells = 11\n")

	if code := c.run("--config", explicit, "config", "dump"); code != 0 {
		t.Fatalf("exit %d: %s", code, c.stderr.String())
	}
	got, _ := config.Parse("dump.toml", c.stdout.Bytes())
	if got.Meter.ContextCells != 3 {
		t.Errorf("--config was ignored: context_cells = %d, want 3", got.Meter.ContextCells)
	}
}

// The end of the chain: a config file has to change what `render` prints.
func TestRenderHonoursTheConfigFile(t *testing.T) {
	c := newCLI(t)
	const payload = `{"model":{"id":"claude-opus-5"},"cwd":"/tmp",` +
		`"context_window":{"used_percentage":34.1},"cost":{"total_cost_usd":1.5}}`

	baseline := renderWith(t, c, payload)

	c.writeConfig("[meter]\nstyle = \"none\"\n[layout]\nzone_divider = false\n")
	configured := renderWith(t, c, payload)

	if configured == baseline {
		t.Fatal("the config file did not change what render printed")
	}
	if strings.Contains(configured, "│") {
		t.Errorf("zone_divider = false still drew the divider: %q", configured)
	}
	if strings.Contains(configured, "█") || strings.Contains(configured, "▒") {
		t.Errorf("style = none still drew a bar: %q", configured)
	}
}

// A config file that cannot be parsed must not stop the status line: render is
// on the hot path of every UI event and has nowhere to show an error (§5.1).
func TestRenderStillWorksWithABrokenConfig(t *testing.T) {
	c := newCLI(t)
	const payload = `{"model":{"id":"claude-opus-5"},"cwd":"/tmp"}`

	c.writeConfig("this is not toml {{{")
	line := renderWith(t, c, payload)

	if line == "" {
		t.Fatal("a broken config file cost the whole status line")
	}
	if !strings.Contains(line, "Opus 5") {
		t.Errorf("degraded line lost the model: %q", line)
	}
}

func renderWith(t *testing.T, c *cli, payload string) string {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := run([]string{"render", "--no-color"}, strings.NewReader(payload), &out, &errOut); code != 0 {
		t.Fatalf("render exited %d: %s", code, errOut.String())
	}
	return strings.TrimRight(out.String(), "\n")
}
