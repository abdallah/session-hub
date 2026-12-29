# Native Windows support (`blu-win`) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Move or start a session on native Windows, in a new Rex session or as a tab in an open one.

**Architecture:** One more build of the same binary, `sessionhub.exe`, joined to the server as its own machine, `blu-win`, with its own hooks, watcher, and move key. Code that needs Unix calls moves behind small per-OS files. Rex's native path already exists: on Windows `LookPath("rex")` finds `rex.exe`, so no WSL code runs.

**Tech stack:** Go 1.25, `golang.org/x/sys/windows` v0.42.0 (already in `go.sum`, becomes a direct dependency), Rex 1.1.0-preview.4, Claude Code 2.1.358.

**Spec:** [`../specs/2026-12-29-rex-windows-design.md`](../specs/2026-12-29-rex-windows-design.md)

## Global constraints

- sessionhub never starts the Rex server. If it is down, the move is refused before the source session ends.
- "An open session" means a new tab in it. `attach` from Windows is a non-goal.
- Move's safety checks and the same-Claude-version rule stay as they are.
- Behavior on Linux and macOS does not change, except in Task 1.
- No admin rights: `blu-win` runs as a normal user.
- The GitHub repository is public. No addresses, emails, tokens, or claude.ai links in code, docs, or evidence.

## Facts, checked on 2026-12-29

- `GOOS=windows go vet` stops at `internal/client/queue.go:63` (`Flock`) and `internal/move/keys.go:86` (`Stat_t`). Packages that import these are not checked yet, so more errors follow.
- Rex reports a native block's process with name, path, and `argv0`, for example `cmd.exe`. `ClaudeRuns` matches `claude` in `argv0`, so `claude.exe` matches.
- A native block gets `REX_BLOCK` and no `REX_SESSION`. The session lookup from the WSL work covers this.
- Claude's project folder for `C:\Users\me` is `C--Users-me`, which is what `projectName` returns.
- `.claude.json` names one folder both as `C:\a\b` and as `C:/a/b`, with different trust values. A transcript can hold the directory as `/c/Users/me`.
- `core.autocrlf` is `true` on the PC. Git Bash and PowerShell 5.1 are installed; `go` is not.

## Decisions

- **Line endings:** on Windows, a move in either direction is refused unless the clone has `core.autocrlf=input`, or `core.eol=lf` without `autocrlf=true`. With `false`, a file marked `text=auto` still gets CRLF. The error gives the `git clone` command to use. Converting during a move risks changing files without a sign.
- **Start at sign-in:** a value in `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`. A Task Scheduler logon trigger can need admin rights.
- **Stopping the watcher:** Windows has no `SIGTERM`, so `stopWatcher` ends the process after it checks the executable. The watcher already has to survive being killed at any point.
- **Shell:** Rex runs `claude.exe` directly, not inside PowerShell. The tab closes when Claude exits, as on the other machines.
- **Not supported on Windows, with a clear error:** `server`, `attach`, `inbox --watch`, and the pickers.

## Review focus

1. A file named `notes:v2.md` or `aux.txt` in a move to Windows: refused before anything is written. NTFS stores `a:b` as a hidden stream of `a`. (Task 3)
2. Two names that differ only in case, such as `Makefile` and `makefile`: refused, not overwritten. (Task 3)
3. A directory reported as `/c/Users/me/x`, `C:/Users/me/x`, or `c:\users\me\x`: the same directory everywhere. (Task 3)
4. A second watcher, or `install-watcher` while one runs: exactly one watcher afterward, and its PID can be read while the lock is held. (Tasks 2 and 4)
5. No console window appears when the watcher runs `git` or `rex`. (Task 4)

---

### Task 1: Fix the Rex start messages and the lost first prompt

`rexWaitForLink` reads its "before" screen after Claude is detected. If the link is already there, no new link ever appears: the start reports "link not seen", and `startNewRex` does not type the first prompt.

**Files:** Modify `internal/resume/rex.go`, `internal/resume/newsession.go`, `internal/plugin/control.go` (`startResultFor` builds the message). Test: `internal/resume/rex_test.go`, `internal/plugin/rex_test.go`.

**Interfaces:** Produces `rexWaitForLink(ctx, r ControlResult, base string, o ControlOptions) string`.

