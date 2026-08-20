package caps

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/SteveVitali/claude-readout/internal/paint"
)

// §6.1's ladder: is this terminal light or dark?
//
// It is the ladder the product is named for. Getting it wrong does not degrade
// the line, it makes it unreadable — light-palette text on a dark background is
// a status line nobody can see. The order below is not a preference list, it is
// the order the signals were found to be *trustworthy* in, and one of the
// rungs is out of textbook order for a reason recorded at rung 3.

// AppearanceSource names the rung that answered.
type AppearanceSource string

const (
	AppearanceFromConfig    AppearanceSource = "config theme.appearance"
	AppearanceFromEnv       AppearanceSource = EnvTheme
	AppearanceFromOSC11     AppearanceSource = "OSC 11 (cached)"
	AppearanceFromColorFGBG AppearanceSource = "COLORFGBG"
	AppearanceFromTermConf  AppearanceSource = "terminal configuration"
	AppearanceFromDefault   AppearanceSource = "default"
)

// BackgroundTTL is how long a probed background colour is believed.
//
// The TTL is named here rather than in the cache because how long an answer
// stays true is a property of the question (D4). A terminal's background is
// changed by a human editing a preference pane, so a day is generous and
// nothing worse than a stale palette for one session happens if they do; the
// rungs below the cache — COLORFGBG and the terminal's own config — go on
// answering correctly the moment it expires.
const BackgroundTTL = 24 * time.Hour

// Store is the cache this package needs: exactly two methods, declared here
// rather than imported, because internal/cache already depends on this package
// for its environment reader. A nil Store is a cache that always misses.
type Store interface {
	Get(key string, ttl time.Duration) ([]byte, bool)
	Put(key string, data []byte) error
}

// BackgroundKey is where a probed background colour is cached. It is keyed by
// the terminal's identity, not by the session: two terminals on one machine
// routinely have different themes, and one terminal's answer is good for every
// window of it.
func BackgroundKey(env Env) string {
	program, _ := env("TERM_PROGRAM")
	term, _ := env("TERM")
	if program == "" && term == "" {
		program = "unknown"
	}
	return "background-" + program + "-" + term
}

// AppearanceFor classifies a background colour.
//
// The luminance is computed from the gamma-encoded channels rather than from
// linearised ones, and the split is at 0.5. That is not the WCAG formula and
// it is not an oversight: it is the arithmetic the reference implementation
// shipped and the arithmetic every one of this user's terminals has been
// classified by. The two disagree only for backgrounds in a narrow band around
// mid-grey, where "light or dark?" has no right answer anyway, and matching the
// reference is worth more than matching a standard written for a different
// question.
func AppearanceFor(c paint.RGB) Appearance {
	if Luma(c) > 0.5 {
		return Light
	}
	return Dark
}

// Luma is the relative-luminance weighting applied to gamma-encoded channels,
// scaled to 0..1.
func Luma(c paint.RGB) float64 {
	return (0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)) / 255
}

// FromColorFGBG reads §6.1 rung 3: the trailing field of COLORFGBG is the
// background's palette index, and 7 or anything from 9 up is a light colour.
//
// This rung sits above the terminal's own configuration file, which looks
// backwards until you know why: COLORFGBG is published by the running terminal
// and a config file is what the terminal was told at some point. When the two
// disagreed on the machine this program was written on, COLORFGBG was right.
func FromColorFGBG(v string) (Appearance, bool) {
	// The variable is "fg;bg" or "fg;default;bg" depending on the terminal, so
	// the last field is the one to read.
	if !strings.Contains(v, ";") {
		return "", false
	}
	fields := strings.Split(v, ";")
	n, err := strconv.Atoi(strings.TrimSpace(fields[len(fields)-1]))
	if err != nil {
		return "", false
	}
	if n == 7 || n >= 9 {
		return Light, true
	}
	return Dark, true
}

// CacheBackground records a probed background colour where detection will find
// it. It is the second half of §6.1 rung 2: `theme probe`, `doctor` and `init`
// have a terminal to ask, `render` does not, and this is the only path between
// them.
func CacheBackground(store Store, env Env, c paint.RGB) error {
	if store == nil {
		return errNoCache
	}
	return store.Put(BackgroundKey(env), []byte(hexColor(c)))
}

var errNoCache = errors.New("no cache directory to write to")

// detectAppearance walks §6.1 rungs 2-5. Rung 1 — the config pin — is applied
// by the caller, so that a pin can outrank every measurement below it.
func (o Options) detectAppearance() (Appearance, AppearanceSource, *paint.RGB) {
	// Rung 2, the highest-fidelity signal: what the terminal itself said when
	// something last had a tty to ask it with. A cache hit here is not a
	// shortcut, it is the only way the best signal reaches the hot path at
	// all — render has no terminal to query (§5.1).
	if o.Cache != nil {
		if data, ok := o.Cache.Get(BackgroundKey(o.Env), BackgroundTTL); ok {
			if c, ok := parseHexColor(string(data)); ok {
				return AppearanceFor(c), AppearanceFromOSC11, &c
			}
		}
	}

	// Rung 3.
	if v, ok := o.Env("COLORFGBG"); ok {
		if a, ok := FromColorFGBG(v); ok {
			return a, AppearanceFromColorFGBG, nil
		}
	}

	// Rung 4.
	if c, ok := o.terminalConfigBackground(); ok {
		return AppearanceFor(c), AppearanceFromTermConf, &c
	}

	// Rung 5. Dark, because a dark terminal is the common case and because
	// mistaking dark for light is the more painful of the two errors.
	return Dark, AppearanceFromDefault, nil
}

func hexColor(c paint.RGB) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func parseHexColor(s string) (paint.RGB, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return paint.RGB{}, false
	}
	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return paint.RGB{}, false
	}
	return paint.RGB{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n)}, true
}
