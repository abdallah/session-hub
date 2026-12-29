package rex_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/abdallah/session-hub/internal/rex"
	"github.com/abdallah/session-hub/internal/rex/rextest"
)

// TestSessionResolved: Rex in WSL passes on REX_BLOCK but not REX_SESSION,
// and a call without the session would read as a block that is gone.
func TestSessionResolved(t *testing.T) {
	ctx := context.Background()
	for _, session := range []string{"", "session:stale"} {
		t.Run("recorded "+session, func(t *testing.T) {
			state := rextest.Fake(t)
			rextest.Set(t, state, "stale", "")
			if ok, err := rex.ClaudeRuns(ctx, session, "block:1"); err != nil || !ok {
				t.Fatalf("ClaudeRuns = %v, %v; want true", ok, err)
			}
			if !rextest.Called(t, state, "block call -s session:1 -b block:1 process") {
				t.Errorf("calls = %q", rextest.Read(t, state, "calls"))
			}
			rextest.Set(t, state, "gone", "")
			if _, err := rex.ClaudeRuns(ctx, session, "block:1"); !errors.Is(err, rex.ErrGone) {
				t.Errorf("missing block = %v, want ErrGone", err)
			}
		})
	}
}

func TestServerDown(t *testing.T) {
	state := rextest.Fake(t)
	ctx := context.Background()
	if !rex.Up(ctx) {
		t.Fatal("Up = false with a server")
	}
	rextest.Set(t, state, "down", "")
	if rex.Up(ctx) {
		t.Error("Up = true without a server")
	}
	if _, err := rex.ClaudeRuns(ctx, "", "block:1"); err == nil || errors.Is(err, rex.ErrGone) {
		t.Errorf("ClaudeRuns = %v; want an error that is not ErrGone", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(rextest.Read(t, state, "calls")), "\n") {
		if !strings.HasPrefix(line, "--autostart=false ") {
			t.Errorf("call %q can start the server", line)
		}
	}
}

func setProcRoot(t *testing.T, dir string) {
	old := rex.ProcRoot
	rex.ProcRoot = dir
	t.Cleanup(func() { rex.ProcRoot = old })
}

// proc writes one process of a fake /proc.
func proc(t *testing.T, root string, pid int, comm, tpgid string, env ...string) {
	t.Helper()
	d := filepath.Join(root, strconv.Itoa(pid))
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"comm": comm + "\n", "environ": strings.Join(env, "\x00") + "\x00",
		"stat": fmt.Sprintf("%d (%s) S 1 %d 1 34821 %s 0 0", pid, comm, pid, tpgid)} {
		if err := os.WriteFile(filepath.Join(d, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestClaudeRunsInWSL(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name, comm, tpgid string
		env               []string
		want, survives    bool
	}{
		{"claude in the block", "claude", "7", []string{"A=b", "REX_BLOCK=block:1"}, true, true},
		{"claude in another block", "claude", "7", []string{"REX_BLOCK=block:12"}, false, false},
		{"a tool claude started", "node", "7", []string{"REX_BLOCK=block:1"}, false, false},
		{"a stopped or background claude", "claude", "9", []string{"REX_BLOCK=block:1"}, false, true},
		{"a herdr pane that inherited the block", "claude", "7", []string{"REX_BLOCK=block:1", "HERDR_PANE_ID=w1:p1"}, false, false},
		{"tmux in the block", "claude", "7", []string{"REX_BLOCK=block:1", "TMUX=/tmp/x"}, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			state := rextest.FakeWSL(t)
			root := t.TempDir()
			setProcRoot(t, root)
			proc(t, root, 7, c.comm, c.tpgid, c.env...)
			if got := rex.ClaudeSurvives("block:1"); got != c.survives {
				t.Errorf("ClaudeSurvives = %v, want %v", got, c.survives)
			}
			if got, err := rex.ClaudeRuns(ctx, "", "block:1"); err != nil || got != c.want {
				t.Errorf("ClaudeRuns = %v, %v; want %v", got, err, c.want)
			}
			rextest.Set(t, state, "gone", "")
			if _, err := rex.ClaudeRuns(ctx, "", "block:1"); !errors.Is(err, rex.ErrGone) {
				t.Errorf("gone block = %v, want ErrGone", err)
			}
		})
	}
}

func TestStartInWSL(t *testing.T) {
	state := rextest.FakeWSL(t)
	t.Setenv("SHELL", "/usr/bin/zsh")
	ctx := context.Background()
	s, b, err := rex.New(ctx, "label", "/home/me/my app", []string{"claude", "--resume", "id-1"})
	if err != nil || s != "session:new" || b != "block:new" {
		t.Fatalf("New = %q, %q, %v", s, b, err)
	}
	want := "new label --json --shell=none -- wsl.exe -d Ubuntu-20.04 --cd /home/me/my app -e /usr/bin/env PATH=" + os.Getenv("PATH") + " /usr/bin/zsh -lc exec claude --resume id-1\n"
	if !rextest.Called(t, state, want) {
		t.Errorf("calls = %q, want %q", rextest.Read(t, state, "calls"), want)
	}
	// Quotes do not survive the way to the shell, so nothing that needs
	// them, or that the shell would act on, gets there.
	rextest.Set(t, state, "calls", "")
	for _, arg := range []string{"a b", "$(x)", "a;b", "'", ""} {
		if _, _, err := rex.New(ctx, "label", "/tmp", []string{"claude", arg}); err == nil {
			t.Errorf("New with argument %q succeeded", arg)
		}
	}
	if rextest.Called(t, state, "new ") {
		t.Errorf("calls = %q, want no start", rextest.Read(t, state, "calls"))
	}
}

func TestRunIn(t *testing.T) {
	ctx := context.Background()
	for _, target := range []string{"mine", "session:1"} {
		state := rextest.Fake(t)
		s, b, err := rex.RunIn(ctx, target, "/tmp", []string{"claude"})
		if err != nil || s != "session:1" || b != "block:run" {
			t.Fatalf("RunIn(%q) = %q, %q, %v", target, s, b, err)
		}
		if !rextest.Called(t, state, "run --json --focus=false -s session:1 -c /tmp -- claude") {
			t.Errorf("calls = %q", rextest.Read(t, state, "calls"))
		}
	}
	state := rextest.Fake(t)
	for target, want := range map[string]string{"nosuch": "no Rex session", "twice": "2 Rex sessions"} {
		if _, _, err := rex.RunIn(ctx, target, "/tmp", []string{"claude"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("RunIn(%q) = %v, want %q", target, err, want)
		}
	}
	if rextest.Called(t, state, "run ") {
		t.Errorf("calls = %q, want no start", rextest.Read(t, state, "calls"))
	}
}
