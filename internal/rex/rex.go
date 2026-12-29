// Package rex runs the rex command, Rex's CLI, for sessions in a Rex
// terminal block. The command speaks the Rex server's WebSocket control API.
package rex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// callTimeout bounds one rex command. startTimeout bounds one that creates a
// terminal: giving up on it could leave a Claude nobody knows about.
const (
	callTimeout  = 5 * time.Second
	startTimeout = 20 * time.Second
)

// submitPause is the pause between typed text and Enter: Claude reads text
// and Enter that arrive together as one paste, and does not submit it.
const submitPause = 150 * time.Millisecond

// ErrGone is a block call's answer once the session or block is gone.
var ErrGone = errors.New("rex block not found")

// Installed reports whether this machine has the rex command.
func Installed() bool {
	bin, _ := find()
	return bin != ""
}

// Up reports whether Rex is installed and its server answers.
func Up(ctx context.Context) bool {
	if !Installed() {
		return false
	}
	_, _, err := run(ctx, "ls", "--json")
	return err == nil
}

// run runs rex with args and returns its stdout. On failure the error is
// what rex printed to stderr, which is also returned. It never starts a Rex
// server.
func run(ctx context.Context, args ...string) (out []byte, stderr string, err error) {
	limit := callTimeout
	if args[0] == "new" || args[0] == "run" {
		limit = startTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	bin, _ := find()
	if bin == "" {
		return nil, "", errors.New("the rex command is not installed")
	}
	cmd := exec.CommandContext(cctx, bin, append([]string{"--autostart=false"}, args...)...)
	var eb bytes.Buffer
	cmd.Stderr = &eb
	out, err = cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(eb.String())
		if msg == "" {
			return nil, "", err
		}
		return nil, msg, errors.New(msg)
	}
	return out, "", nil
}

// Call runs `rex block call -s SESSION -b BLOCK METHOD ARGS` and returns its
// JSON result. A session that is "" or no longer holds the block is looked
// up. A block that is gone is ErrGone.
func Call(ctx context.Context, session, block, method string, args any) ([]byte, error) {
	body, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	if session == "" {
		if s, ok := holders.Load(block); ok {
			session = s.(string)
		}
	}
	if session != "" {
		res, stderr, err := run(ctx, "block", "call", "-s", session, "-b", block, method, string(body))
		if !missing(stderr) {
			return res, err
		}
	}
	found, err := sessionOf(ctx, block)
	if err != nil {
		return nil, err
	}
	res, stderr, err := run(ctx, "block", "call", "-s", found, "-b", block, method, string(body))
	if missing(stderr) {
		return nil, ErrGone
	}
	return res, err
}

// missing reports whether stderr says the session or block does not exist,
// and not that the server is away.
func missing(stderr string) bool {
	return strings.Contains(stderr, " target ") && strings.Contains(stderr, "not found")
}

// holders remembers the session sessionOf found for each block.
var holders sync.Map

// sessionOf returns the session that holds block, or ErrGone. Rex looks for
// a block in one session only, so this asks each.
func sessionOf(ctx context.Context, block string) (string, error) {
	all, err := sessions(ctx)
	if err != nil {
		return "", err
	}
	for _, s := range all {
		ids, stderr, err := blocks(ctx, s.ID)
		if missing(stderr) {
			continue // the session ended meanwhile
		}
		if err != nil {
			return "", err
		}
		if slices.Contains(ids, block) {
			holders.Store(block, s.ID)
			return s.ID, nil
		}
	}
	holders.Delete(block)
	return "", ErrGone
}

// blocks lists the IDs of the session's blocks.
func blocks(ctx context.Context, session string) (ids []string, stderr string, err error) {
	res, stderr, err := run(ctx, "block", "ls", "-s", session, "--json")
	if err != nil {
		return nil, stderr, err
	}
	var in struct {
		Blocks *[]struct {
			ID string `json:"block_id"`
		}
	}
	if json.Unmarshal(res, &in) != nil || in.Blocks == nil {
		return nil, "", errors.New("bad JSON from rex block ls")
	}
	for _, b := range *in.Blocks {
		ids = append(ids, b.ID)
	}
	return ids, "", nil
}

