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

	var ws struct{ Row, Col, Xpixel, Ypixel uint16 }
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(),
		uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws)))
	if errno != 0 {
		return 0, false
	}
	return int(ws.Col), true
}
