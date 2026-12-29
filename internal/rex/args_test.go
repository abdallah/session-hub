package rex

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestNativeArgs(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		goos, dir string
		argv      []string
		want      []string
	}{
		{"linux", "/w", []string{"claude", "--resume", "x"}, []string{"-c", "/w", "--", "claude", "--resume", "x"}},
		{"windows", `C:\w`, []string{self, "--resume", "x"}, []string{"-c", `C:\w`, "--shell=none", "--", self, "--resume", "x"}},
		{"windows", "", []string{"no-such-program"}, []string{"--shell=none", "--", "no-such-program"}},
	} {
		if got := nativeArgs(c.goos, c.dir, c.argv); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.goos, got, c.want)
		}
	}
	// On Windows the program is started by its full path.
	t.Setenv("PATH", filepath.Dir(self))
	if got := nativeArgs("windows", "", []string{filepath.Base(self)}); !slices.Equal(got, []string{"--shell=none", "--", self}) {
		t.Errorf("not resolved: %q", got)
	}
}
