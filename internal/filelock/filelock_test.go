package filelock

import (
	"os"
	"path/filepath"
	"testing"
)

func open(t *testing.T, path string) *os.File {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestTryLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	a, b := open(t, path), open(t, path)
	if held, err := TryLock(a); held || err != nil {
		t.Fatalf("first: held %v err %v", held, err)
	}
	if held, err := TryLock(b); !held || err != nil {
		t.Fatalf("second: held %v err %v, want held", held, err)
	}
	// The watcher writes its PID here, and install-watcher reads it while
	// the watcher runs.
	if _, err := a.WriteString("1234"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "1234" {
		t.Fatalf("read while locked: %q, %v", got, err)
	}
	a.Close()
	if held, err := TryLock(b); held || err != nil {
		t.Fatalf("after close: held %v err %v", held, err)
	}
}

func TestLockWaits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	a, b := open(t, path), open(t, path)
	if err := Lock(a); err != nil {
		t.Fatal(err)
	}
	got := make(chan error, 1)
	go func() { got <- Lock(b) }()
	select {
	case err := <-got:
		t.Fatalf("Lock returned while another handle held it: %v", err)
	default:
	}
	a.Close()
	if err := <-got; err != nil {
		t.Fatal(err)
	}
}
