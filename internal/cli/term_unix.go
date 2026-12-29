//go:build !windows

package cli

import (
	"os"
	"os/signal"
	"syscall"
	"unsafe"
)

// ttySize is fd's size in cells, or zeros when fd is not a terminal. The
// TIOCGWINSZ ioctl is the same on Linux and macOS, so it needs no other
// module.
func ttySize(fd uintptr) (width, height int) {
	var ws struct{ row, col, xpixel, ypixel uint16 }
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws)))
	if errno != 0 {
		return 0, 0
	}
	return int(ws.col), int(ws.row)
}

// isTerminal reports whether fd is a terminal: the get-termios ioctl
// (ioctlGetTermios: TCGETS on Linux, TIOCGETA on macOS) succeeds.
func isTerminal(fd uintptr) bool {
	var t syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(ioctlGetTermios), uintptr(unsafe.Pointer(&t)))
	return errno == 0
}

// notifyResize sends on c when the terminal changes size.
func notifyResize(c chan<- os.Signal) { signal.Notify(c, syscall.SIGWINCH) }
