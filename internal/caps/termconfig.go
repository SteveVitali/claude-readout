package caps

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/SteveVitali/claude-readout/internal/paint"
)

// §6.1 rung 4: read the terminal's own configuration.
//
// §7.2 is the map of which terminal publishes what. Three of them keep the
// background in a plain text file that can be read with a `strings.Cut`, one
// keeps it in a macOS property list with a variant key that is the founding
// bug of this project (F1), and the rest either answer OSC 11 — which is a
// better signal anyway — or keep it somewhere this program has decided not to
// go. Every one of those decisions is recorded next to the terminal it
// concerns, because "we do not read your wezterm.lua" is a thing a user should
// be able to discover from `doctor` rather than from surprise.

// terminalConfigBackground resolves the terminal's configured background
// colour, or reports that it could not.
//
// One row per terminal §7.2 names, in the order the table lists them. Adding a
// terminal is adding a row: how to recognise it, and how to read its colour.
func (o Options) terminalConfigBackground() (paint.RGB, bool) {
	program, _ := o.Env("TERM_PROGRAM")
	program = strings.ToLower(program)
	term, _ := o.Env("TERM")
	term = strings.ToLower(term)

	is := func(name, envKey string, termSubstrings ...string) bool {
		if program == name {
			return true
		}
		if envKey != "" {
			if _, ok := o.Env(envKey); ok {
				return true
			}
		}
		for _, sub := range termSubstrings {
			if sub != "" && strings.Contains(term, sub) {
				return true
			}
		}
		return false
	}

	switch {
	case is("iterm.app", "ITERM_SESSION_ID"):
		// F1. The profile is a macOS property list, and the variant key is
		// the whole point — see iterm.go.
		return o.itermBackground()

	case is("apple_terminal", ""):
		// §7.2: Terminal.app does not answer OSC 11, so its own file is the
		// only path — and its background lives inside an archived NSColor
		// blob, which is a different and much larger problem than reading a
		// key. The OS-level appearance is coarser but honest, and it is what
		// §6.1 rung 4 names for macOS.
		return o.appleAppearanceBackground()

	case is("kitty", "KITTY_WINDOW_ID", "kitty"):
		return o.parseTerminalConfig(o.configPaths("kitty", "kitty.conf"), kittyBackground)

	case is("ghostty", "GHOSTTY_RESOURCES_DIR", "ghostty"):
		return o.parseTerminalConfig(o.configPaths("ghostty", "config"), ghosttyBackground)

	case is("alacritty", "ALACRITTY_WINDOW_ID", "alacritty"):
		return o.parseTerminalConfig(o.configPaths("alacritty", "alacritty.toml"), alacrittyBackground)

	case is("wezterm", "WEZTERM_EXECUTABLE"):
		// §7.2 says the lua is not parsed, and it means it: .wezterm.lua is a
		// program, not a config file, and executing a user's Lua to learn a
		// colour is not a trade this program makes. WezTerm answers OSC 11.
		return paint.RGB{}, false

	case is("vscode", ""):
		// §7.2: the theme is the editor's, not a terminal config file. OSC 11
		// is the only signal, and VS Code answers it.
		return paint.RGB{}, false
	}
	return paint.RGB{}, false
}

// configPaths is the search order for a terminal's config file: XDG first,
// then the two conventional macOS/Unix spellings. Every one of these is a
// documented location for the terminal in question; the first that parses
// wins.
func (o Options) configPaths(dir, file string) []string {
	var paths []string
	if base, ok := o.Env("XDG_CONFIG_HOME"); ok && base != "" {
		paths = append(paths, filepath.Join(base, dir, file))
	}
	if o.Home != "" {
		paths = append(paths,
			filepath.Join(o.Home, ".config", dir, file),
			filepath.Join(o.Home, "."+dir, file),
		)
	}
	return paths
}

func (o Options) parseTerminalConfig(paths []string, parse func([]byte) (paint.RGB, bool)) (paint.RGB, bool) {
	for _, p := range paths {
		data, err := o.readFile(p)
		if err != nil {
			continue
		}
		if c, ok := parse(data); ok {
			return c, true
		}
	}
	return paint.RGB{}, false
}

// kittyBackground reads `background #rrggbb` from kitty.conf. kitty's own
// parser takes the last assignment, so this one does too.
func kittyBackground(data []byte) (paint.RGB, bool) {
	var found paint.RGB
	var ok bool
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "background") {
			continue
		}
		rest := strings.TrimPrefix(line, "background")
		// "background_opacity" and friends are not this key.
		if rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
			continue
		}
		if c, good := parseColorLiteral(rest); good {
			found, ok = c, true
		}
	}
	return found, ok
}

// ghosttyBackground reads `background = #rrggbb` from a Ghostty config.
// Ghostty accepts the colour with or without the leading '#'.
func ghosttyBackground(data []byte) (paint.RGB, bool) {
	var found paint.RGB
	var ok bool
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			continue // a comment, not a colour
		}
		key, value, cut := strings.Cut(line, "=")
		if !cut || strings.TrimSpace(key) != "background" {
			continue
		}
		if c, good := parseColorLiteral(value); good {
			found, ok = c, true
		}
	}
	return found, ok
}

// alacrittyBackground reads `[colors.primary] background` from alacritty.toml.
//
// It is read with the same line scanner as the others rather than with the
// TOML decoder: this is the capability layer, it runs before any config has
// been resolved, and it should not be able to fail because a *different*
// program's config file has a syntax error somewhere else in it.
func alacrittyBackground(data []byte) (paint.RGB, bool) {
	section := ""
	var found paint.RGB
	var ok bool
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(line, "[]")
			continue
		}
		if section != "colors.primary" {
			continue
		}
		key, value, cut := strings.Cut(line, "=")
		if !cut || strings.TrimSpace(key) != "background" {
			continue
		}
		if c, good := parseColorLiteral(value); good {
			found, ok = c, true
		}
	}
	return found, ok
}

// parseColorLiteral accepts the spellings these config files use for a colour:
// #rrggbb, 0xrrggbb, rrggbb, and any of them in quotes.
func parseColorLiteral(s string) (paint.RGB, bool) {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, `"'`)
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "#")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X")
	if len(s) != 6 {
		return paint.RGB{}, false
	}
	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return paint.RGB{}, false
	}
	return paint.RGB{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n)}, true
}
