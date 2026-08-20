package caps

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// §6.3's first half: which font is this terminal actually drawing with, and
// where does that font live?
//
// §7.1 gives three answers and §6.3 gives three mechanisms — CoreText config
// on macOS, fontconfig on Linux, Windows Terminal's settings on Windows — but
// they are three answers to two questions, and the two questions are the same
// everywhere:
//
//  1. What *family* did the user configure? That comes out of the terminal's
//     own configuration file, which §7.2 already maps and background.go
//     already reads. One more key per terminal.
//  2. Which *file* is that family? On Linux fontconfig answers directly. On
//     macOS and Windows it is a search of the platform's font directories,
//     confirmed against each candidate's own `name` table so that a filename
//     that merely looks right cannot be mistaken for the font.
//
// The OS is a parameter rather than a build tag. Font resolution is the part
// of this program most likely to be wrong on a platform its author does not
// use daily, so all three ladders are pure functions of injected inputs and
// all three are tested on every platform — the same trade §6.1 rung 4 already
// makes with ReadFile, and the reason F1 became a fixture instead of a
// footnote.

// Font is the font a terminal draws with.
type Font struct {
	// Family is the name the user configured, as they spelled it.
	Family string
	// Path is the file it resolved to. Empty means the family is known but the
	// file is not — which §6.3 says to treat as `unicode`, not as `ascii`.
	Path string
	// Source names how the family was learned, for `doctor`.
	Source FontSource
}

// FontSource names the rung that produced a font family.
type FontSource string

const (
	FontFromITerm      FontSource = "iTerm2 profile"
	FontFromKitty      FontSource = "kitty.conf"
	FontFromGhostty    FontSource = "ghostty config"
	FontFromAlacritty  FontSource = "alacritty.toml"
	FontFromWindows    FontSource = "Windows Terminal settings.json"
	FontFromFontconfig FontSource = "fc-match"
	FontFromDefault    FontSource = "platform default monospace"
)

// fcMatchTimeout bounds the one subprocess this axis is allowed. fontconfig is
// normally instant; the timeout exists so that a stale font cache being
// rebuilt degrades the measurement rather than stalling the command that
// asked for it.
const fcMatchTimeout = 2 * time.Second

// DirEntry is the little of os.DirEntry this package needs. It is its own type
// so that a test can describe a Windows font directory on a Mac.
type DirEntry struct {
	Name  string
	IsDir bool
}

// OSReadDir lists a real directory.
func OSReadDir(dir string) ([]DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]DirEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, DirEntry{Name: e.Name(), IsDir: e.IsDir()})
	}
	return out, nil
}

// OSRun executes a helper with a hard timeout. fc-match is the only command
// this package runs, and only on Linux; everything else it needs, it reads.
func OSRun(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}

// withDefaults fills in the real-world readers for anything a caller left nil.
func (o Options) withDefaults() Options {
	if o.Env == nil {
		o.Env = OSEnv
	}
	if o.GOOS == "" {
		o.GOOS = runtimeGOOS
	}
	if o.ReadDir == nil {
		o.ReadDir = OSReadDir
	}
	if o.Run == nil {
		o.Run = OSRun
	}
	return o
}

// ResolveFont walks §6.3's resolution ladder for the running platform.
func (o Options) ResolveFont() (Font, bool) {
	o = o.withDefaults()

	family, source, ok := o.configuredFontFamily()
	if o.GOOS == "linux" {
		// fontconfig is the platform's own answer to both questions at once,
		// and it knows about the aliases ("monospace", "DejaVu Sans Mono") and
		// the user's fontconfig rules that a directory scan cannot.
		if f, ok := o.fcMatch(family); ok {
			if family != "" {
				f.Source = source
			}
			return f, true
		}
	}
	if !ok {
		// Nothing said which font. §6.3's fallback is not "give up" — it is
		// `unicode`, which is what an unresolved Font yields — but the
		// platform default is worth trying first, because on macOS it is right
		// far more often than not: Terminal.app's factory font is SF Mono and
		// its predecessor is Menlo, and neither publishes a readable font key.
		family, source = o.defaultFontFamily(), FontFromDefault
		if family == "" {
			return Font{}, false
		}
	}

	path, found := o.findFontFile(family)
	return Font{Family: family, Path: path, Source: source}, found
}

