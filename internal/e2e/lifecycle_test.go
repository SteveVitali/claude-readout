package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/segment"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
)

// The status line the sandbox starts with: somebody else's, which is the
// situation every real installation begins in.
const foreignSettings = `{
  "model": "opus",
  "statusLine": {
    "type": "command",
    "command": "~/.claude/statusline.py",
    "padding": 1,
    "refreshInterval": 30
  },
  "tui": "fullscreen"
}
`

// A payload with something in every segment, so the line the lifecycle renders
// is the widest one the fitter has to fit rather than a cold-start stub.
const payload = `{"model":{"id":"claude-opus-5","display_name":"Opus 5"},
"workspace":{"current_dir":"/tmp/project"},
"cost":{"total_cost_usd":3.42,"total_lines_added":2289,"total_lines_removed":62},
"context_window":{"total_input_tokens":88000,"context_window_size":200000,"used_percentage":44.0}}`

type sandbox struct {
	bin    string // the built binary
	root   string // everything below is inside this
	home   string
	config string
	cache  string
	work   string // cwd for every run: a directory that is not a git repository
}

// newSandbox builds the binary and gives it a machine of its own: a HOME with
// Claude Code already running somebody else's status line, empty config and
// cache directories, and an environment built from scratch rather than
// inherited — the developer's TERM_PROGRAM, COLORFGBG and NO_COLOR would each
// change the answer.
func newSandbox(t *testing.T) sandbox {
	t.Helper()
	root := t.TempDir()
	s := sandbox{
		bin:    filepath.Join(root, "bin", "claude-readout"),
		root:   root,
		home:   filepath.Join(root, "home"),
		config: filepath.Join(root, "config"),
		cache:  filepath.Join(root, "cache"),
		work:   filepath.Join(root, "work"),
	}
	if runtime.GOOS == "windows" {
		s.bin += ".exe"
	}
	for _, d := range []string{filepath.Dir(s.bin), filepath.Join(s.home, ".claude"), s.work} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(s.settings(), []byte(foreignSettings), 0o644); err != nil {
		t.Fatal(err)
	}

	build := exec.Command("go", "build", "-o", s.bin, "./cmd/claude-readout")
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return s
}

func (s sandbox) settings() string { return filepath.Join(s.home, ".claude", "settings.json") }
func (s sandbox) backup() string   { return s.settings() + ".bak" }
func (s sandbox) configFile() string {
	return filepath.Join(s.config, "claude-readout", "config.toml")
}

func (s sandbox) env() []string {
	env := []string{
		"HOME=" + s.home,
		"USERPROFILE=" + s.home,
		"XDG_CONFIG_HOME=" + s.config,
		"XDG_CACHE_HOME=" + s.cache,
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"PATH=" + os.Getenv("PATH"),
	}
	// What the toolchain and git need to run at all on Windows, and nothing
	// else: no terminal identity, no colour hints, no real user directories.
	for _, k := range []string{"SystemRoot", "ComSpec", "TMP", "TEMP", "windir", "LOCALAPPDATA", "APPDATA", "PATHEXT"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

type result struct {
	stdout, stderr string
	code           int
}

// run executes the built binary the way anything else would: a subprocess, with
// no seam to inject a stub through.
func (s sandbox) run(t *testing.T, stdin string, args ...string) result {
	t.Helper()
	return s.runBinary(t, s.bin, stdin, args...)
}

func (s sandbox) runBinary(t *testing.T, bin, stdin string, args ...string) result {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = s.env()
	cmd.Dir = s.work
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("run %v: %v", args, err)
	}
	return result{stdout: out.String(), stderr: errb.String(), code: code}
}

// tree is every file under a directory, by path and content hash of its bytes.
// The "wrote nothing" promises are about the whole machine, so they are checked
// against the whole tree rather than against one directory listing.
func tree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out = append(out, filepath.ToSlash(rel)+":"+string(b))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

func statusLineCommand(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Model      string `json:"model"`
		TUI        string `json:"tui"`
		StatusLine *struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		} `json:"statusLine"`
	}
	if err := json.Unmarshal(b, &settings); err != nil {
		t.Fatalf("settings.json is not valid JSON after we wrote it: %v\n%s", err, b)
	}
	// The keys that were not ours have to survive every write.
	if settings.Model != "opus" || settings.TUI != "fullscreen" {
		t.Errorf("init did not leave the other settings alone:\n%s", b)
	}
	if settings.StatusLine == nil {
		return ""
	}
	return settings.StatusLine.Command
}

