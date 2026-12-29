package rex

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// In WSL, Rex is the Windows app: its rex.exe runs from WSL, shows every WSL
// program as wsl.exe, and gives it REX_BLOCK but not REX_SESSION.

// WindowsRex is where the Windows app keeps rex.exe, seen from WSL. The
// watcher's PATH has no Windows directories. Tests clear it.
var WindowsRex = "/mnt/c/Users/*/AppData/Local/Superlogical/Rex/bin/rex.exe"

// ProcRoot is /proc; tests replace it.
var ProcRoot = "/proc"

// find returns the rex command, and whether it is the Windows one. A Linux
// rex on PATH comes first. bin is "" when there is none.
func find() (bin string, windows bool) {
	if p, err := exec.LookPath("rex"); err == nil {
		return p, false
	}
	if p, err := exec.LookPath("rex.exe"); err == nil {
		return p, true
	}
	if m, _ := filepath.Glob(WindowsRex); len(m) > 0 {
		return m[0], true
	}
	return "", false
}

// claudeInWSL reports whether a claude that carries block's REX_BLOCK runs in
// the foreground of the block's terminal. A stopped or background claude is
// not on the screen, and neither is one in herdr or a multiplexer started
// from the block, which inherit REX_BLOCK.
func claudeInWSL(block string) bool {
	return anyClaude(block, func(dir string, env []string) bool {
		return !hasVar(env, "HERDR_PANE_ID", "TMUX", "STY", "ZELLIJ") && foreground(dir)
	})
}

// ClaudeSurvives reports whether a claude started from block still runs in
// WSL although the block is gone, as in tmux after its tab closed. A claude
// in a herdr pane is herdr's to report.
func ClaudeSurvives(block string) bool {
	if _, windows := find(); !windows {
		return false
	}
	return anyClaude(block, func(_ string, env []string) bool { return !hasVar(env, "HERDR_PANE_ID") })
}

// anyClaude reports whether ok holds for a process named claude with block in
// its environment. dir is the process's directory in /proc.
func anyClaude(block string, ok func(dir string, env []string) bool) bool {
	dirs, _ := filepath.Glob(filepath.Join(ProcRoot, "[0-9]*"))
	for _, d := range dirs {
		if comm, err := os.ReadFile(filepath.Join(d, "comm")); err != nil || strings.TrimSpace(string(comm)) != "claude" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(d, "environ"))
		if err != nil {
			continue
		}
		if env := strings.Split(string(b), "\x00"); slices.Contains(env, "REX_BLOCK="+block) && ok(d, env) {
			return true
		}
	}
	return false
}

func hasVar(env []string, names ...string) bool {
	return slices.ContainsFunc(env, func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains(names, name)
	})
}

// foreground reports whether the process is in its terminal's foreground
// group: fields 5 (pgrp) and 8 (tpgid) of /proc/<pid>/stat. The name in
// field 2 can hold spaces, so fields count from the last ")".
func foreground(dir string) bool {
	b, _ := os.ReadFile(filepath.Join(dir, "stat"))
	f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
	return len(f) > 5 && f[2] == f[5]
}

// plainWord is an argument a shell takes as it is.
var plainWord = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// wslArgs are the rex arguments that run argv in dir in this WSL
// distribution, through a login shell that starts from this process's PATH:
// WSL gives a new process none of the user's own directories. The shell is
// not interactive, as with Rex on Linux. Quotes do not survive the way
// through rex.exe and wsl.exe, so argv must be plain words.
func wslArgs(dir string, argv []string) ([]string, error) {
	for _, a := range argv {
		if !plainWord.MatchString(a) {
			return nil, fmt.Errorf("can't pass %q to WSL through Rex", a)
		}
	}
	// WSL_DISTRO_NAME is not set in the watcher; / is \\wsl.localhost\NAME\.
	out, err := exec.Command("wslpath", "-w", "/").Output()
	if err != nil {
		return nil, fmt.Errorf("wslpath: %w", err)
	}
	distro := path.Base(strings.ReplaceAll(strings.TrimSpace(string(out)), `\`, "/"))
	if distro == "" || distro == "/" || distro == "." {
		return nil, errors.New("wslpath printed no distribution name")
	}
	if dir == "" {
		dir = "~"
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	return []string{"--shell=none", "--", "wsl.exe", "-d", distro, "--cd", dir,
		"-e", "/usr/bin/env", "PATH=" + os.Getenv("PATH"), shell, "-lc",
		"exec " + strings.Join(argv, " ")}, nil
}
