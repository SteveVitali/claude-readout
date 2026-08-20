package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
)

// testDeps is a fully pinned outside world: no clock, no repository, no home
// directory, no environment. Nothing here reads the developer's real
// ~/.claude.json.
// testDeps builds a render with every outside edge closed: a fake
// environment, a fixed clock, no repository and no home directory of the
// developer's.
//
// The environment is seeded with COLORTERM, which is not decoration. §6.2's
// last rung gives a terminal that will not say what it is no colour at all, so
// a fixture that says nothing renders plain text — correct, and not what most
// of these tests are about. Stating the terminal makes each test's subject the
// thing it is actually testing; TestRenderLineDepthLadder covers the rung
// itself.
func testDeps(env map[string]string) deps {
	full := map[string]string{"COLORTERM": "truecolor"}
	for k, v := range env {
		full[k] = v
	}
	return deps{
		env: func(k string) (string, bool) {
			v, ok := full[k]
			return v, ok
		},
		home:    "/Users/stevenvitali",
		now:     time.Unix(1787200000, 0),
		getwd:   func() (string, error) { return "/nowhere", nil },
		readGit: func(git.Request) git.State { return git.State{} },
		renewal: func(string, time.Time) *int { return nil },
	}
}

const nominalPayload = `{
  "model": {"id": "claude-opus-5[1m]", "display_name": "Opus"},
  "workspace": {"current_dir": "/Users/stevenvitali/agent-skills", "repo": {"name": "agent-skills"}},
  "effort": {"level": "high"},
  "cost": {"total_cost_usd": 1.2437},
  "context_window": {"total_input_tokens": 341200, "context_window_size": 1000000, "used_percentage": 34.1},
  "rate_limits": {"five_hour": {"used_percentage": 23.5}}
}`

func TestRenderLine(t *testing.T) {
	got := renderLine(strings.NewReader(nominalPayload),
		testDeps(map[string]string{"CLAUDE_READOUT_WIDTH": "120", "NO_COLOR": "1"}))
	want := "◆ Opus 5 1M high   ~/agent-skills  │  ctx ████▒▒▒▒▒▒▒▒▒▒  34%   341k   $1.24   5h █▒▒▒▒▒▒▒  24%"
	if got != want {
		t.Errorf("renderLine =\n %q\nwant\n %q", got, want)
	}
}

