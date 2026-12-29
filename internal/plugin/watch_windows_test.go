package plugin

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"

	"github.com/abdallah/session-hub/internal/paths"
)

// install-watcher starts one watcher and registers it for the next sign-in;
// run again, it replaces it; uninstall-watcher undoes both.
func TestInstallWatcherWindows(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SESSIONHUB_STATE_DIR", dir)
	t.Setenv("SESSIONHUB_PLUGIN_TEST_HELPER", "watch")
	old := runKey
	runKey = `Software\sessionhub-test\Run`
	t.Cleanup(func() {
		registry.DeleteKey(registry.CURRENT_USER, runKey)
		registry.DeleteKey(registry.CURRENT_USER, `Software\sessionhub-test`)
		runKey = old
	})
	exe, _ := os.Executable()
	watcherBinary = func() string { return exe }
	t.Cleanup(func() { watcherBinary = paths.Binary })

	pid := func() string { b, _ := os.ReadFile(filepath.Join(dir, watcherLockFile)); return string(b) }
	ctx := context.Background()
	if err := RunInstallWatcher(ctx, nil); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the watcher", func() bool { r, _ := watcherRunning(dir); return r && pid() != "" })
	first := pid()
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := k.GetStringValue(runValue)
	k.Close()
	if want := `conhost.exe --headless "` + exe + `" watch --detach`; err != nil || got != want {
		t.Errorf("Run value %q (%v), want %q", got, err, want)
	}
	if err := RunInstallWatcher(ctx, nil); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a new watcher", func() bool { r, _ := watcherRunning(dir); return r && pid() != "" && pid() != first })
	if err := RunUninstallWatcher(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if r, _ := watcherRunning(dir); r {
		t.Error("the watcher still runs")
	}
	k, err = registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if _, _, err := k.GetStringValue(runValue); err != registry.ErrNotExist {
		t.Errorf("Run value after uninstall: %v", err)
	}
	if err := RunUninstallWatcher(ctx, nil); err != nil {
		t.Errorf("uninstall twice: %v", err)
	}
}
