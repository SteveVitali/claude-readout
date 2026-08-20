package caps

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// §6.3's resolution ladders, all three of them, run from whichever machine is
// running the tests. That is the whole reason Options carries GOOS, ReadDir
// and Run: a Windows path that is only exercised on Windows is a path that is
// exercised once a release, and §7.1 promises six targets.

// fakeFS is a filesystem described by its files. Directory listings are
// derived from the paths, so a test states what exists and nothing else.
type fakeFS struct {
	files map[string]string // path -> contents
	sep   string
}

func newFakeFS(sep string, files map[string]string) *fakeFS {
	return &fakeFS{files: files, sep: sep}
}

func (f *fakeFS) readFile(path string) ([]byte, error) {
	if s, ok := f.files[path]; ok {
		return []byte(s), nil
	}
	return nil, os.ErrNotExist
}

func (f *fakeFS) readDir(dir string) ([]DirEntry, error) {
	prefix := dir + f.sep
	seen := map[string]bool{}
	var out []DirEntry
	found := false
	for path := range f.files {
		if !strings.HasPrefix(path, prefix) {
			continue
		}
		found = true
		rest := path[len(prefix):]
		name, _, isDir := strings.Cut(rest, f.sep)
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, DirEntry{Name: name, IsDir: isDir})
	}
	if !found {
		return nil, os.ErrNotExist
	}
	return out, nil
}

func fixedEnv(pairs map[string]string) Env {
	return func(k string) (string, bool) {
		v, ok := pairs[k]
		return v, ok
	}
}

func refuseToRun(time.Duration, string, ...string) (string, error) {
	return "", errors.New("no subprocess in this test")
}

// upath joins a path the way the machine being *described* writes it. Every
// simulated macOS and Linux machine below uses forward slashes, on every host
// — filepath.Join would write the host's separator into a description of
// somebody else's filesystem, and the description would stop answering (see
// ospath.go).
func upath(parts ...string) string { return strings.Join(parts, "/") }

// fixtureBytes loads a transcribed fixture font as a string, for fakeFS.
func fixtureBytes(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "fonts", name+".ttf"))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return string(b)
}

