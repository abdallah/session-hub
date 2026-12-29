package plugin

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/abdallah/session-hub/internal/winproc"
)

// isWatcherPID reports whether process pid is sessionhub. The caller has the
// PID from the lock only a watcher holds.
func isWatcherPID(pid int) bool {
	return strings.EqualFold(filepath.Base(winproc.Exe(pid)), "sessionhub.exe")
}

// endProcess ends process pid at once: Windows has no SIGTERM. The watcher
// is built to survive that at any point.
func endProcess(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	defer p.Release()
	return p.Kill()
}

// statSocket finds nothing: herdr has no Windows version.
func statSocket(string) (socketID, error) { return socketID{}, os.ErrNotExist }
