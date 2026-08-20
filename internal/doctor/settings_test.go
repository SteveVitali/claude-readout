package doctor

import (
	"os"
	"path/filepath"
	"testing"
)

// §7.1's Git Bash trap, as a table.
//
// Claude Code routes the status line command through Git Bash when it is
// installed; Git Bash consumes unquoted backslashes as escapes, so a Windows
// path arrives with its separators eaten and the status line fails with no
// message anywhere. The check has to catch that without catching a POSIX path
// escaping a space, which is correct as written.
func TestBackslashPath(t *testing.T) {
	for _, tc := range []struct {
		command string
		want    bool
		why     string
	}{
		{`C:\Users\me\claude-readout.exe render`, true, "the trap itself"},
		{`c:/Users/me/bin\claude-readout.exe render`, true, "half-converted is still eaten"},
		{`"C:\Program Files\claude-readout.exe" render`, true, "quoted in settings.json"},
		{`\\fileserver\tools\claude-readout.exe render`, true, "a UNC share"},
		{`C:/Users/me/claude-readout.exe render`, false, "already correct"},
		{`/usr/local/bin/claude-readout render`, false, "a POSIX path"},
		{`/Users/me/my\ dir/claude-readout render`, false,
			"a POSIX path escaping a space — correct as written, and not a Windows path"},
		{`claude-readout render`, false, "a bare name on PATH"},
		{"", false, "nothing configured"},
	} {
		if got := backslashPath(tc.command); got != tc.want {
			t.Errorf("backslashPath(%q) = %v, want %v (%s)", tc.command, got, tc.want, tc.why)
		}
	}
}

// The exact fix §7.1 requires: the same command with separators Git Bash will
// not eat.
func TestForwardSlashes(t *testing.T) {
	got := forwardSlashes(`C:\Users\me\bin\claude-readout.exe render`)
	if want := "C:/Users/me/bin/claude-readout.exe render"; got != want {
		t.Errorf("forwardSlashes = %q, want %q", got, want)
	}
}

// settings.json is someone else's schema and it will change (§16), so reading
// it is as tolerant as reading the payload: every field optional, an unknown
// key ignored, a wrong-typed one treated as absent.
func TestReadSettingsIsTolerant(t *testing.T) {
	for _, tc := range []struct {
		name string
		json string
		want statusLine
		bad  bool
	}{{
		name: "the whole thing",
		json: `{"model":"opus","statusLine":{"type":"command","command":"x render",
			"padding":1,"refreshInterval":30},"tui":"fullscreen"}`,
		want: statusLine{Present: true, Type: "command", Command: "x render",
			Padding: intp(1), RefreshInterval: intp(30)},
	}, {
		name: "no status line at all",
		json: `{"model":"opus"}`,
		want: statusLine{},
	}, {
		name: "wrong types are absent, not fatal",
		json: `{"statusLine":{"command":42,"padding":"lots"}}`,
		want: statusLine{Present: true},
	}, {
		name: "a status line that is not an object",
		json: `{"statusLine":"~/.claude/statusline.py"}`,
		want: statusLine{},
	}, {
		name: "not JSON at all",
		json: `{{{`,
		bad:  true,
	}} {
		t.Run(tc.name, func(t *testing.T) {
			s := readSettings("/settings.json", func(string) ([]byte, error) {
				return []byte(tc.json), nil
			})
			if !s.Exists {
				t.Fatal("a file that was read should exist")
			}
			if s.Malformed != tc.bad {
				t.Fatalf("malformed = %v, want %v", s.Malformed, tc.bad)
			}
			if tc.bad {
				return
			}
			if got, want := s.StatusLine, tc.want; !sameStatusLine(got, want) {
				t.Errorf("statusLine = %+v, want %+v", got, want)
			}
		})
	}
}

// A missing file is the normal case for a fresh install, not an error.
func TestReadSettingsMissingFile(t *testing.T) {
	s := readSettings("/nowhere/settings.json", func(string) ([]byte, error) {
		return nil, os.ErrNotExist
	})
	if s.Exists || s.Malformed || s.StatusLine.Present {
		t.Errorf("a missing file produced %+v", s)
	}
}