- [x] **Step 1:** Failing tests. `TestStartNewRexLinkAlreadyShown`: the fake's screen has the banner on the first read; want `URL` set and the prompt typed once. `TestStartNewRexTabMessage`: with `Place: "rex:work"`, the detail is `started in a new tab of a Rex session`, not `started in a new Rex session`.
- [x] **Step 2:** Pass `base` in. `startNewRex` passes `""`, because a new Claude has no earlier banner. `controlRex` keeps reading the screen first, because a resumed transcript can show an old link.
- [x] **Step 3:** `go test ./internal/resume ./internal/plugin` passes. Commit.

### Task 2: Build for Windows

**Files:**
- Create: `internal/filelock/filelock.go`, `filelock_unix.go`, `filelock_windows.go`, `filelock_test.go`
- Create: `internal/hooks/proc_windows.go`, `internal/plugin/proc_windows.go`, `internal/plugin/detach_unix.go`, `detach_windows.go`, `internal/move/owner_unix.go`, `owner_windows.go`, `internal/cli/term_windows.go`
- Modify: `internal/client/queue.go`, `internal/hooks/send.go`, `internal/plugin/ensure.go`, `internal/move/keys.go`, `internal/cli/attach.go`, `internal/cli/watchterm.go`, `internal/paths/paths.go`, `Makefile`, `.github/workflows/ci.yml`, `go.mod`

**Interfaces:** Produces:
- `filelock.Lock(f *os.File) error` (waits) and `filelock.TryLock(f *os.File) (held bool, err error)` (`held` means by another process)
- `detachedAttr() *syscall.SysProcAttr` and `endProcess(pid int) error` in `plugin`
- `ownedByOther(fi fs.FileInfo) bool` in `move`
- `paths.Binary()` ends in `.exe` on Windows

- [x] **Step 1:** Failing test `TestTryLock`: a second handle reports `held`; after close, not held; and **the file's content can be read while the lock is held**. A Windows lock blocks reads of the locked bytes, so lock one byte at offset `1<<62`, past the PID.
- [x] **Step 2:** Implement `filelock` with `Flock` and `LockFileEx`, and replace the three `Flock` calls.
- [x] **Step 3:** Move the rest behind per-OS files. On Windows: process path and parent come from `QueryFullProcessImageName` and a Toolhelp snapshot; `detachedAttr` uses `CREATE_NO_WINDOW`, because `DETACHED_PROCESS` gives every child its own window; `isWatcher` checks that the executable is `sessionhub.exe`; the 0600 check on `move.key` is skipped, because Go reports 0666 for every writable file and the profile folder's ACL keeps other users out.
- [x] **Step 4:** `GOOS=windows go vet ./...` is clean. Add that line to `ci.yml`, next to the macOS one.
- [x] **Step 5:** Add `make test-windows PKG=./internal/x`: build the test binary with `go test -c` for Windows, copy it to a temporary folder on the Windows side, and run it there through WSL. Run it for `filelock`, `client`, `hooks`, `paths`, and `move`. Fix failures caused by Unix-only test helpers; skip a test on Windows only with a reason.
- [x] **Step 6:** Commit.

### Task 3: Windows paths, names, and line endings

**Files:** Create `internal/winpath/winpath.go`, `winpath_test.go`. Modify `internal/store/start.go`, `internal/cli/start.go`, `internal/resume/newsession.go`, `internal/claudetrust/claudetrust.go`, `internal/hooks/hooks.go`, `internal/move/target.go`, `internal/move/git.go`, `internal/plugin/move.go`.

**Interfaces:** Produces:
- `winpath.IsAbs(p string) bool`: `C:\x` and `C:/x` are absolute, on every OS, because the Linux server checks them
- `winpath.Native(p string) string`: `/c/x`, `C:/x`, and `c:\x` become `C:\x`; other input is unchanged
- `winpath.CheckNames(names []string) error`
- `move.CheckLineEndings(ctx, root string) error`

