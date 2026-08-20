// Package claudecode is what this program knows about the program that runs
// it: where Claude Code keeps its settings, what the status line entry in them
// means, and the one trap §7.1 describes.
//
// It is shared because two commands need the same answer from opposite sides.
// `doctor` reads the file and never writes it; `init` is the one command
// allowed to write it, and only after backing it up. A second, separate idea
// of where that file is or what a valid command in it looks like would be a
// bug waiting for a user with CLAUDE_CONFIG_DIR set.
//
// Decoding is as tolerant as the stdin payload's (§16). Every field is
// optional, an unknown key is ignored, and a wrong-typed one is treated as
// absent: this is someone else's schema and it will change.
package claudecode

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// Settings is what Claude Code was told to run, read from its own
// settings.json.
type Settings struct {
	Path       string
	Exists     bool
	Malformed  bool
	StatusLine StatusLine
}

// StatusLine is settings.json's `statusLine` object: the entry that names
// the command Claude Code executes for every UI event.
type StatusLine struct {
	Present         bool
	Type            string
	Command         string
	Padding         *int
	RefreshInterval *int
}

// SettingsPath is where Claude Code keeps settings.json: ~/.claude, or
// wherever CLAUDE_CONFIG_DIR moved it to.
func SettingsPath(env func(string) (string, bool), home string) string {
	if dir, ok := env("CLAUDE_CONFIG_DIR"); ok && dir != "" {
		return filepath.Join(dir, "settings.json")
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".claude", "settings.json")
}

// ReadSettings decodes the file, reporting a missing or malformed one rather
// than failing on it.
func ReadSettings(path string, read func(string) ([]byte, error)) Settings {
	s := Settings{Path: path}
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

// BackslashPath reports a Windows path written with backslashes, which is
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
func BackslashPath(command string) bool {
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

// ForwardSlashes is the exact fix §7.1 requires the report to print: the same
// command with separators Git Bash will not eat.
func ForwardSlashes(command string) string {
	return strings.ReplaceAll(command, `\`, "/")
}

// CommandPath is the program a status line command runs, when it is written as
// a path rather than as a bare name found on PATH.
//
// A quoted first word is one path, not the first space-separated fragment of
// one: `init` writes `"C:/Program Files/claude-readout.exe" render` when the
// install directory has a space in it, and reading that as `C:/Program` would
// turn a correct command into a report that the binary is missing.
func CommandPath(command string) string {
	command = strings.TrimSpace(command)
	var first string
	if len(command) > 0 && (command[0] == '"' || command[0] == '\'') {
		quote := command[0]
		if end := strings.IndexByte(command[1:], quote); end >= 0 {
			first = command[1 : 1+end]
		} else {
			first = command[1:]
		}
	} else {
		first, _, _ = strings.Cut(command, " ")
	}
	if strings.ContainsAny(first, `/\`) {
		return first
	}
	return ""
}

// NamesThisProgram reports whether a status line command runs claude-readout.
// It is how the report tells "you have not installed this yet" apart from
// "you have installed it and something is wrong with it" — and it is why
// doctor never proposes replacing a status line that is somebody else's
// script working perfectly well.
func NamesThisProgram(command string) bool {
	return strings.Contains(strings.ToLower(command), "claude-readout")
}