// ClaudeRuns reports whether a process named claude runs in the block. Rex
// reports process names, not the Claude session ID. In WSL it reports only
// wsl.exe, so Claude is looked up among the Linux processes.
func ClaudeRuns(ctx context.Context, session, block string) (bool, error) {
	res, err := Call(ctx, session, block, "process", map[string]any{})
	if err != nil {
		return false, err
	}
	type proc struct{ Name, Argv0, Script string }
	var out struct {
		Foreground *proc
		Child      *proc
		Ancestors  []proc
	}
	if err := json.Unmarshal(res, &out); err != nil {
		return false, errors.New("bad JSON from rex process")
	}
	procs := out.Ancestors
	for _, p := range []*proc{out.Foreground, out.Child} {
		if p != nil {
			procs = append(procs, *p)
		}
	}
	for _, p := range procs {
		if p.Name == "claude" || strings.Contains(p.Argv0, "claude") || strings.Contains(p.Script, "claude") {
			return true, nil
		}
	}
	if _, windows := find(); windows {
		return claudeInWSL(block), nil
	}
	return false, nil
}

// Screen returns the block's screen and scrollback as plain text, one line
// per line the program wrote.
// shortcut: Rex has no call for the screen alone, and this one fails with
// too_large once the scrollback passes 960 KiB; page it with max_bytes and
// blob_read if long sessions hit that.
func Screen(ctx context.Context, session, block string) (string, error) {
	res, err := Call(ctx, session, block, "format", map[string]any{"format": "text", "trim": true, "unwrap": true})
	if err != nil {
		return "", err
	}
	var out struct{ Content string }
	if err := json.Unmarshal(res, &out); err != nil {
		return "", errors.New("bad JSON from rex format")
	}
	return out.Content, nil
}

// Write types data into the block.
func Write(ctx context.Context, session, block, data string) error {
	_, err := Call(ctx, session, block, "write", map[string]string{"data": data})
	return err
}

// Submit types text into the block and presses Enter. Text with a newline
// goes in as a bracketed paste, so the newline does not submit half of it.
func Submit(ctx context.Context, session, block, text string) error {
	if strings.Contains(text, "\n") {
		text = "\x1b[200~" + text + "\x1b[201~"
	}
	if err := Write(ctx, session, block, text); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(submitPause):
	}
	return Write(ctx, session, block, "\r")
}

// created is what `rex new --json` and `rex run --json` print.
type created struct {
	SessionID      string   `json:"session_id"`
	BlockIDs       []string `json:"block_ids"`
	InitialWindows []struct {
		BlockIDs []string `json:"block_ids"`
	} `json:"initial_windows"`
}

func (c created) block() string {
	if len(c.InitialWindows) > 0 && len(c.InitialWindows[0].BlockIDs) > 0 {
		return c.InitialWindows[0].BlockIDs[0]
	}
	if len(c.BlockIDs) > 0 {
		return c.BlockIDs[0]
	}
	return ""
}

// start runs a rex command that creates a terminal, with argv in dir in it,
// and returns what it made.
func start(ctx context.Context, args []string, dir string, argv []string) (created, error) {
	var c created
	if _, windows := find(); windows {
		w, err := wslArgs(dir, argv)
		if err != nil {
			return c, err
		}
		args = append(args, w...)
	} else {
		args = append(args, nativeArgs(runtime.GOOS, dir, argv)...)
	}
	res, _, err := run(ctx, args...)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(res, &c); err != nil || c.block() == "" {
		return c, fmt.Errorf("rex %s printed no block ID", args[0])
	}
	return c, nil
}

