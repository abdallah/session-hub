package plugin

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/abdallah/session-hub/internal/winproc"
)

// isWatcherPID reports whether process pid runs this program's binary, also
// after an upgrade renamed the running one (make install-windows). The caller has the PID
// from the lock only a watcher holds.
func isWatcherPID(pid int) bool {
	self, err := os.Executable()
	exe := strings.ToLower(filepath.Base(winproc.Exe(pid)))
	return err == nil && strings.HasPrefix(exe, strings.ToLower(filepath.Base(self)))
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

// statSocket finds nothing: sessionhub does not use herdr on Windows.
func statSocket(string) (socketID, error) { return socketID{}, os.ErrNotExist }