func TestConfiguredFontFamilyPerTerminal(t *testing.T) {
	const home = "/home/u"
	for _, tc := range []struct {
		name       string
		env        map[string]string
		files      map[string]string
		goos       string
		wantFamily string
		wantSource FontSource
	}{
		{
			name: "kitty takes the last assignment and ignores auto",
			env:  map[string]string{"TERM": "xterm-kitty"},
			files: map[string]string{
				upath(home, ".config", "kitty", "kitty.conf"): "font_family auto\nfont_size 13\nfont_family JetBrains Mono\n",
			},
			wantFamily: "JetBrains Mono",
			wantSource: FontFromKitty,
		},
		{
			name: "kitty does not mistake font_size for font_family",
			env:  map[string]string{"KITTY_WINDOW_ID": "1"},
			files: map[string]string{
				upath(home, ".config", "kitty", "kitty.conf"): "font_size 13\n",
			},
			wantFamily: "",
		},
		{
			name: "ghostty, quoted, past a comment",
			env:  map[string]string{"TERM_PROGRAM": "ghostty"},
			files: map[string]string{
				upath(home, ".config", "ghostty", "config"): "# font-family = Wrong\nfont-family = \"Cascadia Code NF\"\n",
			},
			wantFamily: "Cascadia Code NF",
			wantSource: FontFromGhostty,
		},
		{
			name: "alacritty only inside [font.normal]",
			env:  map[string]string{"TERM_PROGRAM": "alacritty"},
			files: map[string]string{
				upath(home, ".config", "alacritty", "alacritty.toml"): "" +
					"[font.bold]\nfamily = \"Wrong\"\n\n[font.normal]\nfamily = \"DejaVu Sans Mono\"\n",
			},
			wantFamily: "DejaVu Sans Mono",
			wantSource: FontFromAlacritty,
		},
		{
			name:       "wezterm is deliberately not read",
			env:        map[string]string{"TERM_PROGRAM": "WezTerm"},
			files:      map[string]string{upath(home, ".wezterm.lua"): "return { font = 'Monaco' }"},
			wantFamily: "",
		},
		{
			name: "windows terminal, comments and all",
			goos: "windows",
			env:  map[string]string{"LOCALAPPDATA": `C:\Users\u\AppData\Local`},
			files: map[string]string{
				`C:\Users\u\AppData\Local\Packages\Microsoft.WindowsTerminal_8wekyb3d8bbwe\LocalState\settings.json`: `{
					// the profile defaults
					"profiles": { "defaults": { "font": { "face": "Cascadia Mono" } } } /* and a block comment */
				}`,
			},
			wantFamily: "Cascadia Mono",
			wantSource: FontFromWindows,
		},
		{
			name: "windows terminal, the pre-1.9 spelling",
			goos: "windows",
			env:  map[string]string{"LOCALAPPDATA": `C:\Users\u\AppData\Local`},
			files: map[string]string{
				`C:\Users\u\AppData\Local\Microsoft\Windows Terminal\settings.json`: `{"profiles":{"defaults":{"fontFace":"Consolas"}}}`,
			},
			wantFamily: "Consolas",
			wantSource: FontFromWindows,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			goos := tc.goos
			if goos == "" {
				goos = "darwin"
			}
			sep := "/"
			if goos == "windows" {
				sep = `\`
			}
			fs := newFakeFS(sep, tc.files)
			o := Options{
				Env: fixedEnv(tc.env), Home: home, GOOS: goos,
				ReadFile: fs.readFile, ReadDir: fs.readDir, Run: refuseToRun,
			}
			family, source, ok := o.withDefaults().configuredFontFamily()
			if family != tc.wantFamily {
				t.Errorf("family = %q, want %q", family, tc.wantFamily)
			}
			if ok != (tc.wantFamily != "") {
				t.Errorf("ok = %v for family %q", ok, family)
			}
			if tc.wantSource != "" && source != tc.wantSource {
				t.Errorf("source = %q, want %q", source, tc.wantSource)
			}
		})
	}
}

// The iTerm profile is read for its font exactly as it is read for its colour,
// and the same ITERM_PROFILE rule picks which profile.
func TestITermFontFamilyUsesTheSessionProfile(t *testing.T) {
	const home = "/home/u"
	profile, err := os.ReadFile(filepath.Join("testdata", "f1", "com.googlecode.iterm2.plist"))
	if err != nil {
		t.Fatal(err)
	}
	fs := newFakeFS("/", map[string]string{
		upath(home, "Library", "Preferences", itermPrefs): string(profile),
	})
	for _, tc := range []struct{ profileName, want string }{
		{"", "Monaco"},               // the Default Bookmark Guid
		{"Default", "Monaco"},        // named explicitly
		{"Solarized Light", "Menlo"}, // the session's own profile
		{"Nonexistent", "Monaco"},    // falls back to the default profile
	} {
		name := tc.profileName
		if name == "" {
			name = "(unset)"
		}
		t.Run(name, func(t *testing.T) {
			pairs := map[string]string{"TERM_PROGRAM": "iTerm.app"}
			if tc.profileName != "" {
				pairs["ITERM_PROFILE"] = tc.profileName
			}
			o := Options{Env: fixedEnv(pairs), Home: home, GOOS: "darwin",
				ReadFile: fs.readFile, ReadDir: fs.readDir, Run: refuseToRun}
			got, ok := o.withDefaults().itermFontFamily()
			if !ok || got != tc.want {
				t.Errorf("family = %q, %v; want %q", got, ok, tc.want)
			}
		})
	}
}

// The second half: a family name to a file on disk, confirmed by the font's
// own name table.
func TestFindFontFileConfirmsWithTheNameTable(t *testing.T) {
	const dir = "/System/Library/Fonts"
	files := map[string]string{
		// Two files share a prefix, and the shorter stem is not always the
		// right answer — the name table is what decides.
		upath(dir, "CascadiaCode.ttf"):   fixtureBytes(t, "cascadia-code"),
		upath(dir, "CascadiaCodeNF.ttf"): fixtureBytes(t, "cascadia-code-nf"),
		upath(dir, "Monaco.ttf"):         fixtureBytes(t, "monaco"),
		// A file whose name matches nothing and whose bytes are not a font.
		upath(dir, "Broken.ttf"): "not a font at all",
		// A non-font that must be skipped by extension.
		upath(dir, "fonts.list"): "ignore me",
	}
	fs := newFakeFS("/", files)
	o := Options{Env: fixedEnv(nil), GOOS: "darwin", ReadFile: fs.readFile, ReadDir: fs.readDir, Run: refuseToRun}

	for _, tc := range []struct {
		family string
		want   string
	}{
		{"Monaco", upath(dir, "Monaco.ttf")},
		{"Cascadia Code", upath(dir, "CascadiaCode.ttf")},
		{"Cascadia Code NF", upath(dir, "CascadiaCodeNF.ttf")},
		{"cascadia code", upath(dir, "CascadiaCode.ttf")}, // case and spacing do not matter
		{"Comic Sans MS", ""},                             // not installed
		{"", ""},
	} {
		t.Run(tc.family, func(t *testing.T) {
			got, ok := o.withDefaults().findFontFile(tc.family)
			if got != tc.want || ok != (tc.want != "") {
				t.Errorf("findFontFile(%q) = %q, %v; want %q", tc.family, got, ok, tc.want)
			}
		})
	}
}

// Windows keeps Consolas in consola.ttf and the mapping between the two in a
// registry key this program does not read. The filename abbreviates the family
// rather than extending it, so it is matched the other way round — and only
// accepted once the font's own name table has confirmed it.
func TestFindFontFileMatchesAnAbbreviatedFilename(t *testing.T) {
	const dir = `C:\Windows\Fonts`
	font := func(family string) string {
		return string(buildSFNT(map[string][]byte{
			"cmap": wrapCmap(handFormat4, 3, 1),
			"name": buildNameTable(family),
		}))
	}
	fs := newFakeFS(`\`, map[string]string{
		dir + `\consola.ttf`:  font("Consolas"),
		dir + `\consolab.ttf`: font("Consolas Bold"),
		// A short stem that abbreviates nothing in the family being looked for.
		dir + `\cour.ttf`: font("Courier New"),
	})
	o := Options{Env: fixedEnv(map[string]string{"WINDIR": `C:\Windows`}), GOOS: "windows",
		ReadFile: fs.readFile, ReadDir: fs.readDir, Run: refuseToRun}

	got, ok := o.withDefaults().findFontFile("Consolas")
	if !ok || got != dir+`\consola.ttf` {
		t.Errorf("findFontFile(\"Consolas\") = %q, %v; want %q", got, ok, dir+`\consola.ttf`)
	}
	// And an abbreviation the name table does not confirm is not an answer.
	if got, ok := o.withDefaults().findFontFile("Consolidated Sans"); ok {
		t.Errorf("an unconfirmed abbreviation resolved to %q", got)
	}
}

// macOS's SF Mono is stored as SFNSMono.ttf and names itself ".SF NS Mono".
// Neither spelling is the one a terminal displays, which is what the alias
// table is for.
func TestFindFontFileFollowsTheSystemFontAlias(t *testing.T) {
	const dir = "/System/Library/Fonts"
	sfMono := buildSFNT(map[string][]byte{
		"cmap": wrapCmap(handFormat4, 3, 1),
		"name": buildNameTable(".SF NS Mono"),
	})
	fs := newFakeFS("/", map[string]string{upath(dir, "SFNSMono.ttf"): string(sfMono)})
	o := Options{Env: fixedEnv(nil), GOOS: "darwin", ReadFile: fs.readFile, ReadDir: fs.readDir, Run: refuseToRun}
	got, ok := o.withDefaults().findFontFile("SF Mono")
	if !ok || got != upath(dir, "SFNSMono.ttf") {
		t.Errorf("findFontFile(\"SF Mono\") = %q, %v", got, ok)
	}
}

// Linux resolves through fontconfig, which answers both halves at once.
func TestResolveFontOnLinuxUsesFontconfig(t *testing.T) {
	const home = "/home/u"
	var asked []string
	run := func(_ time.Duration, name string, args ...string) (string, error) {
		asked = append(asked, name+" "+strings.Join(args, " "))
		return "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf\tDejaVu Sans Mono,DejaVu Sans Mono Book\n", nil
	}
	fs := newFakeFS("/", map[string]string{
		upath(home, ".config", "kitty", "kitty.conf"): "font_family DejaVu Sans Mono\n",
	})
	o := Options{
		Env: fixedEnv(map[string]string{"TERM": "xterm-kitty"}), Home: home, GOOS: "linux",
		ReadFile: fs.readFile, ReadDir: fs.readDir, Run: run,
	}
	f, ok := o.ResolveFont()
	if !ok {
		t.Fatal("fontconfig answered but resolution failed")
	}
	if f.Path != "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf" {
		t.Errorf("path = %q", f.Path)
	}
	if f.Family != "DejaVu Sans Mono" {
		t.Errorf("family = %q", f.Family)
	}
	// The configured family is what the user asked for, so the source names
	// where it came from rather than the tool that found the file.
	if f.Source != FontFromKitty {
		t.Errorf("source = %q, want %q", f.Source, FontFromKitty)
	}
	if len(asked) != 1 || !strings.Contains(asked[0], "DejaVu Sans Mono") {
		t.Errorf("fc-match invocations: %v", asked)
	}
}

// With no terminal configuration, fontconfig is asked for the alias every
// Linux has, and its own answer names the family.
func TestResolveFontOnLinuxFallsBackToMonospace(t *testing.T) {
	run := func(_ time.Duration, _ string, args ...string) (string, error) {
		if args[len(args)-1] != "monospace" {
			t.Errorf("fc-match asked for %q, want monospace", args[len(args)-1])
		}
		return "/usr/share/fonts/X11/misc/fixed.ttf\tFixed\n", nil
	}
	fs := newFakeFS("/", map[string]string{})
	o := Options{Env: fixedEnv(nil), Home: "/home/u", GOOS: "linux",
		ReadFile: fs.readFile, ReadDir: fs.readDir, Run: run}
	f, ok := o.ResolveFont()
	if !ok || f.Family != "Fixed" || f.Source != FontFromFontconfig {
		t.Errorf("ResolveFont() = %+v, %v", f, ok)
	}
}

// No fontconfig, no configured family, nothing installed: §6.3 says the answer
// is `unicode`, and that is what an unresolved font must produce.
func TestResolveFontUnresolvedIsNotAFailure(t *testing.T) {
	fs := newFakeFS("/", map[string]string{})
	for _, goos := range []string{"darwin", "linux", "windows", "freebsd"} {
		t.Run(goos, func(t *testing.T) {
			o := Options{Env: fixedEnv(nil), Home: "/home/u", GOOS: goos,
				ReadFile: fs.readFile, ReadDir: fs.readDir, Run: refuseToRun}
			if _, ok := o.ResolveFont(); ok {
				t.Error("resolved a font from an empty machine")
			}
			m, ok := o.MeasureTier()
			if ok {
				t.Error("measured a tier with no font")
			}
			if m.Tier != Unicode {
				t.Errorf("tier = %q, want %q — the documented fallback", m.Tier, Unicode)
			}
		})
	}
}

// A font file that resolves but does not parse degrades the same way.
func TestMeasureTierOnAnUnparseableFont(t *testing.T) {
	const dir = "/System/Library/Fonts"
	fs := newFakeFS("/", map[string]string{upath(dir, "Monaco.ttf"): "\x00\x01\x00\x00 truncated"})
	o := Options{
		Env:      fixedEnv(map[string]string{"TERM_PROGRAM": "ghostty"}),
		Home:     "/home/u",
		GOOS:     "darwin",
		ReadFile: withFile(fs.readFile, "/home/u/.config/ghostty/config", "font-family = Monaco\n"),
		ReadDir:  fs.readDir,
		Run:      refuseToRun,
	}
	m, ok := o.MeasureTier()
	if ok {
		t.Error("an unparseable font produced a measurement")
	}
	if m.Tier != Unicode {
		t.Errorf("tier = %q, want %q", m.Tier, Unicode)
	}
}

func withFile(base func(string) ([]byte, error), path, contents string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if p == path {
			return []byte(contents), nil
		}
		return base(p)
	}
}

// The Linux font directories nest; the walk must reach them and must stop.
func TestWalkFontDirIsDepthBounded(t *testing.T) {
	deep := "/usr/share/fonts"
	files := map[string]string{
		"/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf": fixtureBytes(t, "dejavu-sans-mono"),
	}
	// One level past the limit.
	tooDeep := deep + "/a/b/c/d/Monaco.ttf"
	files[tooDeep] = fixtureBytes(t, "monaco")
	fs := newFakeFS("/", files)
	o := Options{Env: fixedEnv(nil), Home: "", GOOS: "linux",
		ReadFile: fs.readFile, ReadDir: fs.readDir, Run: refuseToRun}.withDefaults()

	if got, ok := o.findFontFile("DejaVu Sans Mono"); !ok || !strings.HasSuffix(got, "DejaVuSansMono.ttf") {
		t.Errorf("nested font not found: %q, %v", got, ok)
	}
	if got, ok := o.findFontFile("Monaco"); ok {
		t.Errorf("walked past the depth bound and found %q", got)
	}
}

func TestNormaliseFamily(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"Monaco", "monaco"},
		{"  Cascadia Code NF  ", "cascadiacodenf"},
		{"JetBrains-Mono_Regular", "jetbrainsmono"},
		{"SFMono-Regular", "sfmono"},
		{".SF NS Mono", "sfnsmono"},
		{`"DejaVu Sans Mono"`, "dejavusansmono"},
		{"Iosevka Book", "iosevka"},
		{"", ""},
		{"Regular", "regular"}, // trimming to nothing keeps the whole name
	} {
		if got := normaliseFamily(tc.in); got != tc.want {
			t.Errorf("normaliseFamily(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTrimFontSize(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"Monaco 12", "Monaco"},
		{"MesloLGS-NF-Regular 13.5", "MesloLGS-NF-Regular"},
		{"Cascadia Code NF", "Cascadia Code NF"},
		{"Monaco", "Monaco"},
		{"", ""},
	} {
		if got := trimFontSize(tc.in); got != tc.want {
			t.Errorf("trimFontSize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestUnquoteTakesTheFirstOfAFallbackList(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`"Monaco"`, "Monaco"},
		{`'Monaco'`, "Monaco"},
		{`Monaco, Menlo, monospace`, "Monaco"},
		{`"Cascadia Code", monospace`, "Cascadia Code"},
		{"Monaco", "Monaco"},
	} {
		if got := unquote(tc.in); got != tc.want {
			t.Errorf("unquote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Windows Terminal ships a settings.json full of comments, which
// encoding/json rejects. Strings must survive intact.
func TestStripJSONComments(t *testing.T) {
	in := `{
		// a line comment with a "quote and a /* fake block
		"path": "C:\\Users\\me // not a comment",
		"url": "https://example.com/*x*/",
		/* a real
		   block comment */
		"profiles": { "defaults": { "font": { "face": "Cascadia Mono" } } }
	}`
	out := string(stripJSONComments([]byte(in)))
	if !strings.Contains(out, `C:\\Users\\me // not a comment`) {
		t.Errorf("stripped inside a string: %s", out)
	}
	if !strings.Contains(out, "https://example.com/*x*/") {
		t.Errorf("stripped inside a URL: %s", out)
	}
	if strings.Contains(out, "a line comment") || strings.Contains(out, "block comment") {
		t.Errorf("comment survived: %s", out)
	}
	face, ok := windowsTerminalFace([]byte(in))
	if !ok || face != "Cascadia Mono" {
		t.Errorf("face = %q, %v", face, ok)
	}
}

func TestWindowsTerminalFaceOnGarbage(t *testing.T) {
	for _, in := range []string{"", "{", "[]", `{"profiles":{}}`, `{"profiles":{"defaults":{"font":{}}}}`} {
		if face, ok := windowsTerminalFace([]byte(in)); ok {
			t.Errorf("windowsTerminalFace(%q) = %q, true", in, face)
		}
	}
}

// The regression that made the Windows runner advisory for a release: every
// path these ladders build belongs to the machine being described, so it must
// be spelled the way *that* machine spells it and not the way this one does.
// Before this, a Windows runner asked a described macOS filesystem for
// `\System\Library\Fonts\Monaco.ttf`, got nothing, and reported the font
// unresolvable — on the one platform whose own ladder nobody else runs.
func TestSimulatedPathsUseTheSimulatedSeparator(t *testing.T) {
	for _, tc := range []struct {
		goos, home, dir, sep, wrong string
	}{
		{goos: "darwin", home: "/home/mac", dir: "/System/Library/Fonts", sep: "/", wrong: `\`},
		{goos: "linux", home: "/home/tux", dir: "/usr/share/fonts", sep: "/", wrong: `\`},
		{goos: "windows", home: `C:\Users\me`, dir: `C:\Windows\Fonts`, sep: `\`, wrong: "/"},
	} {
		t.Run(tc.goos, func(t *testing.T) {
			o := Options{Env: fixedEnv(map[string]string{"WINDIR": `C:\Windows`}),
				Home: tc.home, GOOS: tc.goos, Run: refuseToRun}

			// Every directory the search order names, and every path handed
			// to the reader while walking one.
			var visited []string
			visited = append(visited, o.fontDirs()...)
			o.ReadDir = func(dir string) ([]DirEntry, error) {
				if dir != tc.dir {
					return nil, os.ErrNotExist
				}
				return []DirEntry{{Name: "sub", IsDir: true}, {Name: "Monaco.ttf"}}, nil
			}
			o.ReadFile = func(path string) ([]byte, error) {
				visited = append(visited, path)
				return nil, os.ErrNotExist
			}
			o.withDefaults().walkFontDir(tc.dir, 0, func(path, _ string) bool {
				visited = append(visited, path)
				return true
			})
			o.withDefaults().findFontFile("Monaco")

			if len(visited) < 2 {
				t.Fatalf("nothing was visited: %v", visited)
			}
			for _, p := range visited {
				// A drive letter is not a separator, and neither is a bare
				// directory name: only a path that mixes in the *other*
				// platform's separator is the bug.
				if strings.Contains(p, tc.wrong) {
					t.Errorf("%s path %q contains %q; this machine's separator leaked in",
						tc.goos, p, tc.wrong)
				}
				if !strings.Contains(p, tc.sep) {
					t.Errorf("%s path %q is not joined with %q", tc.goos, p, tc.sep)
				}
			}
		})
	}
}
