# Handover prompt: Rex as a second terminal backend

Paste the text below into a new Claude Code session started in
`/home/abdallah/Code/session-hub`.

---

Make Rex a second terminal backend for session-hub, next to herdr, so that
`sessionhub start`, `sessionhub resume`, `sessionhub remote-control`, and
`sessionhub move` work on a machine that runs Rex instead of herdr, and a move
can go herdr to Rex or Rex to herdr across machines.

Work on a new branch and worktree (`rex-backend`). Write the plan first in
`docs/dev/plans/rex-backend.md`, in the shape of `docs/dev/plans/attach.md`
(Shape, Routes, Watcher, CLI, Limits, Acceptance), then implement it.
Run `worklog note "rex backend"` at the start and `worklog note "done: rex backend"`
at the end.

## What exists

- Sessions already record `rex_session` and `rex_block` from `REX_SESSION` and
  `REX_BLOCK` (`internal/hooks/hooks.go`, `internal/api/types.go`). Rex sets
  both for every program in a Rex terminal.
- `sessionhub attach` mirrors a Rex block through the `rex` CLI:
  `internal/plugin/mirror_rex.go` runs `rex block call -s S -b B format|write`.
  `rex block stream` is still not implemented, so it polls every 250 ms. Keep
  that; do not touch the stream.
- The attach request accepts a session with a Rex block and no herdr pane:
  `internal/store/control.go:167`. Every other control action still requires a
  herdr pane.
- The watcher is the herdr plugin (`internal/plugin/watcher.go`,
  `newWatcher(... herdrSession ...)`). It claims control requests from
  `GET /v1/machines/self/control`, runs starts through `startRunner`
  (`internal/plugin/control.go:151`, which calls `resume.StartNew` in
  `internal/resume/newsession.go:87`), and runs moves in
  `internal/plugin/move.go` (`idlePane` at line 487, `endSession` at 529, both
  herdr-only).
- `sessionhub resume` (`internal/resume/resume.go`, table in `docs/cli.md`
  around line 90) has no Rex row: on a machine without herdr it prints
  `cd <cwd> && claude --resume <uuid>`.
- Server docs: `docs/server.md`; plugin docs: `docs/plugin.md`; CLI: `docs/cli.md`.

## Rex facts (verified 2026-11-11 on Rex 0.0.1794371922, API revision 13)

- `rex new NAME -c DIR --json -- claude --resume UUID --remote-control` creates a
  session and returns `.session_id` and `.initial_windows[0].block_ids[0]`.
  `rex run -s S -c DIR --json -- ...` opens a tab in an existing session.
- `rex block call -s S -b B process '{}'` (method
  `com.superlogical.terminal.process`) returns the processes in the terminal
  and how the program exited: use it for the idle check and for "is Claude
  still running".
- `rex block call -s S -b B write '{"data":"..."}'` types into the block.
- `rex events -s S --json` streams session events; `rex ls --json`,
  `rex block ls -s S --json`, `rex session inspect S --json` list state.
- `rex session kill S` ends a session. Short IDs resolve by suffix.
- `rex whoami --json` reports `rex_version`, `api_revision`, and the socket.
- Guide: `rex __internal skill --feature-session-naming=false`. Docs:
  `https://www.superlogical.com/rex/docs/reference/cli.md`.

## Work items

1. Watcher without herdr. Let the watcher start when there is no herdr socket,
   as a plain process (`sessionhub watch`, plus a systemd user unit installed
   by `sessionhub install-watcher`, same shape as the server unit on togh).
   Session discovery on a Rex-only machine comes from the hooks, which already
   report `rex_session`/`rex_block`; the watcher only needs liveness, which it
   gets from `terminal.process`. Keep the herdr plugin path unchanged.
2. Backend choice per session. A session's row has a herdr pane, a Rex block,
   or neither. Add one place that answers "which backend runs this session"
   and route `start`, `resume`, `remote-control`, and `move` on it. Machines
   report which backends they have (`herdr`, `rex`, both) on their
   `PUT /v1/machines/self/...` heartbeat so the server can refuse a start or
   move target that has neither, with the same `409` wording it uses today for
   "not in herdr".
3. Rex start: `resume.StartNew` gets a Rex variant that runs `rex new`, records
   the returned session and block IDs on the session row, and waits for the
   Remote Control link the way the herdr variant does.
4. Rex move: `idlePane` and `endSession` get Rex variants (`process` for idle,
   `write` of `/exit` plus `process` until Claude is gone). The target side
   starts with the Rex start from item 3.
5. Store and routes: `internal/store/control.go:167` accepts a Rex block for
   `remote_control` and `start` requests too, not only `attach`. Extend
   `TestAuthMatrix` cases and `docs/server.md` rows that say "herdr pane".
6. CLI: `sessionhub resume` gets Rex rows (this machine: `rex run` or focus the
   block with `rex block focus`; other machine: print the `ssh -t` recipe with
   `sessionhub resume`). Update the table in `docs/cli.md`.

## Constraints

- Minimal change (ponytail): reuse `mirror_rex.go`'s `call` helper for every
  `rex block call`. No new abstractions beyond the one backend switch.
- Every new branch of logic gets a test. Rex calls are tested with a fake
  `rex` binary on PATH, the way `internal/plugin/mirror_rex_test.go` does; keep
  live tests behind the same build tag as `mirror_rex_live_test.go`.
- Do not change the attach poll or the `rex.data.terminal.v1` shortcut comment.
- Commit messages follow `~/.claude/rules/tone-of-voice.md`, no Co-Authored-By.
- `go test ./...` must pass (server package takes about 5 minutes).
- Deploy after merge following the memory note "Deploy on togh": back up the
  SQLite file, install the binary, restart the unit, check `/healthz`, reinstall
  the plugin and mod.

## Acceptance

- On a Rex-only machine with the watcher running, `sessionhub start <machine>`
  opens a Rex session running Claude with Remote Control and prints the link.
- `sessionhub move <id> <rex-machine>` from a herdr machine ends with the
  session resumed in a Rex session there, and the reverse direction lands in a
  herdr workspace.
- `sessionhub resume <id>` on the Rex machine focuses the block when Claude
  runs, or starts it with `rex run` in the session's cwd when it does not.
- A machine with neither backend still gets the current `409`.
- `docs/cli.md`, `docs/plugin.md`, and `docs/server.md` say "herdr pane or Rex
  block" wherever the old text said "herdr pane", and the resume table has the
  Rex rows.
