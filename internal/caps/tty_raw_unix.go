//go:build darwin || linux

package caps

import (
	"os"
	"syscall"
	"unsafe"
)

// rawTTY opens the controlling terminal and puts it in the mode an OSC query
// needs: no echo, no line discipline, and a read that gives up rather than
// blocking forever.
//
// Stdlib syscall only, per the dependency budget (§4) — the same reason
// ttyWidth is written this way. The two per-OS ioctl numbers live in the files
// next to this one; everything else about termios is identical on the systems
// this program targets.
func rawTTY() (*os.File, func(), error) {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, ErrNoTTY
	}
	var saved syscall.Termios
	if err := ioctlTermios(f.Fd(), getTermios, &saved); err != nil {
		f.Close()
		return nil, nil, ErrNoTTY
	}
	raw := saved
	// Echo off, canonical mode off: the terminal's reply must not be printed
	// on the user's screen, and it does not arrive with a newline on the end.
	raw.Lflag &^= syscall.ECHO | syscall.ICANON
	// VMIN 0 with VTIME 1 means "return after a tenth of a second, with
	// whatever has arrived, including nothing". That is what turns the read
	// loop's deadline into a real one without a goroutine to abandon or a
	// deadline the runtime may decline to set on a character device.
	raw.Cc[syscall.VMIN] = 0
	raw.Cc[syscall.VTIME] = 1
	if err := ioctlTermios(f.Fd(), setTermios, &raw); err != nil {
		f.Close()
		return nil, nil, ErrNoTTY
	}

	restore := func() {
		// Restore first, close second. A terminal left in raw mode is a
		// terminal the user has to reset by hand, so this must run even if the
		// probe panics — every caller defers it.
		_ = ioctlTermios(f.Fd(), setTermios, &saved)
		f.Close()
	}
	return f, restore, nil
}

func ioctlTermios(fd, request uintptr, t *syscall.Termios) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, request, uintptr(unsafe.Pointer(t)))
	if errno != 0 {
		return errno
	}
	return nil
}