// configuredFontFamily reads the font key out of the terminal's own
// configuration, one row per terminal §7.2 names — the same recognition
// switch, and the same decisions about which files this program will and will
// not read, as the background ladder.
func (o Options) configuredFontFamily() (string, FontSource, bool) {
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
		if f, ok := o.itermFontFamily(); ok {
			return f, FontFromITerm, true
		}
	case is("kitty", "KITTY_WINDOW_ID", "kitty"):
		if f, ok := o.parseTerminalConfigString(o.configPaths("kitty", "kitty.conf"), kittyFontFamily); ok {
			return f, FontFromKitty, true
		}
	case is("ghostty", "GHOSTTY_RESOURCES_DIR", "ghostty"):
		if f, ok := o.parseTerminalConfigString(o.configPaths("ghostty", "config"), ghosttyFontFamily); ok {
			return f, FontFromGhostty, true
		}
	case is("alacritty", "ALACRITTY_WINDOW_ID", "alacritty"):
		if f, ok := o.parseTerminalConfigString(o.configPaths("alacritty", "alacritty.toml"), alacrittyFontFamily); ok {
			return f, FontFromAlacritty, true
		}
	case is("wezterm", "WEZTERM_EXECUTABLE"):
		// .wezterm.lua is a program, not a config file (§7.2), and this
		// program does not execute a user's Lua to learn a font name any more
		// than it does to learn a colour.
		return "", "", false
	}

	// Windows Terminal does not set TERM_PROGRAM, and it is the shell inside
	// it that this runs in, so it is tried by file rather than by recognition.
	if o.GOOS == "windows" {
		if f, ok := o.windowsTerminalFontFamily(); ok {
			return f, FontFromWindows, true
		}
	}
	return "", "", false
}

// itermFontFamily reads iTerm2's "Normal Font", which is a PostScript name
// followed by a point size — "Monaco 12".
func (o Options) itermFontFamily() (string, bool) {
	if o.Home == "" {
		return "", false
	}
	data, err := o.readFile(o.join(o.Home, "Library", "Preferences", itermPrefs))
	if err != nil {
		return "", false
	}
	root, err := parsePlist(data)
	if err != nil {
		return "", false
	}
	prefs, ok := plistDict(root)
	if !ok {
		return "", false
	}
	profile, ok := o.itermProfile(prefs)
	if !ok {
		return "", false
	}
	spec, _ := profile[itermFontKey].(string)
	return trimFontSize(spec), spec != ""
}

const itermFontKey = "Normal Font"

// trimFontSize drops the point size a font specification carries, so that
// "Monaco 12" and "MesloLGS-NF-Regular 13" both name a family.
func trimFontSize(spec string) string {
	spec = strings.TrimSpace(spec)
	if i := strings.LastIndexByte(spec, ' '); i > 0 {
		if _, err := strconv.ParseFloat(spec[i+1:], 64); err == nil {
			return strings.TrimSpace(spec[:i])
		}
	}
	return spec
}

func kittyFontFamily(data []byte) (string, bool) {
	var found string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		rest, ok := strings.CutPrefix(line, "font_family")
		if !ok || rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
			continue
		}
		if v := strings.TrimSpace(rest); v != "" && !strings.EqualFold(v, "auto") {
			found = unquote(v) // kitty's own parser takes the last assignment.
		}
	}
	return found, found != ""
}

func ghosttyFontFamily(data []byte) (string, bool) {
	var found string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			continue
		}
		key, value, cut := strings.Cut(line, "=")
		if !cut || strings.TrimSpace(key) != "font-family" {
			continue
		}
		if v := unquote(strings.TrimSpace(value)); v != "" {
			found = v
		}
	}
	return found, found != ""
}

// alacrittyFontFamily reads `[font.normal] family`, with the same hand-rolled
// line scanner the background reader uses and for the same reason: this runs
// before any config has been resolved and must not be able to fail because a
// different program's file has a syntax error somewhere else in it.
func alacrittyFontFamily(data []byte) (string, bool) {
	section := ""
	var found string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(line, "[]")
			continue
		}
		if section != "font.normal" {
			continue
		}
		key, value, cut := strings.Cut(line, "=")
		if !cut || strings.TrimSpace(key) != "family" {
			continue
		}
		if v := unquote(strings.TrimSpace(value)); v != "" {
			found = v
		}
	}
	return found, found != ""
}

