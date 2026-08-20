//go:build darwin || linux

package caps

import (
	"os"
	"syscall"
	"unsafe"
)

// ttyWidth asks the controlling terminal how wide it is. Stdlib syscall only:
// the dependency budget (§4) does not include golang.org/x/sys, and this is
// the whole reason the rung exists.
func ttyWidth() (int, bool) {
	f, err := os.OpenFile("/dev/tty", os.O_RDONLY, 0)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	return winsize(f.Fd())
}

// TTYWidthOf measures the terminal a given file is attached to, falling back
// to the controlling terminal.
//
// It exists for `doctor` (§6.4). render is spawned without a terminal and gets
// whatever /dev/tty happens to offer, which on many hosts is nothing; doctor
// is typed into a window and can measure that window directly. That difference
// is what makes pinning `layout.width` a remediation rather than another
// guess — and the report says which of the two answered.
func TTYWidthOf(f *os.File) (int, bool) {
	if f != nil {
		if n, ok := winsize(f.Fd()); ok && n > 0 {
			return n, true
		}
	}
	return ttyWidth()
}

func winsize(fd uintptr) (int, bool) {
	var ws struct{ Row, Col, Xpixel, Ypixel uint16 }
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd,
		uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws)))
	if errno != 0 {
		return 0, false
	}
	return int(ws.Col), true
}
