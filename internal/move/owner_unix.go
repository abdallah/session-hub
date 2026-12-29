//go:build !windows

package move

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// checkPrivate fails when another user can read or owns the key file at path.
func checkPrivate(path string, fi fs.FileInfo) error {
	if perm := fi.Mode().Perm(); perm&0o077 != 0 {
		return fmt.Errorf("move key %s has mode %04o; others must not read it: run chmod 600 %s", path, perm, path)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("move key %s is owned by another user; move it aside to make a new one", path)
	}
	return nil
}