// windowsTerminalFontFamily reads `profiles.defaults.font.face` from Windows
// Terminal's settings.json.
//
// §6.3 offers "settings.json / registry". This reads the file: the registry
// holds the *installed* fonts, which is the second question, and that one is
// answered here by listing the same two directories the registry indexes —
// without a dependency (invariant 11) and without a subprocess.
func (o Options) windowsTerminalFontFamily() (string, bool) {
	local, ok := o.Env("LOCALAPPDATA")
	if !ok || local == "" {
		return "", false
	}
	for _, rel := range []string{
		// The Store build, then the unpackaged/preview builds.
		`Packages\Microsoft.WindowsTerminal_8wekyb3d8bbwe\LocalState\settings.json`,
		`Microsoft\Windows Terminal\settings.json`,
		`Packages\Microsoft.WindowsTerminalPreview_8wekyb3d8bbwe\LocalState\settings.json`,
	} {
		data, err := o.readFile(o.join(local, rel))
		if err != nil {
			continue
		}
		if face, ok := windowsTerminalFace(data); ok {
			return face, true
		}
	}
	return "", false
}

// windowsTerminalFace decodes the one path through settings.json that matters.
// Windows Terminal's settings file permits comments, so a failed decode is not
// unusual and is not an error: it means this rung has no answer.
func windowsTerminalFace(data []byte) (string, bool) {
	var s struct {
		Profiles struct {
			Defaults struct {
				Font struct {
					Face string `json:"face"`
				} `json:"font"`
				// The pre-1.9 spelling, still written by older profiles.
				FontFace string `json:"fontFace"`
			} `json:"defaults"`
		} `json:"profiles"`
	}
	if err := json.Unmarshal(stripJSONComments(data), &s); err != nil {
		return "", false
	}
	if f := strings.TrimSpace(s.Profiles.Defaults.Font.Face); f != "" {
		return f, true
	}
	f := strings.TrimSpace(s.Profiles.Defaults.FontFace)
	return f, f != ""
}

// stripJSONComments removes the // and /* */ comments Windows Terminal's own
// settings file ships with, which encoding/json rejects. Strings are tracked
// so that a URL or a Windows path inside a value is not mistaken for one.
func stripJSONComments(data []byte) []byte {
	out := make([]byte, 0, len(data))
	inString, escaped := false, false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if inString {
			out = append(out, c)
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch {
		case c == '"':
			inString = true
			out = append(out, c)
		case c == '/' && i+1 < len(data) && data[i+1] == '/':
			for i < len(data) && data[i] != '\n' {
				i++
			}
			out = append(out, '\n')
		case c == '/' && i+1 < len(data) && data[i+1] == '*':
			i += 2
			for i+1 < len(data) && !(data[i] == '*' && data[i+1] == '/') {
				i++
			}
			i++
		default:
			out = append(out, c)
		}
	}
	return out
}

// defaultFontFamily is the platform's factory monospace, tried when no
// terminal published a font key.
func (o Options) defaultFontFamily() string {
	switch o.GOOS {
	case "darwin":
		// Terminal.app's factory font since Mojave, with its predecessor as
		// the second candidate; findFontFile takes whichever is installed.
		return "SF Mono"
	case "windows":
		return "Cascadia Mono"
	}
	return ""
}

// fontDirs is where a platform keeps its fonts, in search order: the user's
// own first, because a font they installed is the one they configured.
func (o Options) fontDirs() []string {
	var dirs []string
	switch o.GOOS {
	case "darwin":
		if o.Home != "" {
			dirs = append(dirs, o.join(o.Home, "Library", "Fonts"))
		}
		dirs = append(dirs,
			"/Library/Fonts",
			"/System/Library/Fonts",
			"/System/Library/Fonts/Supplemental",
		)
	case "windows":
		if local, ok := o.Env("LOCALAPPDATA"); ok && local != "" {
			dirs = append(dirs, o.join(local, "Microsoft", "Windows", "Fonts"))
		}
		windir, ok := o.Env("WINDIR")
		if !ok || windir == "" {
			windir = `C:\Windows`
		}
		dirs = append(dirs, o.join(windir, "Fonts"))
	default:
		if o.Home != "" {
			dirs = append(dirs,
				o.join(o.Home, ".local", "share", "fonts"),
				o.join(o.Home, ".fonts"),
			)
		}
		dirs = append(dirs, "/usr/local/share/fonts", "/usr/share/fonts")
	}
	return dirs
}

