//go:build !windows

package plugin

import (
	"os"
	"strings"
	"testing"
)

func TestCommandLine(t *testing.T) {
	got, err := commandLine(os.Getpid())
	if err != nil || !strings.HasPrefix(got, os.Args[0]) || strings.Contains(got, "\x00") {
		t.Fatalf("commandLine(self) = %q, %v; want it to start with %q", got, err, os.Args[0])
	}
	if _, err := commandLine(1 << 30); err == nil {
		t.Error("a PID that doesn't exist has a command line")
	}
}