// A malformed payload costs the user their status line for one frame; it never
// costs them a stack trace in the footer (§5.1).
func TestRenderLineNeverFailsLoudly(t *testing.T) {
	for _, tc := range []struct {
		name  string
		stdin string
		empty bool
	}{
		{"not json", "hello", true},
		{"truncated", `{"model":`, true},
		{"nothing at all", "", true},
		{"empty object still renders", `{}`, false},
		{"array degrades to a line", `[1,2,3]`, false},
		{"wrong types throughout", `{"model":7,"cost":"free","context_window":[]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := renderLine(strings.NewReader(tc.stdin), testDeps(map[string]string{"NO_COLOR": "1"}))
			if tc.empty && got != "" {
				t.Errorf("want no output, got %q", got)
			}
			if !tc.empty && got == "" {
				t.Errorf("want a degraded line, got nothing")
			}
			if strings.Contains(got, "\n") {
				t.Errorf("output contains a newline: %q", got)
			}
		})
	}
}

// A panic anywhere below the entry point produces no output, not a trace.
func TestRenderLineRecoversFromPanic(t *testing.T) {
	d := testDeps(nil)
	d.readGit = func(git.Request) git.State { panic("the git reader exploded") }
	if got := renderLine(strings.NewReader(nominalPayload), d); got != "" {
		t.Errorf("want no output after a panic, got %q", got)
	}
}

func TestRenderLineSurvivesUnreadableStdin(t *testing.T) {
	if got := renderLine(failingReader{}, testDeps(nil)); got != "" {
		t.Errorf("want no output, got %q", got)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("broken pipe") }

// NO_COLOR is absolute, and --no-color reaches the same place (§6.2 rung 1).
func TestRenderLineColourControls(t *testing.T) {
	coloured := renderLine(strings.NewReader(nominalPayload), testDeps(nil))
	if !strings.Contains(coloured, "\x1b[") {
		t.Error("expected colour by default")
	}

	env := renderLine(strings.NewReader(nominalPayload), testDeps(map[string]string{"NO_COLOR": ""}))
	if strings.Contains(env, "\x1b[") {
		t.Errorf("NO_COLOR was not honoured: %q", env)
	}

	d := testDeps(nil)
	d.noColor = true
	if flag := renderLine(strings.NewReader(nominalPayload), d); strings.Contains(flag, "\x1b[") {
		t.Errorf("--no-color was not honoured: %q", flag)
	}
}

// §6.2's ladder, end to end through the command: what the terminal says about
// itself decides how much colour it is sent.
func TestRenderLineDepthLadder(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		want string // a substring of the SGR the accent must be painted with
	}{
		{"COLORTERM truecolor", map[string]string{"COLORTERM": "truecolor"}, "\x1b[1;38;2;240;136;62m"},
		{"COLORTERM 24bit", map[string]string{"COLORTERM": "24bit", "TERM": "xterm"}, "\x1b[1;38;2;240;136;62m"},
		{"TERM 256color", map[string]string{"TERM": "xterm-256color"}, "\x1b[1;38;5;209m"},
		{"TERM plain", map[string]string{"TERM": "xterm"}, "\x1b[1;91m"},
		{"TERM dumb", map[string]string{"TERM": "dumb"}, ""},
		{"TERM unset", map[string]string{}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := deps{
				env: func(k string) (string, bool) {
					v, ok := tc.env[k]
					return v, ok
				},
				home:    "/Users/stevenvitali",
				now:     time.Unix(1787200000, 0),
				getwd:   func() (string, error) { return "/nowhere", nil },
				readGit: func(git.Request) git.State { return git.State{} },
				renewal: func(string, time.Time) *int { return nil },
			}
			got := renderLine(strings.NewReader(nominalPayload), d)
			if tc.want == "" {
				if strings.Contains(got, "\x1b[") {
					t.Errorf("want no colour, got %q", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("want the accent painted %q, got %q", tc.want, got)
			}
		})
	}
}

func TestRenderLineAppearance(t *testing.T) {
	dark := renderLine(strings.NewReader(nominalPayload),
		testDeps(map[string]string{"CLAUDE_READOUT_THEME": "dark"}))
	light := renderLine(strings.NewReader(nominalPayload),
		testDeps(map[string]string{"CLAUDE_READOUT_THEME": "light"}))
	if dark == light {
		t.Error("the light and dark palettes produced the same bytes")
	}
	if !strings.Contains(dark, "240;136;62") {
		t.Errorf("dark render is missing the dark accent: %q", dark)
	}
	if !strings.Contains(light, "188;76;0") {
		t.Errorf("light render is missing the light accent: %q", light)
	}
}

// An absent cwd falls back to the process's own directory, which is what the
// reference does — and the git reader is asked about that directory, not about
// nothing.
func TestRenderLineFallsBackToProcessDirectory(t *testing.T) {
	var asked string
	d := testDeps(nil)
	d.readGit = func(req git.Request) git.State {
		asked = req.Cwd
		return git.State{}
	}
	renderLine(strings.NewReader(`{}`), d)
	if asked != "/nowhere" {
		t.Errorf("git reader was asked about %q, want the process directory", asked)
	}
}

// The command wiring, end to end through cobra: stdin in, one line out, always
// exit 0.
func TestRenderCommand(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		stdin string
		want  func(string) bool
	}{
		{"renders", []string{"render"}, nominalPayload, func(s string) bool { return strings.HasSuffix(s, "\n") }},
		{"prints nothing for junk", []string{"render"}, "not json", func(s string) bool { return s == "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			// The command under test builds its own dependencies from the
			// process environment, and those now include a cache that is
			// written to. Sandbox it: a test may not leave entries in the
			// developer's real ~/.cache.
			newSandbox(t)
			t.Setenv("NO_COLOR", "1")
			t.Setenv("CLAUDE_READOUT_WIDTH", "120")
			code := run(tc.args, strings.NewReader(tc.stdin), &out, &errOut)
			if code != 0 {
				t.Errorf("exit code = %d, want 0 (render never fails loudly)", code)
			}
			if !tc.want(out.String()) {
				t.Errorf("unexpected output %q", out.String())
			}
			if strings.Count(out.String(), "\n") > 1 {
				t.Errorf("more than one line: %q", out.String())
			}
		})
	}
}

func TestVersionCommand(t *testing.T) {
	var out bytes.Buffer
	if code := run([]string{"version"}, strings.NewReader(""), &out, io.Discard); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if !strings.HasPrefix(out.String(), "claude-readout ") {
		t.Errorf("version = %q", out.String())
	}

	out.Reset()
	if code := run([]string{"version", "--json"}, strings.NewReader(""), &out, io.Discard); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if !strings.Contains(out.String(), `"version"`) || !strings.Contains(out.String(), `"arch"`) {
		t.Errorf("version --json = %q", out.String())
	}
}

// Detection is a default, never a cage: the width the ladder reports is the
// width the line is fitted to.
func TestRenderLineHonoursWidth(t *testing.T) {
	narrow := renderLine(strings.NewReader(nominalPayload),
		testDeps(map[string]string{"NO_COLOR": "1", "CLAUDE_READOUT_WIDTH": "60"}))
	wide := renderLine(strings.NewReader(nominalPayload),
		testDeps(map[string]string{"NO_COLOR": "1", "CLAUDE_READOUT_WIDTH": "200"}))
	if len([]rune(narrow)) > caps.DefaultWidth {
		t.Errorf("narrow render is %d columns: %q", len([]rune(narrow)), narrow)
	}
	if len([]rune(wide)) <= len([]rune(narrow)) {
		t.Error("a wider terminal should show more, not less")
	}
}

// An unrecognised command reports to the stream it was given and returns a
// non-zero code — it does not exit the process out from under its caller.
func TestUnknownCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run([]string{"summon"}, strings.NewReader(""), &out, &errOut)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "Error:") {
		t.Errorf("stderr = %q, want an error report", errOut.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want nothing", out.String())
	}
}

// render takes no arguments; a typo must not be silently ignored.
func TestRenderRejectsArguments(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"render", "--wdith", "80"}, strings.NewReader("{}"), &out, &errOut); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
}

// §6.3 rung 1 and rung 2, seen from outside the binary: a pinned glyph tier
// has to reach the printed line, or "detection is a default, never a cage" is
// only true inside internal/caps.
func TestRenderLineGlyphTierLadder(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "the default tier is the reference's",
			want: "◆ Opus 5 1M high   ~/agent-skills  │  ctx ████▒▒▒▒▒▒▒▒▒▒  34%",
		},
		{
			name: "CLAUDE_READOUT_GLYPHS pins it",
			env:  map[string]string{caps.EnvGlyphs: "ascii"},
			// Note the boundary cell: with colour off, `ascii` still shows the
			// three meter states as three characters where `unicode` shows two
			// (§13.2 — the tier is a complete experience, not a punishment).
			want: "* Opus 5 1M high   ~/agent-skills  |  ctx ####=---------  34%",
		},
		{
			name: "an unknown value is ignored rather than rejected",
			env:  map[string]string{caps.EnvGlyphs: "wingdings"},
			want: "◆ Opus 5 1M high   ~/agent-skills  │  ctx ████▒▒▒▒▒▒▒▒▒▒  34%",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"CLAUDE_READOUT_WIDTH": "120", "NO_COLOR": "1"}
			for k, v := range tc.env {
				env[k] = v
			}
			got := renderLine(strings.NewReader(nominalPayload), testDeps(env))
			if !strings.HasPrefix(got, tc.want) {
				t.Errorf("renderLine =\n %q\nwant a line starting\n %q", got, tc.want)
			}
		})
	}
}

// And the config pin, through the real precedence chain and a real file.
func TestRenderLineHonoursConfiguredGlyphs(t *testing.T) {
	c := newCLI(t)
	c.writeConfig("[theme]\nglyphs = \"extended\"\n")

	d := testDeps(map[string]string{"CLAUDE_READOUT_WIDTH": "120", "NO_COLOR": "1"})
	d.home = c.home
	d.configPath = c.configPath()

	got := renderLine(strings.NewReader(nominalPayload), d)
	if !strings.Contains(got, "░") {
		t.Errorf("configured `extended` did not reach the line: %q", got)
	}
	if strings.Contains(got, "▒") {
		t.Errorf("the unicode track survived a configured `extended`: %q", got)
	}
}

// §6.4 rung 5: the width is the terminal's, less what the host keeps for
// itself, less the fitter's own margin. The seam for the middle term was
// defined at the port and stayed unread until the capstone — the field existed,
// `doctor` warned about it, and `render` passed zero. So this asserts the
// composed arithmetic rather than the field: the same payload, at the same
// width, has to occupy fewer columns when the host is padding the line.
func TestRenderSubtractsTheHostsPadding(t *testing.T) {
	widthAt := func(padding int) int {
		d := testDeps(map[string]string{"CLAUDE_READOUT_WIDTH": "60", "NO_COLOR": "1"})
		d.padding = func() int { return padding }
		line := renderLine(strings.NewReader(nominalPayload), d)
		if strings.ContainsAny(line, "\n\r") {
			t.Fatalf("padding %d: the line wrapped: %q", padding, line)
		}
		return textwidth.Of(line)
	}

	for _, padding := range []int{0, 1, 4, 6, 12} {
		budget := layout.Budget(60, padding)
		if got := widthAt(padding); got > budget {
			t.Errorf("padding %d: printed %d columns, budget %d", padding, got, budget)
		}
	}

	// And the effect is real rather than incidentally satisfied by a line that
	// was short anyway: a wide enough pad has to cost something.
	if wide, padded := widthAt(0), widthAt(12); padded >= wide {
		t.Errorf("padding 12 printed %d columns, padding 0 printed %d; the pad bought nothing",
			padded, wide)
	}
}

// A missing or malformed padding is zero, not a reason to render nothing.
func TestRenderWithoutAPaddingReader(t *testing.T) {
	d := testDeps(nil)
	d.padding = nil
	if line := renderLine(strings.NewReader(nominalPayload), d); line == "" {
		t.Error("rendered nothing when no padding reader was supplied")
	}
}
