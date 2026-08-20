package caps

import (
	"os"
	"strconv"
)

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
	WidthFromEnv     WidthSource = "CLAUDE_READOUT_WIDTH"
	WidthFromColumns WidthSource = "COLUMNS"
	WidthFromIoctl   WidthSource = "ioctl(TIOCGWINSZ)"
	WidthFromDefault WidthSource = "default"
)

// Detection is Caps plus the provenance doctor needs to explain itself.
type Detection struct {
	Caps
	WidthSource WidthSource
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
		d.Depth = NoColor
	}

	// §6.1 rung 1. The runtime probes (OSC 11, COLORFGBG, terminal config)
	// land with the capability work; an explicit pin already outranks them.
	if v, ok := env("CLAUDE_READOUT_THEME"); ok {
		if a, ok := ParseAppearance(v); ok {
			d.Appearance = a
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
		{"CLAUDE_READOUT_WIDTH", WidthFromEnv},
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
