// Package filelock takes an exclusive lock on an open file, shared between
// processes. Closing the file releases it.
package filelock

import (
	"os"

	"golang.org/x/sys/windows"
)

// Lock waits for the lock on f.
func Lock(f *os.File) error { return lock(f, windows.LOCKFILE_EXCLUSIVE_LOCK) }

// TryLock takes the lock on f without waiting. held is true when another
// process has it.
func TryLock(f *os.File) (held bool, err error) {
	err = lock(f, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY)
	if err == windows.ERROR_LOCK_VIOLATION {
		return true, nil
	}
	return false, err
}

// lock locks one byte far past the end of any real content: Windows stops
// other processes from reading locked bytes, and watcher.lock holds a PID
// that they read.
func lock(f *os.File, flags uint32) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, &windows.Overlapped{OffsetHigh: 1 << 30})
}