// Claude Code's settings live in ~/.claude unless CLAUDE_CONFIG_DIR moved
// them, and a report that read the wrong file would be a report about a
// machine nobody is using.
func TestSettingsPath(t *testing.T) {
	env := func(kv map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := kv[k]; return v, ok }
	}
	if got := settingsPath(env(nil), "/home/me"); got != filepath.Join("/home/me", ".claude", "settings.json") {
		t.Errorf("default path = %q", got)
	}
	if got := settingsPath(env(map[string]string{"CLAUDE_CONFIG_DIR": "/elsewhere"}), "/home/me"); got !=
		filepath.Join("/elsewhere", "settings.json") {
		t.Errorf("CLAUDE_CONFIG_DIR path = %q", got)
	}
	if got := settingsPath(env(nil), ""); got != "" {
		t.Errorf("no home should produce no path, got %q", got)
	}
}

// namesThisProgram is what keeps `doctor` from ever proposing to replace
// somebody else's working status line with this one behind their back.
func TestNamesThisProgram(t *testing.T) {
	if !namesThisProgram("/opt/bin/claude-readout render") {
		t.Error("this program is not recognised")
	}
	if namesThisProgram("~/.claude/statusline.py") {
		t.Error("somebody else's status line was mistaken for this one")
	}
}

// insertKey is the whole of the config edit `--fix` makes, and every case here
// is one a real config file produces.
func TestInsertKey(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
	}{{
		name: "an empty file",
		src:  "",
		want: "[layout]\nwidth = 120\n",
	}, {
		name: "a file with no such table",
		src:  "[theme]\nappearance = \"dark\"\n",
		want: "[theme]\nappearance = \"dark\"\n\n[layout]\nwidth = 120\n",
	}, {
		name: "a table that exists",
		src:  "[layout]\nzone_divider = false\n",
		want: "[layout]\nwidth = 120\nzone_divider = false\n",
	}, {
		name: "a key that exists",
		src:  "[layout]\nwidth = 80\nzone_divider = false\n",
		want: "[layout]\nwidth = 120\nzone_divider = false\n",
	}, {
		name: "comments and a segment list are left alone",
		src:  "# mine\n[layout]\n# why\nzone_divider = false\n\n[[segment]]\nkind = \"model\"\n",
		want: "# mine\n[layout]\nwidth = 120\n# why\nzone_divider = false\n\n[[segment]]\nkind = \"model\"\n",
	}, {
		name: "a same-named key in another table is not the one",
		src:  "[meter]\nwidth = 8\n",
		want: "[meter]\nwidth = 8\n\n[layout]\nwidth = 120\n",
	}} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := insertKey(tc.src, "layout", "width", "120")
			if err != nil {
				t.Fatalf("insertKey: %v", err)
			}
			if got != tc.want {
				t.Errorf("insertKey =\n%q\nwant\n%q", got, tc.want)
			}
		})
	}
}

// A path in a report reads the way a user would write it.
func TestTildeIn(t *testing.T) {
	home := filepath.FromSlash("/home/me")
	for _, tc := range [][2]string{
		{filepath.Join(home, ".claude", "settings.json"), filepath.FromSlash("~/.claude/settings.json")},
		{home, "~"},
		{filepath.FromSlash("/opt/bin/claude-readout"), filepath.FromSlash("/opt/bin/claude-readout")},
		{filepath.FromSlash("/home/melissa/x"), filepath.FromSlash("/home/melissa/x")},
	} {
		if got := tildeIn(tc[0], home); got != tc[1] {
			t.Errorf("tildeIn(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
	if got := tildeIn("/x", ""); got != "/x" {
		t.Errorf("with no home, tildeIn = %q", got)
	}
}

func intp(n int) *int { return &n }

func sameStatusLine(a, b statusLine) bool {
	same := a.Present == b.Present && a.Type == b.Type && a.Command == b.Command
	return same && samePtr(a.Padding, b.Padding) && samePtr(a.RefreshInterval, b.RefreshInterval)
}

func samePtr(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