// fontExtensions are the container formats ParseFont opens.
var fontExtensions = map[string]bool{".ttf": true, ".ttc": true, ".otf": true, ".otc": true}

// maxFontDirDepth bounds the walk. macOS and Windows keep fonts in flat
// directories; Linux nests them a few levels under /usr/share/fonts. Three is
// past the deepest real layout and short of anything that could turn a
// misconfigured HOME into a filesystem crawl.
const maxFontDirDepth = 3

// maxFontCandidates bounds how many files may be opened to confirm a family.
// Filename matching narrows a directory of several hundred fonts to a handful;
// this is what stops a pathological name from opening all of them.
const maxFontCandidates = 8

// findFontFile resolves a family name to a file.
//
// Filename matching finds the candidates and the font's own `name` table
// confirms them. Neither alone is enough: "SF Mono" is stored as
// SFMono-Regular.otf, so an exact-filename rule finds nothing, and
// "Cascadia Code" and "Cascadia Code NF" share a filename prefix, so a
// prefix rule alone would pick whichever the directory listed first.
func (o Options) findFontFile(family string) (string, bool) {
	wants := familyKeys(family)
	if len(wants) == 0 {
		return "", false
	}

	var exact, longer, shorter []string
	for _, dir := range o.fontDirs() {
		o.walkFontDir(dir, 0, func(path, stem string) bool {
			switch {
			case wants[stem]:
				exact = append(exact, path)
			case hasAnyPrefix(stem, wants):
				// The filename adds to the family: CascadiaCodeNF.ttf.
				longer = append(longer, path)
			case len(stem) >= minStemMatch && isPrefixOfAny(stem, wants):
				// The filename abbreviates it: Consolas lives in consola.ttf,
				// and Windows keeps the mapping in a registry key this program
				// has decided not to read. A short stem is not evidence of
				// anything, so this class is only ever accepted once the
				// font's own name table has confirmed it.
				shorter = append(shorter, path)
			}
			return len(exact) < maxFontCandidates
		})
		if len(exact) > 0 {
			break
		}
	}

	// Shorter stems first among the longer class: of "cascadiacode.ttf",
	// "cascadiacodeitalic.ttf" and "cascadiacodenf.ttf", the one that adds
	// nothing to the family name is the one the family names. Longest first
	// among the shorter class, for the same reason read the other way.
	candidates := append(exact, o.byLength(longer, true)...)
	candidates = append(candidates, o.byLength(shorter, false)...)
	if len(candidates) > maxFontCandidates {
		candidates = candidates[:maxFontCandidates]
	}
	for _, path := range candidates {
		data, err := o.readFile(path)
		if err != nil {
			continue
		}
		if got, ok := FamilyOf(data); ok && wants[normaliseFamily(got)] {
			return path, true
		}
	}
	// The `name` table confirmed nothing. An exact filename match is still a
	// better answer than none — a font whose name table this parser could not
	// read is not a font whose cmap it necessarily cannot. An abbreviated one
	// is not: without the confirmation there is nothing tying it to the family.
	if len(exact) > 0 {
		return exact[0], true
	}
	return "", false
}

// minStemMatch is how much of a filename must be present before it is treated
// as an abbreviation of a family name. Four characters is short enough for
// "consola" and long enough that a family is not matched by a stray prefix.
const minStemMatch = 4

