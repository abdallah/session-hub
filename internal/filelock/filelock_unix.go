//go:build !windows

// Package filelock takes an exclusive lock on an open file, shared between
// processes. Closing the file releases it.
package filelock

import (
	"os"
	"syscall"
)

// Lock waits for the lock on f.
func Lock(f *os.File) error { return flock(f, syscall.LOCK_EX) }

// TryLock takes the lock on f without waiting. held is true when another
// process has it.
func TryLock(f *os.File) (held bool, err error) {
	err = flock(f, syscall.LOCK_EX|syscall.LOCK_NB)
	if err == syscall.EWOULDBLOCK {
		return true, nil
	}
	return false, err
}

func flock(f *os.File, how int) error {
	for {
		if err := syscall.Flock(int(f.Fd()), how); err != syscall.EINTR {
			return err
		}
	}
}
