package caps_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
)

// F1, the founding bug, as a regression test (§6.1, §12.1).
//
// iTerm2's profile carries both a "Background Color" and a "Background Color
// (Dark)". With macOS in dark mode the second one is what is on the screen.
// Reading the first gave "light" for a terminal that was black, and a status
// line in the light palette on a black background is a status line nobody can
// read.
//
// The fixture under testdata/f1 is transcribed from the machine it happened
// on, down to the float literals, and it is checked in both the XML form a
// reviewer can read and the binary form macOS actually writes. The test runs
// on every OS: the failure was in the reading, not in the platform, and a
// regression test that only runs on a Mac is not a regression test for CI.

const f1Home = "/home/f1"

// f1Files fakes a home directory containing the fixture files.
func f1Files(t *testing.T, profile, appearance string) func(string) ([]byte, error) {
	t.Helper()
	itermPath := upath(f1Home, "Library", "Preferences", "com.googlecode.iterm2.plist")
	globalPath := upath(f1Home, "Library", "Preferences", ".GlobalPreferences.plist")
	return func(path string) ([]byte, error) {
		switch path {
		case itermPath:
			if profile == "" {
				return nil, os.ErrNotExist
			}
			return os.ReadFile(filepath.Join("testdata", "f1", profile))
		case globalPath:
			if appearance == "" {
				return nil, os.ErrNotExist
			}
			return os.ReadFile(filepath.Join("testdata", "f1", appearance))
		}
		return nil, os.ErrNotExist
	}
}

func TestF1ITermDarkVariantKey(t *testing.T) {
	for _, tc := range []struct {
		name       string
		profile    string
		appearance string
		env        map[string]string
		want       caps.Appearance
		wantRGB    string
	}{
		{
			// The bug itself. Without the variant key this answers "light".
			name:       "dark mode reads the (Dark) variant",
			profile:    "com.googlecode.iterm2.plist",
			appearance: "GlobalPreferences-dark.plist",
			want:       caps.Dark,
			wantRGB:    "#15191f",
		},
		{
			name:       "the same file in light mode reads the plain key",
			profile:    "com.googlecode.iterm2.plist",
			appearance: "GlobalPreferences-light.plist",
			want:       caps.Light,
			wantRGB:    "#fafafa",
		},
		{
			// macOS writes binary plists. The XML fixture is for the reader;
			// this one is what is actually on disk, and it must give the same
			// answer byte for byte.
			name:       "the binary plist macOS actually writes",
			profile:    "com.googlecode.iterm2.binary.plist",
			appearance: "GlobalPreferences-dark.plist",
			want:       caps.Dark,
			wantRGB:    "#15191f",
		},
		{
			// ITERM_PROFILE names the profile this session is using. The
			// reference implementation took New Bookmarks[0] unconditionally,
			// which is right on a single-profile setup and wrong here.
			name:       "ITERM_PROFILE selects the session's own profile",
			profile:    "com.googlecode.iterm2.plist",
			appearance: "GlobalPreferences-dark.plist",
			env:        map[string]string{"ITERM_PROFILE": "Solarized Light"},
			want:       caps.Light,
			wantRGB:    "#fdebdc",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kv := map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM": "xterm-256color"}
			for k, v := range tc.env {
				kv[k] = v
			}
			got := caps.Detect(caps.Options{
				Env:      env(kv),
				Home:     f1Home,
				GOOS:     "darwin",
				ReadFile: f1Files(t, tc.profile, tc.appearance),
			})
			if got.Appearance != tc.want {
				t.Errorf("appearance = %q, want %q", got.Appearance, tc.want)
			}
			if got.AppearanceSource != caps.AppearanceFromTermConf {
				t.Errorf("source = %q, want %q", got.AppearanceSource, caps.AppearanceFromTermConf)
			}
			if got.Background == nil {
				t.Fatal("no background colour was reported; doctor has nothing to show")
			}
			if hex := hexOf(*got.Background); hex != tc.wantRGB {
				t.Errorf("background = %s, want %s", hex, tc.wantRGB)
			}
		})
	}
}

// The plain key is what the reference read, and on this fixture it says
// "light". The test asserts the wrong answer explicitly so that anyone who
// "simplifies" the variant-key handling away sees exactly what they have
// re-introduced.
func TestF1PlainKeyIsTheWrongAnswer(t *testing.T) {
	got := caps.Detect(caps.Options{
		Env:      env(map[string]string{"TERM_PROGRAM": "iTerm.app"}),
		Home:     f1Home,
		GOOS:     "darwin",
		ReadFile: f1Files(t, "com.googlecode.iterm2.plist", ""), // appearance unknown
	})
	if got.Appearance != caps.Light {
		t.Fatalf("fixture no longer reproduces F1: with the OS appearance unknown "+
			"the plain key must be read, which gives light, got %q", got.Appearance)
	}
}

// A profile that does not keep separate light and dark colours shows its one
// "Background Color" in both modes. Preferring a variant there would invent
// the mirror image of F1.
func TestF1VariantKeyIsGatedOnTheProfileSwitch(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "f1", "com.googlecode.iterm2.plist"))
	if err != nil {
		t.Fatal(err)
	}
	off := strings.Replace(string(data),
		"<key>Use Separate Colors for Light and Dark Mode</key>\n\t\t\t<true/>",
		"<key>Use Separate Colors for Light and Dark Mode</key>\n\t\t\t<false/>", 1)
	if off == string(data) {
		t.Fatal("fixture no longer contains the switch this test turns off")
	}

	got := caps.Detect(caps.Options{
		Env:  env(map[string]string{"TERM_PROGRAM": "iTerm.app"}),
		Home: f1Home,
		GOOS: "darwin",
		ReadFile: func(path string) ([]byte, error) {
			if strings.HasSuffix(path, "com.googlecode.iterm2.plist") {
				return []byte(off), nil
			}
			return os.ReadFile(filepath.Join("testdata", "f1", "GlobalPreferences-dark.plist"))
		},
	})
	if got.Appearance != caps.Light {
		t.Errorf("appearance = %q, want light: with the profile's switch off the "+
			"plain Background Color is what is on the screen in both modes", got.Appearance)
	}
}