// nativeArgs are the arguments that run argv in dir on this system, goos.
func nativeArgs(goos, dir string, argv []string) []string {
	var args []string
	if dir != "" {
		args = append(args, "-c", dir)
	}
	if goos == "windows" {
		// Rex's server can have an older PATH than this user, and a login
		// shell there adds nothing.
		args = append(args, "--shell=none")
		if p, err := exec.LookPath(argv[0]); err == nil {
			argv = append([]string{p}, argv[1:]...)
		}
	}
	return append(append(args, "--"), argv...)
}

// New runs argv in a new session labelled label, in dir ("" is Rex's
// default directory), and returns the session and its block. Rex shows the session in no app, so nothing loses
// focus. The block closes when argv exits.
func New(ctx context.Context, label, dir string, argv []string) (session, block string, err error) {
	args := []string{"new", label, "--json"}
	c, err := start(ctx, args, dir, argv)
	if err == nil && c.SessionID == "" {
		err = errors.New("rex new printed no session ID")
	}
	return c.SessionID, c.block(), err
}

// Run runs argv in a new, focused tab of the current session ($REX_SESSION,
// else Rex's default) and returns its block. dir "" is Rex's default
// directory.
func Run(ctx context.Context, dir string, argv []string) (block string, err error) {
	args := []string{"run", "--json"}
	c, err := start(ctx, args, dir, argv)
	return c.block(), err
}

// RunIn runs argv in dir in a new tab, without focus, of the session whose
// label or ID is target, and returns that session's ID and the new block.
func RunIn(ctx context.Context, target, dir string, argv []string) (session, block string, err error) {
	all, err := sessions(ctx)
	if err != nil {
		return "", "", err
	}
	n := 0
	for _, s := range all {
		if s.ID == target || s.Label == target {
			session = s.ID
			n++
		}
	}
	switch {
	case n == 0:
		return "", "", fmt.Errorf("no Rex session is named %q", target)
	case n > 1:
		return "", "", fmt.Errorf("%d Rex sessions are named %q; use the session's ID", n, target)
	}
	c, err := start(ctx, []string{"run", "--json", "--focus=false", "-s", session}, dir, argv)
	return session, c.block(), err
}

// Focus focuses the block in its session.
func Focus(ctx context.Context, block string) error {
	session, err := sessionOf(ctx, block)
	if err != nil {
		return err
	}
	_, _, err = run(ctx, "block", "focus", "-s", session, "--", block)
	return err
}

// Close ends the block and the program in it, and leaves its session.
func Close(ctx context.Context, session, block string) error {
	_, _, err := run(ctx, "block", "close", "-s", session, "--", block)
	return err
}

type rexSession struct {
	ID    string `json:"session_id"`
	Label string
}

func sessions(ctx context.Context) ([]rexSession, error) {
	res, _, err := run(ctx, "ls", "--json")
	if err != nil {
		return nil, err
	}
	var all struct{ Sessions []rexSession }
	if json.Unmarshal(res, &all) != nil {
		return nil, errors.New("bad JSON from rex ls")
	}
	return all.Sessions, nil
}

// LabelPrefix starts the label of every session sessionhub creates.
const LabelPrefix = "sessionhub: "

// Reap ends session when sessionhub created it and its last block is gone:
// Rex keeps a session whose command exited, empty. Any other session, and
// any failure, changes nothing.
func Reap(ctx context.Context, session string) {
	reap(ctx, func(id string) bool { return id == session })
}

// ReapAll is Reap for every session.
func ReapAll(ctx context.Context) { reap(ctx, func(string) bool { return true }) }

func reap(ctx context.Context, match func(id string) bool) {
	all, err := sessions(ctx)
	if err != nil {
		return
	}
	for _, s := range all {
		if !match(s.ID) || !strings.HasPrefix(s.Label, LabelPrefix) {
			continue
		}
		if ids, _, err := blocks(ctx, s.ID); err == nil && len(ids) == 0 {
			Kill(ctx, s.ID)
		}
	}
}

// Kill ends the session and every program in it.
func Kill(ctx context.Context, session string) error {
	_, _, err := run(ctx, "session", "kill", "--", session)
	return err
}
