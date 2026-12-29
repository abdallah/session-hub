//go:build !windows

package plugin

import "syscall"

// isWatcherPID reports whether process pid is a watcher, from its command line.
func isWatcherPID(pid int) bool {
	cmdline, err := commandLine(pid)
	return err == nil && isWatcher(cmdline)
}

// endProcess asks process pid to exit.
func endProcess(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }

func statSocket(path string) (socketID, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return socketID{}, err
	}
	return socketID{uint64(st.Dev), uint64(st.Ino)}, nil
}