// cachedTier is the tier `init` measured and left for `render` to find. The key
// is derived, not guessed, so this fails loudly if the two commands ever stop
// agreeing on where the answer lives.
func cachedTier(t *testing.T, s sandbox) string {
	t.Helper()
	env := func(k string) (string, bool) {
		for _, kv := range s.env() {
			if name, v, ok := strings.Cut(kv, "="); ok && name == k {
				return v, true
			}
		}
		return "", false
	}
	key := caps.TierKey(caps.Env(env))
	b, err := os.ReadFile(filepath.Join(s.cache, "claude-readout", key))
	if err != nil {
		t.Fatalf("init measured a tier but render will not find it at %q: %v", key, err)
	}
	return strings.TrimSpace(string(b))
}

// TestInstallLifecycle is the whole composed path in the order a user walks it:
// diagnose a machine that is running something else, rehearse the install,
// install, let Claude Code run the command that was written, and uninstall.
//
// Each step asserts what the *next* one depends on, because the seams are what
// this test exists for — a stage-level suite already covers each command alone.
func TestInstallLifecycle(t *testing.T) {
	s := newSandbox(t)

	// 1. Before anything. The status line configured is not ours, so `doctor`
	//    has to say so rather than claim the install is fine.
	before := s.run(t, "", "doctor")
	if before.code == 0 {
		t.Errorf("doctor exited 0 on a machine running somebody else's status line:\n%s", before.stdout)
	}
	if !strings.Contains(before.stdout, "statusline.py") {
		t.Errorf("doctor did not name the status line that is actually configured:\n%s", before.stdout)
	}
	if strings.Contains(before.stdout, "panic:") {
		t.Errorf("doctor panicked:\n%s\n%s", before.stdout, before.stderr)
	}

	// 2. The rehearsal writes nothing. Checked against the whole sandbox: the
	//    promise is not "does not touch settings.json", it is "changes nothing".
	snapshot := tree(t, s.root)
	dry := s.run(t, "", "init", "--dry-run", "--force")
	if diff := treeDiff(snapshot, tree(t, s.root)); diff != "" {
		t.Errorf("init --dry-run wrote something:\n%s", diff)
	}
	if !strings.Contains(dry.stdout, "Install") {
		t.Errorf("init --dry-run printed no plan:\n%s", dry.stdout)
	}

	// 3. The install. --force because the sandbox is running somebody else's
	//    line, which is exactly when init refuses without it.
	if refused := s.run(t, "", "init"); refused.code == 0 {
		t.Errorf("init replaced a foreign status line without --force:\n%s", refused.stdout)
	}
	if got := statusLineCommand(t, s.settings()); !strings.Contains(got, "statusline.py") {
		t.Fatalf("the refused init changed statusLine.command to %q", got)
	}
	install := s.run(t, "", "init", "--force")
	if install.code != 0 {
		t.Fatalf("init --force: exit %d\n%s\n%s", install.code, install.stdout, install.stderr)
	}

	// What the install left behind, each piece checked as the thing that the
	// next step reads rather than as a fact about a file.
	command := statusLineCommand(t, s.settings())
	if command == "" {
		t.Fatal("init reported success and wrote no statusLine.command")
	}
	// SPEC §7.1: Claude Code passes this string to a shell, and on Windows a
	// backslash in it is an escape, not a separator.
	if strings.Contains(command, `\`) {
		t.Errorf("statusLine.command contains a backslash, which is an escape where this string is used: %q", command)
	}
	if backup, err := os.ReadFile(s.backup()); err != nil {
		t.Errorf("no backup was written: %v", err)
	} else if !strings.Contains(string(backup), "statusline.py") {
		t.Errorf("the backup does not hold the settings as they were before the install:\n%s", backup)
	}
	cfg, err := os.ReadFile(s.configFile())
	if err != nil {
		t.Fatalf("init wrote no config: %v", err)
	}
	for _, line := range strings.Split(string(cfg), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			t.Errorf("init wrote a config that pins something: %q", line)
		}
	}

	// 4. Claude Code runs the command string, not the binary we built. Split it
	//    the way the file spells it so a path this program mangled would fail
	//    here rather than in somebody's terminal.
	binFromSettings := strings.TrimSuffix(command, " render")
	if binFromSettings == command {
		t.Fatalf("statusLine.command does not end in ` render`: %q", command)
	}
	line := s.runBinary(t, filepath.FromSlash(binFromSettings), payload, "render")
	if line.code != 0 {
		t.Fatalf("the installed command exited %d\n%s\n%s", line.code, line.stdout, line.stderr)
	}
	if line.stderr != "" {
		t.Errorf("the hot path wrote to stderr: %q", line.stderr)
	}
	printed := strings.TrimSuffix(line.stdout, "\n")
	if strings.ContainsAny(printed, "\n\r") {
		t.Errorf("the status line contains a line break: %q", printed)
	}
	if printed == "" {
		t.Fatal("the installed command rendered nothing")
	}

	// 5. The seam this test exists for: `init` measured a font and cached a
	//    tier; `render` ran later, with no terminal attached and no font
	//    measurement of its own, and has to print inside what was measured.
	tier := cachedTier(t, s)
	parsed, ok := caps.ParseTier(tier)
	if !ok {
		t.Fatalf("init cached %q, which is not a tier render can parse", tier)
	}
	allowed := map[rune]bool{}
	for _, g := range segment.GlyphsFor(parsed).Repertoire() {
		for _, r := range g {
			allowed[r] = true
		}
	}
	plain := strip(printed)
	for _, r := range plain {
		if r < utf8.RuneSelf {
			if !unicode.IsPrint(r) && r != ' ' {
				t.Errorf("control character U+%04X in the rendered line: %q", r, plain)
			}
			continue
		}
		if !allowed[r] {
			t.Errorf("render printed U+%04X, outside the %q tier init measured and cached: %q", r, tier, plain)
		}
	}
	// The sandbox's settings.json sets `padding: 1`, so the budget is the
	// default width less that column on each side and less the fitter's own
	// margin (§6.4 rung 5). Asserting the tighter number is what proves `render`
	// read the host's claim rather than assuming nobody made one.
	if width := textwidth.Of(plain); width > layout.Budget(100, 1, layout.Defaults()) {
		t.Errorf("rendered %d columns with no terminal to measure; the budget with the host's padding is %d: %q",
			width, layout.Budget(100, 1, layout.Defaults()), plain)
	}

	// 6. And the diagnosis now describes the install it just performed.
	after := s.run(t, "", "doctor", "--json")
	statusLine, found := finding(t, after.stdout, "claude-code.status-line")
	if !found {
		t.Fatalf("doctor --json has no claude-code.status-line finding:\n%s", after.stdout)
	}
	if statusLine.Status != "ok" {
		t.Errorf("doctor still reports the status line as %q after a successful install: %+v", statusLine.Status, statusLine)
	}
	if tierFinding, ok := finding(t, after.stdout, "font.tier"); !ok {
		t.Error("doctor --json has no font.tier finding")
	} else if tierFinding.Value != tier {
		t.Errorf("doctor reports tier %q; the cache render reads says %q", tierFinding.Value, tier)
	}

	// 7. Uninstall removes ours and nothing else. SPEC §14's "clean uninstall"
	//    is this, precisely: the key is gone, the rest of the file is untouched.
	//    It does not restore the predecessor, and README.md says so.
	out := s.run(t, "", "init", "--uninstall")
	if out.code != 0 && !strings.Contains(out.stdout, "removed") {
		t.Fatalf("init --uninstall: exit %d\n%s", out.code, out.stdout)
	}
	if got := statusLineCommand(t, s.settings()); got != "" {
		t.Errorf("statusLine survived the uninstall: %q", got)
	}
}

// TestTheProgramWritesOnlyInsideItsOwnDirectories is invariant 12 as a
// property of the composed binary rather than of one package: every command,
// run in sequence on one machine, and the only thing outside the config and
// cache directories that may differ afterwards is Claude Code's settings.json.
func TestTheProgramWritesOnlyInsideItsOwnDirectories(t *testing.T) {
	s := newSandbox(t)
	claudeHome := tree(t, filepath.Join(s.home, ".claude"))

	for _, args := range [][]string{
		{"render"}, {"doctor"}, {"doctor", "--fix"}, {"theme", "list"}, {"theme", "probe"},
		{"preview", "--all-themes"}, {"config", "dump"}, {"config", "validate"},
		{"config", "path"}, {"version"},
	} {
		if got := s.run(t, payload, args...); strings.Contains(got.stderr, "panic:") {
			t.Fatalf("%v panicked: %s", args, got.stderr)
		}
		if diff := treeDiff(claudeHome, tree(t, filepath.Join(s.home, ".claude"))); diff != "" {
			t.Fatalf("%v changed something under ~/.claude:\n%s", args, diff)
		}
	}

	// Nothing landed in HOME outside ~/.claude either — no stray dotfile, no
	// cache directory of its own invention.
	entries, err := os.ReadDir(s.home)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != ".claude" {
			t.Errorf("something was written to HOME: %s", e.Name())
		}
	}
}

// TestTheHotPathNeverFailsLoudly is invariant 3 and §16 against the real
// process: whatever arrives on stdin, the exit status is zero, stderr is empty
// and no stack trace reaches the terminal. A status line that prints a panic is
// worse than one that prints nothing.
func TestTheHotPathNeverFailsLoudly(t *testing.T) {
	s := newSandbox(t)
	for name, stdin := range map[string]string{
		"empty":           "",
		"truncated":       `{"model":{"display`,
		"not json":        "not json at all",
		"an array":        `[1,2,3]`,
		"null":            `null`,
		"wrong types":     `{"model":42,"cost":"free","context_window":[]}`,
		"nulls":           `{"model":null,"workspace":null,"cost":null}`,
		"a huge path":     `{"workspace":{"current_dir":"/` + strings.Repeat("a", 9000) + `"}}`,
		"a control char":  "{\"model\":{\"display_name\":\"a\\u0007b\"}}",
		"a newline in it": `{"model":{"display_name":"one\ntwo"}}`,
	} {
		got := s.run(t, stdin, "render")
		if got.code != 0 {
			t.Errorf("%s: exit %d", name, got.code)
		}
		if got.stderr != "" {
			t.Errorf("%s: wrote to stderr: %q", name, got.stderr)
		}
		if strings.Contains(got.stdout, "panic:") || strings.Contains(got.stdout, "goroutine ") {
			t.Errorf("%s: printed a stack trace: %q", name, got.stdout)
		}
		if body := strings.TrimSuffix(got.stdout, "\n"); strings.ContainsAny(body, "\n\r") {
			t.Errorf("%s: printed more than one line: %q", name, got.stdout)
		}
	}
}

type jsonFinding struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
	Value  string `json:"value"`
}

func finding(t *testing.T, doc, id string) (jsonFinding, bool) {
	t.Helper()
	var report struct {
		Schema   int `json:"schema"`
		Sections []struct {
			Findings []jsonFinding `json:"findings"`
		} `json:"sections"`
	}
	if err := json.Unmarshal([]byte(doc), &report); err != nil {
		t.Fatalf("doctor --json is not valid JSON: %v\n%s", err, doc)
	}
	if report.Schema != 1 {
		t.Errorf("doctor --json reports schema %d; consumers were told 1", report.Schema)
	}
	for _, s := range report.Sections {
		for _, f := range s.Findings {
			if f.ID == id {
				return f, true
			}
		}
	}
	return jsonFinding{}, false
}

// treeDiff names what changed between two tree() snapshots, so a failure says
// which file rather than that the lists differ.
func treeDiff(before, after []string) string {
	was := map[string]string{}
	for _, e := range before {
		path, body, _ := strings.Cut(e, ":")
		was[path] = body
	}
	var diff []string
	for _, e := range after {
		path, body, _ := strings.Cut(e, ":")
		old, existed := was[path]
		switch {
		case !existed:
			diff = append(diff, "created "+path)
		case old != body:
			diff = append(diff, "changed "+path)
		}
		delete(was, path)
	}
	for path := range was {
		diff = append(diff, "removed "+path)
	}
	sort.Strings(diff)
	return strings.Join(diff, "\n")
}

// strip removes SGR sequences. Width is measured from uncoloured text
// (SPEC §13.1), and so is everything this file asserts about the line.
func strip(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && s[j] != 'm' {
				j++
			}
			i = j + 1
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
