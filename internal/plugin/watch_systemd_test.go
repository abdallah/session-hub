//go:build !windows

package plugin

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInstallWatcher(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("SESSIONHUB_STATE_DIR", t.TempDir())
	var calls []string
	old := systemctl
	systemctl = func(_ context.Context, args ...string) error {
		calls = append(calls, strings.Join(args, " "))
		return nil
	}
	t.Cleanup(func() { systemctl = old })
	unit := filepath.Join(cfg, "systemd", "user", watcherUnit)

	// A herdr socket that is not the default reaches the unit.
	t.Setenv("HERDR_SOCKET_PATH", "/run/user/1000/herdr/work.sock")
	if err := RunInstallWatcher(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(unit); !strings.Contains(string(b), "Environment=\"HERDR_SOCKET_PATH=/run/user/1000/herdr/work.sock\"\nRestart=always") {
		t.Fatalf("unit %q, want the socket path", b)
	}
	calls = nil
	t.Setenv("HERDR_SOCKET_PATH", "")
	if err := RunInstallWatcher(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(unit); err != nil || !strings.Contains(string(b), "ExecStart=%h/.local/bin/sessionhub watch\nRestart=always") ||
		strings.Contains(string(b), "Environment") {
		t.Fatalf("unit %q, %v", b, err)
	}
	if want := []string{"daemon-reload", "enable " + watcherUnit, "restart " + watcherUnit}; !slices.Equal(calls, want) {
		t.Errorf("systemctl calls %q, want %q", calls, want)
	}
	calls = nil
	if err := RunUninstallWatcher(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(unit); !os.IsNotExist(err) {
		t.Errorf("unit still there: %v", err)
	}
	if want := []string{"disable --now " + watcherUnit, "daemon-reload"}; !slices.Equal(calls, want) {
		t.Errorf("systemctl calls %q, want %q", calls, want)
	}
	// A second uninstall has nothing to do.
	calls = nil
	if err := RunUninstallWatcher(context.Background(), nil); err != nil || len(calls) != 0 {
		t.Errorf("second uninstall: %v, calls %q", err, calls)
	}
}
