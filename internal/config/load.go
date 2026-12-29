package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// ProjectFile is the per-project override §8 names, found by walking up from
// the directory being rendered.
const ProjectFile = ".claude-readout.toml"

// Options is everything Load needs from the outside world. Every field is an
// injection point: the tests never read the developer's real environment, real
// home directory or real config file.
type Options struct {
	// Env reads the environment. nil means the real one.
	Env caps.Env
	// Home is the user's home directory, for the ~/.config fallback.
	Home string
	// Path is the --config flag: an explicit file, and the only one consulted
	// for the user layer when set.
	Path string
	// ProjectDir is where the search for .claude-readout.toml starts. Empty
	// disables the project layer.
	ProjectDir string
	// NoColor is the --no-color flag. It is the flag layer, and like the
	// NO_COLOR environment variable it is absolute.
	NoColor bool
}

// Report is where the config came from — the provenance `config path`,
// `config validate` and (later) `doctor` report, and the problems found on the
// way.
type Report struct {
	// UserPath is the file the user layer would be read from, whether or not
	// it exists.
	UserPath   string
	UserExists bool
	// ProjectPath is the .claude-readout.toml found, or empty.
	ProjectPath string
	// Preset is the name that actually took effect.
	Preset   string
	Problems Problems
}

// Load walks §8's precedence chain and returns the resolved config.
//
// Lowest to highest: built-in defaults → user config → project config →
// environment → flags. With one deliberate exception, which §6 states and §8's
// table does not: the four capability axes — appearance, colour depth, glyph
// tier and width — are *pinned* by config. §6 opens with "every axis can be
// pinned in config; detection is a default, never a cage", and §6.4 makes
// `config.layout.width` rung 1 of the width ladder with `CLAUDE_READOUT_WIDTH`
// below it. So for those four keys the environment is a lower rung, consulted
// only where config left the axis on "auto". Every other key follows §8's
// table exactly.
//
// Load never returns an error. A config file that will not parse costs the
// user that layer and nothing else; the problem is in the Report.
func Load(o Options) (Resolved, Report) {
	env := o.Env
	if env == nil {
		env = caps.OSEnv
	}

	rep := Report{UserPath: UserPath(env, o.Home, o.Path)}

	var ps Problems
	user, userExists := readLayer(rep.UserPath, &ps)
	rep.UserExists = userExists

	var project File
	if o.ProjectDir != "" {
		if p, ok := findProject(o.ProjectDir); ok {
			rep.ProjectPath = p
			project, _ = readLayer(p, &ps)
		}
	}

	envFile := envLayer(env, &ps)

	// The preset names a bundle applied at the bottom, but which bundle is
	// named by the topmost layer that mentions it.
	rep.Preset = effectivePreset(envFile, project, user)

	// Problems are attributed by validating each layer on its own against the
	// built-in defaults. Validating only the merged config would blame the
	// topmost file for a bad key in the one underneath it, and sending someone
	// to the wrong file is worse than not reporting at all.
	if userExists {
		ps = append(ps, problemsIn(user, rep.UserPath)...)
	}
	if rep.ProjectPath != "" {
		ps = append(ps, problemsIn(project, rep.ProjectPath)...)
	}
	ps = append(ps, problemsIn(envFile, "environment")...)

	merged := defaultFile()
	merged = merged.merge(presetFile(rep.Preset))
	merged = merged.merge(user)
	merged = merged.merge(project)
	merged = merged.merge(envFile)
	merged.Preset = ptr(rep.Preset)

	r, rps := resolve(merged, resolvedSource)
	// Anything a single layer could have produced has already been reported
	// against that layer; what is left is what only the combination could
	// produce — thresholds that invert because two files each set one of them.
	ps = append(ps, novel(rps, ps)...)

	// The flag layer. --no-color is absolute for the same reason NO_COLOR is
	// (§6.2 rung 1, §13.2): it is not a preference, it is a statement about
	// the terminal.
	if o.NoColor {
		r.Theme.ColorDepth = string(caps.NoColor)
	}

	rep.Problems = ps
	return r, rep
}

// resolvedSource labels a problem that belongs to no single layer.
const resolvedSource = "resolved configuration"

// problemsIn validates one layer on its own terms, so its problems name the
// file that actually contains them.
func problemsIn(f File, source string) Problems {
	_, ps := resolve(defaultFile().merge(f), source)
	return ps
}

// novel drops the problems already reported against an individual layer,
// keeping only what the merge itself introduced.
func novel(candidates, seen Problems) Problems {
	var out Problems
	for _, c := range candidates {
		duplicate := false
		for _, s := range seen {
			if s.Key == c.Key && s.Message == c.Message {
				duplicate = true
				break
			}
		}
		if !duplicate {
			out = append(out, c)
		}
	}
	return out
}

