package caps_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
)

// upath joins a path the way the machine being *described* writes it. The
// simulated macOS and Linux machines in this package use forward slashes on
// every host: filepath.Join would write the *host's* separator into a
// description of somebody else's filesystem, and the description would then
// stop answering the code under test (see ospath.go).
func upath(parts ...string) string { return strings.Join(parts, "/") }

// §6.1 rung 4 for the terminals that keep their background in a text file
// (§7.2). Each parser gets the real spelling from that terminal's own
// documentation, plus the near-misses that must not be mistaken for it.

func TestTerminalConfigBackground(t *testing.T) {
	const home = "/home/t"
	for _, tc := range []struct {
		name    string
		env     map[string]string
		path    string
		content string
		want    caps.Appearance
		wantHex string
	}{
		{
			name: "kitty",
			env:  map[string]string{"KITTY_WINDOW_ID": "1"},
			path: upath(home, ".config", "kitty", "kitty.conf"),
			content: "# Dracula\n" +
				"background_opacity 0.95\n" +
				"foreground #f8f8f2\n" +
				"background #282a36\n",
			want:    caps.Dark,
			wantHex: "#282a36",
		},
		{
			// The last assignment wins, which is kitty's own rule.
			name:    "kitty takes the last assignment",
			env:     map[string]string{"KITTY_WINDOW_ID": "1"},
			path:    upath(home, ".config", "kitty", "kitty.conf"),
			content: "background #000000\nbackground #fafafa\n",
			want:    caps.Light,
			wantHex: "#fafafa",
		},
		{
			name:    "kitty in the dotfile location",
			env:     map[string]string{"KITTY_WINDOW_ID": "1"},
			path:    upath(home, ".kitty", "kitty.conf"),
			content: "background #101010\n",
			want:    caps.Dark,
			wantHex: "#101010",
		},
		{
			name:    "ghostty",
			env:     map[string]string{"TERM_PROGRAM": "ghostty"},
			path:    upath(home, ".config", "ghostty", "config"),
			content: "# my config\ntheme = catppuccin\nbackground = #fdf6e3\nfont-size = 13\n",
			want:    caps.Light,
			wantHex: "#fdf6e3",
		},
		{
			name:    "ghostty without the hash",
			env:     map[string]string{"TERM_PROGRAM": "ghostty"},
			path:    upath(home, ".config", "ghostty", "config"),
			content: "background = 1d2021\n",
			want:    caps.Dark,
			wantHex: "#1d2021",
		},
		{
			name: "alacritty",
			env:  map[string]string{"ALACRITTY_WINDOW_ID": "12345"},
			path: upath(home, ".config", "alacritty", "alacritty.toml"),
			content: "[window]\nopacity = 0.9\n\n" +
				"[colors.primary]\nbackground = \"#1e1e2e\"\nforeground = \"#cdd6f4\"\n",
			want:    caps.Dark,
			wantHex: "#1e1e2e",
		},
		{
			// A background in some other section is not the primary one.
			name: "alacritty ignores other sections",
			env:  map[string]string{"ALACRITTY_WINDOW_ID": "12345"},
			path: upath(home, ".config", "alacritty", "alacritty.toml"),
			content: "[colors.selection]\nbackground = \"#000000\"\n\n" +
				"[colors.primary]\nbackground = \"0xfafafa\"\n",
			want:    caps.Light,
			wantHex: "#fafafa",
		},
		{
			name:    "XDG_CONFIG_HOME is searched first",
			env:     map[string]string{"KITTY_WINDOW_ID": "1", "XDG_CONFIG_HOME": "/xdg"},
			path:    upath("/xdg", "kitty", "kitty.conf"),
			content: "background #fafafa\n",
			want:    caps.Light,
			wantHex: "#fafafa",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := caps.Detect(caps.Options{
				Env:  fakeEnv(tc.env),
				Home: home,
				GOOS: "linux",
				ReadFile: func(path string) ([]byte, error) {
					if path == tc.path {
						return []byte(tc.content), nil
					}
					return nil, os.ErrNotExist
				},
			})
			if got.Appearance != tc.want {
				t.Errorf("appearance = %q, want %q", got.Appearance, tc.want)
			}
			if got.AppearanceSource != caps.AppearanceFromTermConf {
				t.Errorf("source = %q, want %q", got.AppearanceSource, caps.AppearanceFromTermConf)
			}
			if got.Background == nil {
				t.Fatal("no background colour reported")
			}
			if hex := hexOf(*got.Background); hex != tc.wantHex {
				t.Errorf("background = %s, want %s", hex, tc.wantHex)
			}
		})
	}
}