// walkFontDir visits every font file under dir, depth-bounded. visit is given
// the path and the normalised filename stem, and returns false to stop.
func (o Options) walkFontDir(dir string, depth int, visit func(path, stem string) bool) bool {
	if depth > maxFontDirDepth {
		return true
	}
	entries, err := o.ReadDir(dir)
	if err != nil {
		return true
	}
	for _, e := range entries {
		path := o.join(dir, e.Name)
		if e.IsDir {
			if !o.walkFontDir(path, depth+1, visit) {
				return false
			}
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name))
		if !fontExtensions[ext] {
			continue
		}
		if !visit(path, normaliseFamily(strings.TrimSuffix(e.Name, filepath.Ext(e.Name)))) {
			return false
		}
	}
	return true
}

// fcMatch asks fontconfig, which is Linux's own answer to both halves of the
// question at once (§6.3).
func (o Options) fcMatch(family string) (Font, bool) {
	if o.Run == nil {
		return Font{}, false
	}
	query := family
	if query == "" {
		query = "monospace"
	}
	out, err := o.Run(fcMatchTimeout, "fc-match", "--format=%{file}\t%{family}", query)
	if err != nil {
		return Font{}, false
	}
	path, fam, _ := strings.Cut(strings.TrimSpace(out), "\t")
	if path == "" {
		return Font{}, false
	}
	if family == "" {
		// fontconfig returns a comma-separated alias list; the first is the
		// family's own name.
		family, _, _ = strings.Cut(fam, ",")
	}
	return Font{Family: strings.TrimSpace(family), Path: path, Source: FontFromFontconfig}, true
}

// familyAliases are the fonts whose file, or whose own `name` table, spells
// the family differently from the way a terminal's configuration does. There
// are very few of them and they are all system fonts; a user-installed font is
// named the same in all three places.
var familyAliases = map[string][]string{
	// macOS's SF Mono ships as SFNSMono.ttf and names itself ".SF NS Mono" —
	// two spellings, neither of them the one Terminal.app displays.
	"sfmono": {"sfnsmono"},
	// Windows Terminal's factory font, whose file drops the space.
	"cascadiamono": {"cascadiamono"},
}

// familyKeys is every normalised spelling a family answers to.
func familyKeys(family string) map[string]bool {
	want := normaliseFamily(family)
	if want == "" {
		return nil
	}
	keys := map[string]bool{want: true}
	for _, alias := range familyAliases[want] {
		keys[alias] = true
	}
	return keys
}

func hasAnyPrefix(s string, prefixes map[string]bool) bool {
	for p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func isPrefixOfAny(s string, names map[string]bool) bool {
	for n := range names {
		if strings.HasPrefix(n, s) {
			return true
		}
	}
	return false
}

// normaliseFamily reduces a family name to what two spellings of the same font
// have in common: case, spaces, hyphens and the style suffix a filename adds.
func normaliseFamily(s string) string {
	s = strings.ToLower(strings.TrimSpace(unquote(s)))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	out := b.String()
	for _, suffix := range []string{"regular", "book", "roman"} {
		if trimmed, ok := strings.CutSuffix(out, suffix); ok && trimmed != "" {
			return trimmed
		}
	}
	return out
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return strings.TrimSpace(s[1 : len(s)-1])
	}
	// A font-family value may be a fallback list; the first entry is the one
	// the terminal draws with.
	if head, _, cut := strings.Cut(s, ","); cut {
		return strings.TrimSpace(strings.Trim(head, `"'`))
	}
	return s
}

// byLength orders paths by the length of their filename, ascending or
// descending. It is an insertion sort because these slices hold a handful of
// entries and a stable order is worth more here than an asymptote.
//
// The filename is taken with o.base rather than filepath.Base: these paths
// were built for o.GOOS, and on the wrong host filepath.Base finds no
// separator at all and compares whole paths instead of names.
func (o Options) byLength(paths []string, ascending bool) []string {
	out := append([]string(nil), paths...)
	before := func(a, b string) bool {
		if ascending {
			return len(o.base(a)) < len(o.base(b))
		}
		return len(o.base(a)) > len(o.base(b))
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && before(out[j], out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// parseTerminalConfigString is parseTerminalConfig for a string-valued key.
func (o Options) parseTerminalConfigString(paths []string, parse func([]byte) (string, bool)) (string, bool) {
	for _, p := range paths {
		data, err := o.readFile(p)
		if err != nil {
			continue
		}
		if v, ok := parse(data); ok {
			return v, true
		}
	}
	return "", false
}
