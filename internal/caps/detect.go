package caps

import (
	"os"
	"strconv"
)

// Environment overrides, one per capability axis. They are the rung directly
// below a config pin and above every probe, and they live here rather than in
// internal/config because they are *detection* rungs: §6 gives each axis one
// ladder, and one ladder means one place that reads it. A value this build
// does not understand is ignored rather than rejected — `doctor` is where a
// terminal's capability story is explained.
const (
	EnvTheme      = "CLAUDE_READOUT_THEME"
	EnvColorDepth = "CLAUDE_READOUT_COLOR_DEPTH"
	EnvGlyphs     = "CLAUDE_READOUT_GLYPHS"
	EnvWidth      = "CLAUDE_READOUT_WIDTH"
)

// EnvKeys is every environment variable capability detection reads. NO_COLOR
// is listed separately by callers: it is not a rung, it is absolute.
func EnvKeys() []string { return []string{EnvTheme, EnvColorDepth, EnvGlyphs, EnvWidth} }

// Env is the environment the ladders read. Injecting it keeps detection pure
// and testable, and keeps the tests off the developer's real environment.
type Env func(key string) (string, bool)

// OSEnv reads the real process environment.
func OSEnv(key string) (string, bool) { return os.LookupEnv(key) }

// WidthSource names the rung of §6.4's ladder that answered. doctor reports
// it, because a wrong width is the difference between an elegant line and a
// wrapped one.
type WidthSource string

const (
	WidthFromConfig  WidthSource = "config layout.width"
	WidthFromEnv     WidthSource = EnvWidth
	WidthFromColumns WidthSource = "COLUMNS"
	WidthFromIoctl   WidthSource = "ioctl(TIOCGWINSZ)"
	WidthFromDefault WidthSource = "default"
)

// Detection is Caps plus the provenance doctor needs to explain itself.
type Detection struct {
	Caps
	WidthSource WidthSource
	// NoColorForced records that NO_COLOR was present in the environment.
	// It is kept because NO_COLOR is the one signal a configured pin may not
	// override (§6.2 rung 1), so Apply has to know it was the reason.
	NoColorForced bool
}

// Detect walks the ladders that do not need a tty or a font file.
//
// Config is the highest rung of every ladder (§6), and is layered on top of
// this result by the caller once a config file exists.
func Detect(env Env) Detection {
	d := Detection{Caps: Default(), WidthSource: WidthFromDefault}

	// §6.2 rung 1. NO_COLOR is absolute: any value, including the empty
	// string, and it outranks every other signal including an explicit
	// colour_depth. That is the standard, and it is not negotiable.
	if _, ok := env("NO_COLOR"); ok {
		d.Depth, d.NoColorForced = NoColor, true
	}

	// The environment rung of each axis. The runtime probes below them — OSC
	// 11 for the background, COLORTERM/TERM for the depth, the font's cmap for
	// the glyph tier — land with the capability work; an explicit override
	// already outranks all of them.
	if v, ok := env(EnvTheme); ok {
		if a, ok := ParseAppearance(v); ok {
			d.Appearance = a
		}
	}
	if v, ok := env(EnvColorDepth); ok {
		if dep, ok := ParseDepth(v); ok && !d.NoColorForced {
			d.Depth = dep
		}
	}
	if v, ok := env(EnvGlyphs); ok {
		if t, ok := ParseTier(v); ok {
			d.Tier = t
		}
	}

	d.Width, d.WidthSource = detectWidth(env)
	return d
}

func detectWidth(env Env) (int, WidthSource) {
	for _, r := range []struct {
		key    string
		source WidthSource
	}{
		{EnvWidth, WidthFromEnv},
		{"COLUMNS", WidthFromColumns},
	} {
		if v, ok := env(r.key); ok {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return n, r.source
			}
		}
	}
	// render is not attached to a tty, so os.Stdout cannot be measured — but
	// /dev/tty is sometimes still reachable from the host that spawned us.
	if n, ok := ttyWidth(); ok && n > 0 {
		return n, WidthFromIoctl
	}
	return DefaultWidth, WidthFromDefault
}

// Override is a configured pin for one or more axes. §6 is explicit that
// "every axis can be pinned in config; detection is a default, never a cage",
// so a pin here outranks every probe below it — with one exception, recorded in
// Apply.
//
// An empty string or a zero width means "auto": no pin, leave detection's
// answer standing.
type Override struct {
	Appearance string
	Depth      string
	Tier       string
	Width      int
}

// Apply layers a configured pin over a detection result.
//
// NO_COLOR is the exception to "config wins": it is absolute (§6.2 rung 1,
// §13.2), so a terminal that set it keeps `none` even against an explicit
// color_depth. Any other pin replaces the detected value and re-sources it, so
// doctor can still say which rung answered.
func (d Detection) Apply(o Override) Detection {
	if a, ok := ParseAppearance(o.Appearance); ok {
		d.Appearance = a
	}
	if dep, ok := ParseDepth(o.Depth); ok && !d.NoColorForced {
		d.Depth = dep
	}
	if t, ok := ParseTier(o.Tier); ok {
		d.Tier = t
	}
	if o.Width > 0 {
		d.Width, d.WidthSource = o.Width, WidthFromConfig
	}
	return d
}
