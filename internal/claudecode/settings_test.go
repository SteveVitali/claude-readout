package claudecode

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
		if got := BackslashPath(tc.command); got != tc.want {
			t.Errorf("BackslashPath(%q) = %v, want %v (%s)", tc.command, got, tc.want, tc.why)
		}
	}
}

// The exact fix §7.1 requires: the same command with separators Git Bash will
// not eat.
func TestForwardSlashes(t *testing.T) {
	got := ForwardSlashes(`C:\Users\me\bin\claude-readout.exe render`)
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
		want StatusLine
		bad  bool
	}{{
		name: "the whole thing",
		json: `{"model":"opus","statusLine":{"type":"command","command":"x render",
			"padding":1,"refreshInterval":30},"tui":"fullscreen"}`,
		want: StatusLine{Present: true, Type: "command", Command: "x render",
			Padding: intp(1), RefreshInterval: intp(30)},
	}, {
		name: "no status line at all",
		json: `{"model":"opus"}`,
		want: StatusLine{},
	}, {
		name: "wrong types are absent, not fatal",
		json: `{"statusLine":{"command":42,"padding":"lots"}}`,
		want: StatusLine{Present: true},
	}, {
		name: "a status line that is not an object",
		json: `{"statusLine":"~/.claude/statusline.py"}`,
		want: StatusLine{},
	}, {
		name: "not JSON at all",
		json: `{{{`,
		bad:  true,
	}} {
		t.Run(tc.name, func(t *testing.T) {
			s := ReadSettings("/settings.json", func(string) ([]byte, error) {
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
	s := ReadSettings("/nowhere/settings.json", func(string) ([]byte, error) {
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
	if got := SettingsPath(env(nil), "/home/me"); got != filepath.Join("/home/me", ".claude", "settings.json") {
		t.Errorf("default path = %q", got)
	}
	if got := SettingsPath(env(map[string]string{"CLAUDE_CONFIG_DIR": "/elsewhere"}), "/home/me"); got !=
		filepath.Join("/elsewhere", "settings.json") {
		t.Errorf("CLAUDE_CONFIG_DIR path = %q", got)
	}
	if got := SettingsPath(env(nil), ""); got != "" {
		t.Errorf("no home should produce no path, got %q", got)
	}
}

// namesThisProgram is what keeps `doctor` from ever proposing to replace
// somebody else's working status line with this one behind their back.
func TestNamesThisProgram(t *testing.T) {
	if !NamesThisProgram("/opt/bin/claude-readout render") {
		t.Error("this program is not recognised")
	}
	if NamesThisProgram("~/.claude/statusline.py") {
		t.Error("somebody else's status line was mistaken for this one")
	}
}

func intp(n int) *int { return &n }

func sameStatusLine(a, b StatusLine) bool {
	same := a.Present == b.Present && a.Type == b.Type && a.Command == b.Command
	return same && samePtr(a.Padding, b.Padding) && samePtr(a.RefreshInterval, b.RefreshInterval)
}

func samePtr(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// CommandPath is what tells "the binary Claude Code was told to run is not
// there" apart from "it is on the PATH under a bare name". A quoted path is
// one path: `init` writes one whenever the install directory has a space in
// it, and splitting it at the space would report a working install as broken.
func TestCommandPath(t *testing.T) {
	for _, tc := range [][2]string{
		{"/opt/bin/claude-readout render", "/opt/bin/claude-readout"},
		{`"C:/Program Files/claude-readout.exe" render`, "C:/Program Files/claude-readout.exe"},
		{`'/Users/me/my tools/claude-readout' render`, "/Users/me/my tools/claude-readout"},
		{"claude-readout render", ""},
		{"  ~/.claude/statusline.py  ", "~/.claude/statusline.py"},
		{`"/unterminated/quote render`, "/unterminated/quote render"},
		{"", ""},
	} {
		if got := CommandPath(tc[0]); got != tc[1] {
			t.Errorf("CommandPath(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
}
