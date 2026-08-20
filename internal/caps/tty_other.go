//go:build !darwin && !linux

package caps

import "os"

// ttyWidth has no portable answer here; the ladder falls through to the
// default and doctor says so.
func ttyWidth() (int, bool) { return 0, false }

// TTYWidthOf likewise: measuring a console window on Windows is a console-API
// call rather than a termios ioctl, and §6.4's ladder already degrades to a
// reported default. doctor names the default as the rung that answered, which
// is the honest outcome rather than a wrong number.
func TTYWidthOf(*os.File) (int, bool) { return 0, false }
