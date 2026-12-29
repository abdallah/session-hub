# Windows

A Windows PC can run sessionhub twice: in WSL, as a Linux machine, and
natively, as a machine of its own. Each side has its own Claude Code, clones,
and transcripts, so each needs its own name, such as `pc` and `pc-win`. Both
can use the same Rex app.

| | WSL | Native Windows |
|---|---|---|
| Binary | the Linux one | `sessionhub.exe` |
| Terminal | herdr, or Rex for Windows | Rex for Windows |
| Moves, starts, Remote Control, hooks, MCP | yes | yes |
| `server`, `machine`, `attach`, `inbox --watch`, herdr plugin | yes | no |

For how sessionhub finds a WSL session in Rex, see
[Without herdr](plugin.md#without-herdr).

## Install natively

You need Claude Code, Git for Windows, and Rex. You don't need admin rights.

1. Put `sessionhub.exe` in `%USERPROFILE%\.local\bin`. From WSL, in a clone of
   this repository, run `make install-windows`. Releases after v0.3.0 also have
   a Windows archive with `sessionhub.exe` in it.
2. In PowerShell, join the server. `--name` is required, and must differ from
   the WSL side's name: joining under a taken name replaces that machine's
   token.

   ```powershell
   ~\.local\bin\sessionhub.exe join <server> --name pc-win
   ```

   This installs the hooks, the MCP server, and the watcher. The watcher starts
   now and at each sign-in, without a window.
3. Clone each repository that you want to move sessions to, without line
   ending conversion:

   ```powershell
   git clone -c core.autocrlf=input <url> $HOME\Code\<name>
   ```

   Then run `claude` there once and accept its question about trusting the
   folder. A session moved to a folder that Claude doesn't trust waits at that
   question, although the move reports `done`.

To upgrade, repeat step 1, then run `sessionhub.exe install-watcher`. The
installer keeps the previous binary next to the new one, as
`sessionhub.exe.prev-<date>`.

To remove it, run `sessionhub.exe uninstall-watcher`, `uninstall-hooks`, and
`uninstall-mcp`.

## What a move checks on Windows

A move to or from native Windows is refused, with nothing changed, when:

- **Git converts line endings in the clone.** Git for Windows does by default,
  and a move could then change files without a word. The clone needs
  `core.autocrlf=input`.
- **Windows can't store a file name**, such as `a:b`, `aux.txt`, or a name that
  ends in a dot, or two names differ only in case. This covers committed files
  too.

A move can still lose two things on its way through Windows:

- **An uncommitted `chmod +x`**, on a tracked or an untracked file. Windows has
  no executable bit. Commit the mode change first.
- **CRLF line endings that you gave a file without committing them**, when the
  repository holds the file with LF. It comes back with LF.

## Limits

- The watcher starts at sign-in, not at boot. If it crashes, it stays down
  until the next sign-in or `sessionhub.exe install-watcher`.
- The Claude Code mod isn't tested on native Windows.
- From another machine, `sessionhub resume` prints an `ssh` command, which
  needs an SSH server on Windows.
- Claude runs in the Rex tab directly, not inside PowerShell, so the tab closes
  when Claude exits.
- If WSL can't start Windows programs, the WSL side can't reach Rex, and moves
  to Rex there fail until it recovers. The native side isn't affected.

The watcher writes to `%USERPROFILE%\.local\state\sessionhub\watcher.log`.

## Run the tests on Windows

From WSL, `make test-windows PKG="move hooks"` builds the tests of those
packages for Windows and runs them there, with an empty profile folder. The `plugin`
tests also use the registry key `HKCU\Software\sessionhub-test`. Tests
that need herdr or a shell script in place of a command skip.
