package caps

import "syscall"

// The termios ioctls, Linux spelling.
const (
	getTermios = syscall.TCGETS
	setTermios = syscall.TCSETS
)
