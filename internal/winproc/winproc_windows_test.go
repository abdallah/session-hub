package winproc

import (
	"os"
	"strings"
	"testing"
)

func TestSelf(t *testing.T) {
	want, _ := os.Executable()
	if got := Exe(os.Getpid()); !strings.EqualFold(got, want) {
		t.Errorf("Exe = %q, want %q", got, want)
	}
	if got := Parent(os.Getpid()); got != os.Getppid() {
		t.Errorf("Parent = %d, want %d", got, os.Getppid())
	}
	if Exe(-1) != "" || Parent(-1) != 0 {
		t.Error("a missing process has an executable or a parent")
	}
}
