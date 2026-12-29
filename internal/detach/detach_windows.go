// Package detach starts a child that outlives its parent.
package detach

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// Attr starts a process with a hidden console that its own children inherit.
// With DETACHED_PROCESS it has none, and git, rex, and claude would each open
// a window.
func Attr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP}
}