// The near-misses. Each of these has been mistaken for a background colour by
// some terminal-detection library or other.
func TestTerminalConfigNonAnswers(t *testing.T) {
	const home = "/home/t"
	for _, tc := range []struct {
		name    string
		env     map[string]string
		path    string
		content string
	}{
		{
			name:    "background_opacity is not background",
			env:     map[string]string{"KITTY_WINDOW_ID": "1"},
			path:    upath(home, ".config", "kitty", "kitty.conf"),
			content: "background_opacity 0.95\nbackground_image none\n",
		},
		{
			name:    "a ghostty comment is not a colour",
			env:     map[string]string{"TERM_PROGRAM": "ghostty"},
			path:    upath(home, ".config", "ghostty", "config"),
			content: "# background = #ffffff\n",
		},
		{
			name:    "a named colour is not one we can read",
			env:     map[string]string{"KITTY_WINDOW_ID": "1"},
			path:    upath(home, ".config", "kitty", "kitty.conf"),
			content: "background black\n",
		},
		{
			// §7.2 says the lua is not parsed, and the reason is that it is a
			// program rather than a file: evaluating a user's Lua to learn a
			// colour is not a trade this program makes.
			name:    "wezterm's lua is deliberately not read",
			env:     map[string]string{"TERM_PROGRAM": "WezTerm"},
			path:    upath(home, ".wezterm.lua"),
			content: `return { colors = { background = "#fafafa" } }`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := caps.Detect(caps.Options{
				Env:  fakeEnv(tc.env),
				Home: home,
				GOOS: "linux",
				ReadFile: func(path string) ([]byte, error) {
					if path == tc.path {
						return []byte(tc.content), nil
					}
					return nil, os.ErrNotExist
				},
			})
			if got.AppearanceSource != caps.AppearanceFromDefault {
				t.Errorf("source = %q, want the ladder to fall through to its default",
					got.AppearanceSource)
			}
		})
	}
}

// Terminal.app answers neither OSC 11 nor a readable colour key (§7.2), so it
// gets the coarse macOS signal §6.1 rung 4 names: which way the OS is dressed.
func TestAppleTerminalUsesTheOSAppearance(t *testing.T) {
	const home = "/home/t"
	for _, tc := range []struct {
		name    string
		fixture string
		want    caps.Appearance
	}{
		{"dark mode", "GlobalPreferences-dark.plist", caps.Dark},
		{"light mode", "GlobalPreferences-light.plist", caps.Light},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := caps.Detect(caps.Options{
				Env:  fakeEnv(map[string]string{"TERM_PROGRAM": "Apple_Terminal"}),
				Home: home,
				GOOS: "darwin",
				ReadFile: func(path string) ([]byte, error) {
					if filepath.Base(path) == ".GlobalPreferences.plist" {
						return os.ReadFile(filepath.Join("testdata", "f1", tc.fixture))
					}
					return nil, os.ErrNotExist
				},
			})
			if got.Appearance != tc.want {
				t.Errorf("appearance = %q, want %q", got.Appearance, tc.want)
			}
			if got.AppearanceSource != caps.AppearanceFromTermConf {
				t.Errorf("source = %q, want %q", got.AppearanceSource, caps.AppearanceFromTermConf)
			}
		})
	}
}

// A terminal preferences file is other people's data, and this is the code
// that runs against it. None of these may panic or answer.
func TestTerminalConfigSurvivesGarbage(t *testing.T) {
	const home = "/home/t"
	for _, content := range []string{
		"",
		"\x00\x00\x00\x00",
		"bplist00 but not really",
		"background",
		"background ",
		"[colors.primary]\nbackground =",
		string(make([]byte, 1<<16)),
	} {
		for _, kv := range []map[string]string{
			{"KITTY_WINDOW_ID": "1"},
			{"TERM_PROGRAM": "ghostty"},
			{"ALACRITTY_WINDOW_ID": "1"},
			{"TERM_PROGRAM": "iTerm.app"},
			{"TERM_PROGRAM": "Apple_Terminal"},
		} {
			got := caps.Detect(caps.Options{
				Env:      fakeEnv(kv),
				Home:     home,
				GOOS:     "darwin",
				ReadFile: func(string) ([]byte, error) { return []byte(content), nil },
			})
			if got.Appearance != caps.Light && got.Appearance != caps.Dark {
				t.Fatalf("%v with %q gave appearance %q", kv, truncate(content), got.Appearance)
			}
		}
	}
}

func truncate(s string) string {
	if len(s) > 24 {
		return s[:24] + "..."
	}
	return s
}

// A terminal is recognised by any of the things it publishes about itself:
// TERM_PROGRAM, its own variable, or TERM. Different versions of the same
// terminal set different subsets, so relying on one of them is how detection
// silently stops working after an upgrade.
func TestTerminalRecognition(t *testing.T) {
	const home = "/home/t"
	const conf = "background #101010\n"
	for _, kv := range []map[string]string{
		{"KITTY_WINDOW_ID": "1"},
		{"TERM": "xterm-kitty"},
		{"TERM_PROGRAM": "kitty"},
	} {
		got := caps.Detect(caps.Options{
			Env:  fakeEnv(kv),
			Home: home,
			GOOS: "linux",
			ReadFile: func(path string) ([]byte, error) {
				if path == upath(home, ".config", "kitty", "kitty.conf") {
					return []byte(conf), nil
				}
				return nil, os.ErrNotExist
			},
		})
		if got.AppearanceSource != caps.AppearanceFromTermConf {
			t.Errorf("%v was not recognised as kitty: source = %q", kv, got.AppearanceSource)
		}
	}

	// iTerm is recognised by its session variable too, which is what survives
	// a shell that clears TERM_PROGRAM.
	got := caps.Detect(caps.Options{
		Env:      fakeEnv(map[string]string{"ITERM_SESSION_ID": "w0t0p0:1234"}),
		Home:     f1Home,
		GOOS:     "darwin",
		ReadFile: f1Files(t, "com.googlecode.iterm2.plist", "GlobalPreferences-dark.plist"),
	})
	if got.Appearance != caps.Dark || got.AppearanceSource != caps.AppearanceFromTermConf {
		t.Errorf("ITERM_SESSION_ID alone gave %q from %q, want dark from the terminal's config",
			got.Appearance, got.AppearanceSource)
	}
}