- [x] **Step 1:** Failing table tests. `IsAbs`: true for `C:\a`, `C:/a`; false for `C:a`, `\a`, `a`, `~/a`. `Native`: the three forms above. `CheckNames` refuses `a:b`, `a?`, `aux`, `AUX.txt`, `dir./x`, `x ` (trailing space), and the pair `Makefile`, `makefile`; it accepts `.env`, `a b.txt`, and `ünï.md`.
- [x] **Step 2:** Implement, then accept Windows directories in the store and CLI start checks. `sessionhub start blu-win --dir 'C:\x'` and `--dir '~/x'` both work.
- [x] **Step 3:** On Windows, the hook normalizes `cwd` with `Native`, trust lookup accepts both spellings of a folder and trusts it if either says `true`, and `inClone` compares without case. The first write to `.claude.json` keeps the spelling that exists.
- [x] **Step 4:** On Windows, `CheckClone` calls `CheckNames` with every name in the bundle's patch and untracked files, before any write. `CheckLineEndings` runs on both ends of a move. Its error names `git clone -c core.autocrlf=input <url>`.
- [x] **Step 5:** Round-trip test on Windows: a patch and an untracked file with LF, and one with CRLF, arrive byte for byte, and `Undo` leaves the clone clean.
- [x] **Step 6:** Run the `store`, `cli`, `move`, `plugin`, `hooks`, and `claudetrust` tests on Linux and with `make test-windows`. Commit.

### Task 4: Install and run on Windows

**Files:** Create `internal/plugin/autostart_windows.go`, `autostart_other.go`. Modify `internal/plugin/watch.go`, `internal/hooks/install.go`, `internal/join/join.go`, `internal/rex/rex.go`, `Makefile`, `.goreleaser.yaml`, `docs/plugin.md`, `docs/client.md`, `docs/upgrading.md`.

**Interfaces:** Consumes `detachedAttr`, `endProcess`. Produces `sessionhub watch --detach`: starts the watcher with no window and exits.

- [x] **Step 1:** Hook commands use forward slashes on Windows, for example `C:/Users/me/.local/bin/sessionhub.exe hook stop`, which works unquoted in Git Bash and PowerShell. Test: `installJSON` keeps the Rex hooks already in the file, and `isHubCommand` finds its own entries again.
- [x] **Step 2:** `install-watcher` on Windows stops the old watcher, writes the Run value `sessionhub` with `"<binary>" watch --detach`, and starts it. `uninstall-watcher` removes both. Comment: `shortcut: a crashed watcher stays down until the next sign-in or install-watcher; add a supervisor if that happens`.
- [x] **Step 3:** `join` on Windows runs `install-watcher` in place of the herdr step.
- [x] **Step 4:** `rex.start` resolves `claude` with `LookPath` on Windows, because the Rex server's `PATH` can be older than the user's.
- [x] **Step 5:** `make install-windows`, run from WSL: rename a running `sessionhub.exe` to `sessionhub.exe.prev-<date>`, because Windows can't overwrite it, then copy the new one. Add `windows` to the release builds and correct the comment there that rules it out.
- [x] **Step 6:** Docs in the same commit.

### Task 5: Review, roll out, and check live

- [x] **Step 1:** Full suite on Linux, `TestAuthMatrix` in the background, `make test-windows` for every ported package, and `make lint`.
- [x] **Step 2:** Independent review of the branch. Fix or answer each finding.
- [x] **Step 3:** Ask Abdallah before merging, upgrading the server on `togh`, and changing the Windows profile: the hooks in `~\.claude\settings.json`, the Run value, and `sessionhub join <server> --name blu-win`. The name is required: the default is the host name, `blu`, which is taken.
- [ ] **Step 4:** Live, with throwaway sessions and a clone made for the test: move from `togh` to a new Rex session, move to a tab, move back to `togh` (also closes the open item "a completed move out of Rex"), start with a prompt, move with Rex stopped (refused, source untouched), and sign out and in again (one watcher, no window). Abdallah does the sign-out. (Open: the sign-out, and a move with Rex stopped.)
- [x] **Step 5:** Evidence in `docs/dev/evidence/rex-powershell.md`.

### Task 6: README, published on GitHub

Requested by Abdallah on 2026-12-29, as the last step.

**Files:** Modify `README.md`, `ARCHITECTURE.md`.

- [x] **Step 1:** Compare every claim in the README with the code and `sessionhub help`, not only the Windows parts. Known to be stale: "Windows isn't supported", and Rex is missing as an alternative to herdr.
- [x] **Step 2:** Cover Rex and herdr, WSL, native Windows and its limits, and `move` and `start` with `--rex`. Run each command that the README shows.
- [x] **Step 3:** Check the diff for private details, commit, and push `main` to GitHub. Open the page and check that it renders.
