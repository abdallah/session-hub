package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows/registry"

	"github.com/abdallah/session-hub/internal/paths"
)

// runValue is the name of sessionhub's value under runKey, whose commands
// Windows runs when the user signs in. It needs no admin rights, unlike a
// logon task.
const runValue = "sessionhub"

// Tests replace these.
var (
	runKey        = `Software\Microsoft\Windows\CurrentVersion\Run`
	watcherBinary = paths.Binary
)

// RunInstallWatcher implements `sessionhub install-watcher`: it registers the
// watcher to start at sign-in, stops one from an older binary, and starts it.
//
// shortcut: a watcher that crashes stays down until the next sign-in or
// install-watcher, add a supervisor if that happens.
func RunInstallWatcher(ctx context.Context, args []string) error {
	bin := watcherBinary()
	if _, err := os.Stat(bin); err != nil {
		return fmt.Errorf("install-watcher: %w", err)
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("install-watcher: open the Run key: %w", err)
	}
	defer k.Close()
	// Without conhost --headless, Windows opens a terminal window for a
	// moment at every sign-in.
	if err := k.SetStringValue(runValue, `conhost.exe --headless "`+bin+`" watch --detach`); err != nil {
		return fmt.Errorf("install-watcher: %w", err)
	}
	if err := stopRunning(); err != nil {
		return fmt.Errorf("install-watcher: %w", err)
	}
	p, err := spawnWatcher(paths.StateDir(), bin, "watch")
	if err != nil {
		return fmt.Errorf("install-watcher: %w", err)
	}
	fmt.Println("started the watcher; it also starts when you sign in")
	return p.Release()
}

// RunUninstallWatcher implements `sessionhub uninstall-watcher`: it stops the
// watcher and no longer starts it at sign-in.
func RunUninstallWatcher(ctx context.Context, args []string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err == nil {
		err = k.DeleteValue(runValue)
		k.Close()
	}
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("uninstall-watcher: %w", err)
	}
	return stopRunning()
}

func stopRunning() error {
	stopped, err := stopWatcher(paths.StateDir(), stopWatcherTimeout)
	if stopped {
		fmt.Println("stopped the running watcher")
	}
	return err
}
