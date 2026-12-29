package rex

import "testing"

// SetProcRoot reads processes from dir instead of /proc for one test.
func SetProcRoot(t *testing.T, dir string) {
	old := procRoot
	procRoot = dir
	t.Cleanup(func() { procRoot = old })
}
