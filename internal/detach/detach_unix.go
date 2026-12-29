//go:build !windows

// Package detach starts a child that outlives its parent.
package detach

import "syscall"

// Attr starts a process in its own session.
func Attr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }
