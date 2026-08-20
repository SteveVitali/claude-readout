//go:build !darwin && !linux

package caps

import "os"

// rawTTY has no portable answer here.
//
// Windows is the case that matters: its console reports colours through the
// console API rather than through termios, and Windows Terminal answers OSC 11
// over a handle this program would have to reach differently. §7.2 marks it as
// a terminal that does answer, so this is a gap rather than an impossibility —
// until it is closed, Windows falls through to COLORFGBG, the terminal's own
// configuration, and a config pin, and `doctor` reports which one answered.
func rawTTY() (*os.File, func(), error) { return nil, nil, ErrNoTTY }
