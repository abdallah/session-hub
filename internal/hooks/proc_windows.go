package hooks

import "github.com/abdallah/session-hub/internal/winproc"

// exeOf is the path of process pid's executable, or "".
func exeOf(pid int) string { return winproc.Exe(pid) }

// ppidOf is process pid's parent, or 0.
func ppidOf(pid int) int { return winproc.Parent(pid) }
