package caps

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/SteveVitali/claude-readout/internal/paint"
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

// runtimeGOOS is the platform this binary was built for, and the default for
// Options.GOOS.
const runtimeGOOS = runtime.GOOS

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

// Options is everything the ladders are allowed to consult.
//
// Cache is the interesting one: it is how the background probe's answer
// reaches a process that has no terminal to probe with, which is every
// invocation of `render` (§5.1, §6.1 rung 2).
type Options struct {
	Env  Env
	Home string
	// Cache stores the probed background colour (§6.1 rung 2). nil is a cache
	// that always misses.
	Cache Store
	// ReadFile reads a terminal's configuration file, and a font file. Injected
	// so the whole of §6.1 rung 4 — including F1 — and the whole of §6.3's font
	// resolution are testable on any OS without touching the developer's own
	// preferences or their installed fonts.
	ReadFile func(string) ([]byte, error)
	// ReadDir lists a font directory (§6.3). nil means the real filesystem.
	ReadDir func(string) ([]DirEntry, error)
	// GOOS is the platform whose ladders to walk. Empty means the one this
	// binary was built for. It is a field rather than a build tag because font
	// resolution differs per OS in ways worth testing from any OS (see
	// font.go).
	GOOS string
	// Run executes a helper — fc-match, and nothing else (§6.3, Linux). nil
	// means the real one (OSRun). It is only ever reached from MeasureTier,
	// which is not on render's path, so no render forks anything.
	Run func(timeout time.Duration, name string, args ...string) (string, error)
	// TTYWidth is §6.4 rung 4: the terminal this process is attached to, if
	// it has one. nil means the real ioctl on the controlling terminal, which
	// is all `render` can reach. A command that has a terminal of its own —
	// `doctor` — passes that instead, which is a strictly better answer and
	// is why the rung is a seam rather than a syscall in place.
	TTYWidth func() (int, bool)
}

func (o Options) readFile(path string) ([]byte, error) {
	if o.ReadFile != nil {
		return o.ReadFile(path)
	}
	return os.ReadFile(path)
}

// Detection is Caps plus the provenance doctor needs to explain itself.
type Detection struct {
	Caps
	WidthSource      WidthSource
	AppearanceSource AppearanceSource
	DepthSource      DepthSource
	TierSource       TierSource
	// Background is the terminal's measured background colour, when a rung
	// produced one. nil when the appearance was inferred from something
	// coarser than a colour, or defaulted.
	Background *paint.RGB
	// Multiplexer names tmux or screen when the session is inside one. §7.2
	// makes it the known-hard case for the background probe, and `doctor` is
	// required to say so and to recommend pinning appearance in config.
	Multiplexer string
	// NoColorForced records that NO_COLOR was present in the environment.
	// It is kept because NO_COLOR is the one signal a configured pin may not
	// override (§6.2 rung 1), so Apply has to know it was the reason.
	NoColorForced bool
}

// Detect walks every ladder §6 defines, as far as the given Options allow.
//
// Config is the highest rung of every ladder (§6), and is layered on top of
// this result by the caller once a config file exists.
func Detect(o Options) Detection {
	if o.Env == nil {
		o.Env = OSEnv
	}
	d := Detection{Caps: Default(), WidthSource: WidthFromDefault}
	d.Multiplexer, _ = Multiplexer(o.Env)

	// §6.2 rung 1. NO_COLOR is absolute: any value, including the empty
	// string, and it outranks every other signal including an explicit
	// colour_depth. That is the standard, and it is not negotiable.
	if _, ok := o.Env("NO_COLOR"); ok {
		d.Depth, d.DepthSource, d.NoColorForced = NoColor, DepthFromNoColor, true
	} else {
		d.Depth, d.DepthSource = detectDepth(o.Env)
	}

	d.Appearance, d.AppearanceSource, d.Background = o.detectAppearance()
	d.Tier, d.TierSource = o.detectTier()

	// The environment rung of each axis sits directly below a config pin and
	// above every probe, so it is applied last.
	if v, ok := o.Env(EnvTheme); ok {
		if a, ok := ParseAppearance(v); ok {
			d.Appearance, d.AppearanceSource, d.Background = a, AppearanceFromEnv, nil
		}
	}
	if v, ok := o.Env(EnvColorDepth); ok {
		if dep, ok := ParseDepth(v); ok && !d.NoColorForced {
			d.Depth, d.DepthSource = dep, DepthFromEnv
		}
	}
	if v, ok := o.Env(EnvGlyphs); ok {
		if t, ok := ParseTier(v); ok {
			d.Tier, d.TierSource = t, TierFromEnv
		}
	}

	d.Width, d.WidthSource = o.detectWidth()
	return d
}

// Multiplexer reports tmux or screen, which §7.2 singles out because OSC 11
// may be swallowed there or answered by the multiplexer rather than by the
// terminal it is running in.
func Multiplexer(env Env) (string, bool) {
	if _, ok := env("TMUX"); ok {
		return "tmux", true
	}
	if v, ok := env("STY"); ok && v != "" {
		return "screen", true
	}
	term, _ := env("TERM")
	switch {
	case strings.HasPrefix(term, "tmux"):
		return "tmux", true
	case strings.HasPrefix(term, "screen"):
		return "screen", true
	}
	return "", false
}

func (o Options) detectWidth() (int, WidthSource) {
	for _, r := range []struct {
		key    string
		source WidthSource
	}{
		{EnvWidth, WidthFromEnv},
		{"COLUMNS", WidthFromColumns},
	} {
		if v, ok := o.Env(r.key); ok {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return n, r.source
			}
		}
	}
	// render is not attached to a tty, so os.Stdout cannot be measured — but
	// /dev/tty is sometimes still reachable from the host that spawned us.
	measure := o.TTYWidth
	if measure == nil {
		measure = ttyWidth
	}
	if n, ok := measure(); ok && n > 0 {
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
		d.Appearance, d.AppearanceSource, d.Background = a, AppearanceFromConfig, nil
	}
	if dep, ok := ParseDepth(o.Depth); ok && !d.NoColorForced {
		d.Depth, d.DepthSource = dep, DepthFromConfig
	}
	if t, ok := ParseTier(o.Tier); ok {
		d.Tier, d.TierSource = t, TierFromConfig
	}
	if o.Width > 0 {
		d.Width, d.WidthSource = o.Width, WidthFromConfig
	}
	return d
}