// UserPath resolves where the user's config lives, per §8: the --config flag,
// then CLAUDE_READOUT_CONFIG, then $XDG_CONFIG_HOME, then ~/.config.
func UserPath(env caps.Env, home, flag string) string {
	if flag != "" {
		return flag
	}
	if env == nil {
		env = caps.OSEnv
	}
	if p, ok := env("CLAUDE_READOUT_CONFIG"); ok && p != "" {
		return p
	}
	base, ok := env("XDG_CONFIG_HOME")
	if !ok || base == "" {
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "claude-readout", "config.toml")
}

// findProject walks up from dir looking for a project config, stopping at the
// filesystem root. The walk is bounded by the path itself, so it terminates on
// every platform without a depth counter.
func findProject(dir string) (string, bool) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	for {
		p := filepath.Join(dir, ProjectFile)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// readLayer reads and decodes one file. A missing file is not a problem — it
// is the normal case. A file that will not parse is: the layer is dropped and
// the user is told which file and where.
func readLayer(path string, ps *Problems) (File, bool) {
	if path == "" {
		return File{}, false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			ps.add(path, "", "cannot be read: %v", err)
		}
		return File{}, false
	}
	return decode(path, b, ps), true
}

// decode parses one file twice: once strictly, to name keys this build does
// not recognise, and once leniently, to take everything it does. A config
// written for a later version must still render — refusing to run on an
// unknown key would make every upgrade a two-step (§16's back-compat rule).
func decode(path string, b []byte, ps *Problems) File {
	var strict File
	if err := toml.NewDecoder(strings.NewReader(string(b))).DisallowUnknownFields().
		Decode(&strict); err != nil {
		var missing *toml.StrictMissingError
		if errors.As(err, &missing) {
			for _, e := range missing.Errors {
				ps.warn(path, strings.Join(e.Key(), "."),
					"unknown key; ignored (a newer version may understand it)")
			}
		}
	}

	var f File
	if err := toml.Unmarshal(b, &f); err != nil {
		ps.add(path, "", "is not valid TOML: %v", err)
		return File{}
	}
	return f
}

// Environment keys, all under the CLAUDE_READOUT_ namespace so that nothing
// this program reads can collide with another tool's.
const (
	EnvConfig     = "CLAUDE_READOUT_CONFIG"
	EnvPreset     = "CLAUDE_READOUT_PRESET"
	EnvPalette    = "CLAUDE_READOUT_PALETTE"
	EnvZoneDiv    = "CLAUDE_READOUT_ZONE_DIVIDER"
	EnvJitter     = "CLAUDE_READOUT_JITTER_GUARD"
	EnvMeterStyle = "CLAUDE_READOUT_METER_STYLE"
)

// EnvKeys is every environment variable this program reads, for documentation
// and for tests that need to clear them. The four capability axes are read by
// internal/caps, which owns their ladders (§6); the rest are this package's.
// NO_COLOR is deliberately not here: it is not a rung, it is absolute.
func EnvKeys() []string {
	return append([]string{EnvConfig, EnvPreset, EnvPalette, EnvZoneDiv, EnvJitter,
		EnvMeterStyle}, caps.EnvKeys()...)
}

// envLayer is the environment's contribution to the config chain, which sits
// above every file (§8).
//
// The four capability axes are absent by design. §6 gives each axis one ladder
// and internal/caps implements it; reading CLAUDE_READOUT_WIDTH here as well
// would mean two places deciding what a width is, which is exactly how they
// come to disagree. This package owns rung 1 of those ladders — the config
// pin — and nothing else.
func envLayer(env caps.Env, ps *Problems) File {
	const src = "environment"
	var f File

	if v, ok := env(EnvPreset); ok {
		f.Preset = ptr(v)
	}
	if v, ok := env(EnvPalette); ok {
		f.Theme.Palette = ptr(v)
	}
	if v, ok := env(EnvZoneDiv); ok {
		f.Layout.ZoneDivider = envBool(src, EnvZoneDiv, v, ps)
	}
	if v, ok := env(EnvJitter); ok {
		f.Layout.JitterGuard = envBool(src, EnvJitter, v, ps)
	}
	if v, ok := env(EnvMeterStyle); ok {
		f.Meter.Style = ptr(v)
	}
	return f
}

func envBool(src, key, v string, ps *Problems) *bool {
	b, err := strconv.ParseBool(v)
	if err != nil {
		ps.add(src, key, "%q is not a boolean", v)
		return nil
	}
	return &b
}

// effectivePreset is the preset named by the highest layer that names one.
func effectivePreset(layers ...File) string {
	for _, l := range layers {
		if l.Preset != nil && *l.Preset != "" {
			return *l.Preset
		}
	}
	return PresetDefault
}

// defaultFile is the built-in layer in wire form, so that the merge starts
// from a File with every key set, bar the one default that depends on another
// key (see builtinRows).
func defaultFile() File {
	f := toFile(Default())
	f.Segments = builtinRows(segment.DefaultSpecs())
	return f
}

func itoa(i int) string { return strconv.Itoa(i) }

// SegmentKinds is the set of configurable kinds, for CLI help and validation
// messages.
func SegmentKinds() []segment.Kind { return segment.Kinds() }
