package cli

import (
	"os"

	"golang.org/x/sys/windows"
)

// ttySize is fd's size in cells, or zeros when fd is not a console.
func ttySize(fd uintptr) (width, height int) {
	var i windows.ConsoleScreenBufferInfo
	if windows.GetConsoleScreenBufferInfo(windows.Handle(fd), &i) != nil {
		return 0, 0
	}
	return int(i.Window.Right-i.Window.Left) + 1, int(i.Window.Bottom-i.Window.Top) + 1
}

// isTerminal reports whether fd is a console.
func isTerminal(fd uintptr) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(fd), &mode) == nil
}

// notifyResize does nothing: the commands that redraw on a resize don't run
// on Windows.
func notifyResize(chan<- os.Signal) {}
