# Evidence: Rex on native Windows

2026-12-29. A PC with WSL (`blu`) and native Windows (`blu-win`), and a Linux
server (`togh`). Claude Code 2.1.358, Git for Windows 2.55.

## Tests

- Linux: every package passes except `internal/claudemod`
  (`TestInstalledModValidates`), which fails on the commit before this work too.
- `TestAuthMatrix` passes.
- Windows, `make test-windows`: no failure in `cli`, `client`, `claudetrust`,
  `digest`, `filelock`, `hooks`, `join`, `mcp`, `move`, `netinfo`, `paths`,
  `plugin`, `resume`, `rex`, `store`, `winpath`, `winproc`. Tests that need
  herdr, a shell script, or a symbolic link skip.
- An independent review found one critical and five important problems. All are
  fixed except the lost executable bit, which `docs/windows.md` documents.

## Live

With a throwaway repository, one session, and its clones:

| Check | Result |
|---|---|
| `join togh --name blu-win` | Rex's own hooks kept, health check passed |
| Move `togh` to `blu-win`, new Rex session | Done in 11 s. Same conversation; the tracked and the untracked change arrived byte for byte |
| Move back to a clone with changes | Refused; the session restarted in Rex on Windows |
| Move back to a clean clone | Done, with an edit made on Windows. The Rex session ended |
| `start blu-win --rex -m ...` | Prompt answered and link returned, in 6 s |
| Move into a clone that another session uses | Refused; the session restarted on `togh` |
| Move into a tab, `--rex=SESSION` | Done |
| Upgrade while the watcher runs | Old watcher stopped, one new one runs |
| The sign-in command while a watcher runs | No second watcher |

Found live and fixed:

- The server refused Windows adapter names such as `Local Area Connection* 2`,
  so the machine reported no address.
- After Claude's own `/exit`, the Rex session that sessionhub created stayed,
  empty. This was so in WSL too.

Not tested: a sign-out and sign-in, a move while the Rex server is down (only
in tests with a fake Rex), a profile path with a space, and Rex on a Mac.

A move doesn't check whether Claude trusts the target folder, on any system: the
moved session waits at that question.
