package caps

import "syscall"

// The termios ioctls, macOS spelling.
const (
	getTermios = syscall.TIOCGETA
	setTermios = syscall.TIOCSETA
)
