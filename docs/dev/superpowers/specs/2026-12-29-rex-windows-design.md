# Rex on Windows: WSL and PowerShell

Approved by Abdallah on 2026-12-29.

## Intent

Rex runs as a Windows app. Move a session from `togh` to the Windows PC and
choose where it lands: WSL or PowerShell, in a new Rex session or as a new tab
in one that is open.

```
sessionhub move <id> blu --rex                  # WSL, new Rex session
sessionhub move <id> blu --rex=quiet-valley     # WSL, new tab in that session
sessionhub move <id> blu-win                    # PowerShell, new Rex session
sessionhub move <id> blu-win --rex=quiet-valley # PowerShell, new tab
```

`sessionhub start` takes the same option.

## Approaches

1. **Two machines (picked).** `blu` is WSL and `blu-win` is a native Windows
   sessionhub with its own watcher. Each side already has its own Claude,
   clones, and transcripts.
2. One machine, with WSL managing Windows too. No Windows build, but every
   path, Git call, and Claude call crosses the boundary. Rejected as fragile.

## Decisions

- Without `--rex`, a machine keeps its current choice: herdr first.
- "An open session" means a new tab in it. Joining a Claude that already runs
  is a non-goal.
- sessionhub never starts the Rex server. If it is down, the move is refused
  before the source session ends.
- Move's safety checks and the same-Claude-version rule stay as they are.
- WSL ships first (this branch), then PowerShell, with its own plan.
- Terminal mirroring (`attach`) from Windows is a non-goal.

## WSL facts, checked on blu with Rex 1.1.0-preview.4

- `rex.exe` works from a detached process with no `WSL_*` variables. The
  watcher's `PATH` has no Windows directories, so `LookPath` does not find it.
- `REX_BLOCK` reaches WSL and `REX_SESSION` does not. `block call` without the
  session answers "not found", which sessionhub reads as a block that is gone.
  Every block lookup searches one session, so sessionhub asks each session for
  its blocks.
- Rex reports `wsl.exe` as the block's process. `/proc/<pid>/environ` of the
  Claude process in WSL has `REX_BLOCK`.
- `wsl.exe -d <distro> --cd <dir> -e env PATH=<watcher's> <shell> -lc '<command>'`
  works, also with a space in the directory. Quotes inside the command do not
  survive. An interactive shell is unreliable: on `blu`, `.zshrc` stops partway
  there and leaves `PATH` without Homebrew.

## Builder's calls

- A machine reports `rex` only while its Rex server answers. This also applies
  to `togh`, where sessionhub used to start the server on demand. The report is
  up to 60 seconds old; if Rex stops in between, the move fails on the target
  and the source restarts the session, as for any failed move.
- A label that matches no Rex session fails on the target, and the source
  restarts the session.
- The CLI refuses `--rex` when the server does not list `rex` for the machine.
  An older server ignores the option and would use herdr.
