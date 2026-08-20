package doctor

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// settings is what Claude Code was told to run, read from its own
// settings.json.
//
// This program reads that file and never writes it. Writing it is `init`'s
// job — a command a user runs to ask for their setup to be changed — and the
// separation is deliberate: `doctor` is safe to run on someone else's machine
// because the worst it can do is tell you something.
//
// Decoding is as tolerant as the stdin payload's (§16). Every field is
// optional, an unknown key is ignored, and a wrong-typed one is treated as
// absent: this is someone else's schema and it will change.
type settings struct {
	Path       string
	Exists     bool
	Malformed  bool
	StatusLine statusLine
}

type statusLine struct {
	Present         bool
	Type            string
	Command         string
	Padding         *int
	RefreshInterval *int
}

// settingsPath is where Claude Code keeps settings.json: ~/.claude, or
// wherever CLAUDE_CONFIG_DIR moved it to.
func settingsPath(env func(string) (string, bool), home string) string {
	if dir, ok := env("CLAUDE_CONFIG_DIR"); ok && dir != "" {
		return filepath.Join(dir, "settings.json")
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".claude", "settings.json")
}

func readSettings(path string, read func(string) ([]byte, error)) settings {
	s := settings{Path: path}
	if path == "" {
		return s
	}
	data, err := read(path)
	if err != nil {
		return s
	}
	s.Exists = true

	var root map[string]json.RawMessage
	if json.Unmarshal(data, &root) != nil {
		s.Malformed = true
		return s
	}
	var sl map[string]json.RawMessage
	raw, ok := root["statusLine"]
	if !ok || json.Unmarshal(raw, &sl) != nil {
		return s
	}
	s.StatusLine.Present = true
	s.StatusLine.Type = jsonString(sl, "type")
	s.StatusLine.Command = jsonString(sl, "command")
	s.StatusLine.Padding = jsonInt(sl, "padding")
	s.StatusLine.RefreshInterval = jsonInt(sl, "refreshInterval")
	return s
}

func jsonString(m map[string]json.RawMessage, key string) string {
	var s string
	if raw, ok := m[key]; ok {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

func jsonInt(m map[string]json.RawMessage, key string) *int {
	raw, ok := m[key]
	if !ok {
		return nil
	}
	var n float64
	if json.Unmarshal(raw, &n) != nil {
		return nil
	}
	i := int(n)
	return &i
}

// backslashPath reports a Windows path written with backslashes, which is
// §7.1's trap: Claude Code routes the status line command through Git Bash
// when it is installed, Git Bash consumes an unquoted backslash as an escape,
// and `C:\Users\me\claude-readout.exe` arrives with its separators eaten and
// fails silently. Silently is the important word — there is no error anywhere,
// the status line simply never appears, and this check is the only thing that
// says why.
//
// The test is for a *path* written with backslashes, not for the character:
// `/Users/me/my\ dir/claude-readout` is a POSIX path escaping a space, which
// is correct as written and must not be flagged.
func backslashPath(command string) bool {
	if !strings.Contains(command, `\`) {
		return false
	}
	trimmed := strings.TrimLeft(command, `"' `)
	if strings.HasPrefix(trimmed, `\\`) {
		return true // a UNC share
	}
	if len(trimmed) >= 3 && isDriveLetter(rune(trimmed[0])) && trimmed[1] == ':' &&
		(trimmed[2] == '\\' || trimmed[2] == '/') {
		return true
	}
	return false
}

func isDriveLetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// forwardSlashes is the exact fix §7.1 requires the report to print: the same
// command with separators Git Bash will not eat.
func forwardSlashes(command string) string {
	return strings.ReplaceAll(command, `\`, "/")
}

// namesThisProgram reports whether a status line command runs claude-readout.
// It is how the report tells "you have not installed this yet" apart from
// "you have installed it and something is wrong with it" — and it is why
// doctor never proposes replacing a status line that is somebody else's
// script working perfectly well.
func namesThisProgram(command string) bool {
	return strings.Contains(strings.ToLower(command), "claude-readout")
}
