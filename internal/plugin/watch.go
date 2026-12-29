package plugin

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/abdallah/session-hub/internal/gitinfo"
	"github.com/abdallah/session-hub/internal/herdr"
	"github.com/abdallah/session-hub/internal/paths"
)

// RunWatch implements `sessionhub watch`: the watcher as a plain process,
// for a machine without herdr. With a herdr socket it is the plugin's
// watcher. It waits for the lock while another watcher runs. With --detach it starts
// the watcher in the background, unless one runs, and returns.
func RunWatch(ctx context.Context, args []string) error {
	if len(args) == 1 && args[0] == "--detach" {
		return watchDetached(paths.StateDir())
	}
	if len(args) != 0 {
		return errors.New("usage: sessionhub watch [--detach]")
	}
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	return runWatcher(ctx, paths.StateDir(), herdr.SocketPath(), true, loadClient, gitinfo.Lookup,
		log.New(os.Stderr, "", log.LstdFlags|log.LUTC))
}

// watchDetached starts `sessionhub watch` in the background, logging to
// watcher.log, when no watcher runs.
func watchDetached(stateDir string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if running, err := watcherRunning(stateDir); err != nil || running {
		return err
	}
	p, err := spawnWatcher(stateDir, exe, "watch")
	if err != nil {
		return err
	}
	return p.Release()
}
