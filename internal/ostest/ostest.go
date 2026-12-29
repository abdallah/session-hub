// Package ostest covers the differences between Unix and Windows in tests.
package ostest

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

const windows = runtime.GOOS == "windows"

// Perm is the mode os.Stat reports for a writable file made with mode m.
func Perm(m os.FileMode) os.FileMode {
	if windows {
		return 0o666
	}
	return m
}

// Abs is the slash path p, absolute on this system: on Windows, on drive C.
func Abs(p string) string {
	if windows {
		return `C:` + filepath.FromSlash(p)
	}
	return p
}

// Symlink makes a link, and skips the test on Windows, where that needs
// admin rights.
func Symlink(t testing.TB, target, link string) {
	t.Helper()
	if windows {
		t.Skip("a symbolic link needs admin rights on Windows")
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// NeedsSh skips a test on Windows that puts a shell script in place of a
// command.
func NeedsSh(t testing.TB) {
	t.Helper()
	if windows {
		t.Skip("uses a shell script as a stand-in command")
	}
}
