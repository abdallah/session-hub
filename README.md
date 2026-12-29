# sessionhub

One place to see and steer every Claude Code session you run, across all your
machines.

If you run several Claude Code sessions at once, on a laptop, a desktop and a
server, it gets hard to answer simple questions: which sessions are still
running, which one is stuck on a permission prompt, what did each one finish,
and how do I get back into it? sessionhub answers them from a dashboard, a
CLI, or a Telegram message.

![The sessionhub dashboard on a phone: sessions grouped by machine, and the inbox with a permission prompt to allow or deny](docs/images/dashboard.png)

## What it does

- **Registry.** Every Claude Code session on every joined machine shows up
  with its machine, directory, branch, title, and status (`live`, `blocked`,
  `stale`, `ended`).
- **Inbox.** Sessions that need you, across all machines: blocked on a
  permission prompt, waiting on an answer, or finished a turn you haven't
  read. Dismiss or snooze them, on the dashboard or with `sessionhub inbox`.
- **Remote approvals.** Allow or deny a waiting permission prompt from the
  dashboard, a phone, or `sessionhub approve`. The terminal prompt stays, and
  the first answer wins.
- **Progress reports.** An MCP server gives each session `report_progress`
  and `set_title`, so you see what it has done, what is in flight, and what
  it is waiting on without opening it.
- **Tasks.** Sessions record work with `sessionhub note "<text>"`: one note
  when they start, one starting with `done:` when they finish. sessionhub
  groups notes by ticket ref into a daily task list with working time, on the
  dashboard's **Tasks** tab or with `sessionhub task ls`.
- **Get back in.** `sessionhub resume <id>` focuses the session, restarts it,
  or prints the `ssh` command for the machine it is on. `sessionhub attach`
  mirrors a session's herdr terminal in yours. You can also turn on Claude Code
  Remote Control and continue in the Claude app.
- **Knowledge and messages.** Approve a convention, fact, or decision once and
  every session it applies to sees it. Send a message to one session or to all of them.
- **Start sessions anywhere.** Start a new session on any machine that runs
  herdr or Rex, from the dashboard or `sessionhub start`, with Remote Control
  on, and continue it from your phone.
- **Schedules.** Send a prompt at a set time or on a cron schedule. The server
  runs it, so it still arrives after the session that set it is gone. Events
  marked `#claude` in your Google calendars can send prompts too.
- **Move sessions.** Hand a session, with its branch and uncommitted changes,
  to another machine or to a Claude Code cloud session. On a machine with Rex,
  `--rex` opens it in a new Rex session, and `--rex=SESSION` in a new tab of an
  open one.
- **Claude Code mod.** Optional, with `sessionhub install-mod`: the inbox
  shows the question a blocked session asks, the dashboard shows each
  session's context window fill, `sessionhub send` reaches sessions outside
  herdr, Claude Code's status line shows the inbox counts, and `/inbox`
  opens the inbox in a pane where you allow, deny, or dismiss.
- **Alerts.** Optional Telegram messages when a session has been blocked or
  waiting on you for 30 seconds.

Every client fails open. If the server is down, writes wait in a local queue,
and Claude Code is never blocked or slowed down.

## How it fits together

```
 your machines                                  one always-on host
┌──────────────────────────────┐               ┌──────────────────────┐
│ Claude Code                  │               │ sessionhub server    │
│  ├─ hooks ──────────────┐    │   HTTPS +     │  ├─ JSON API         │
│  └─ MCP server ─────────┼────┼── machine ───▶│  ├─ SQLite           │
│ watcher (herdr or Rex) ─┘    │   token       │  ├─ dashboard        │
│ sessionhub CLI               │               │  └─ Telegram alerts  │
└──────────────────────────────┘               └──────────────────────┘
```

It is one static Go binary, `sessionhub`, that holds the server and every
client. [`ARCHITECTURE.md`](ARCHITECTURE.md) has the details.

## Requirements

- **Server: Linux or macOS.** The systemd unit and `make deploy` are Linux
  only; on a Mac, run `sessionhub server` yourself or under launchd.
- **Client machines: Linux, macOS, or Windows.** On Windows, sessionhub runs in
  WSL, natively, or both side by side. See [Windows](#windows).
- **Claude Code** (`claude` on `PATH`) on each client machine.
- **Go 1.25** to build from source, or a release binary.
- Optional: a terminal that sessionhub can drive, **[herdr](https://herdr.dev)
  0.9.3 or later** or **Rex**. Without one, the hooks and the MCP server still
  register and track every session.

| | herdr | Rex | Neither |
|---|---|---|---|
| Registry, inbox, approvals, tasks, knowledge | yes | yes | yes |
| `resume` jumps to the open session | yes | yes | no |
| Start and move sessions, Remote Control from the dashboard | yes | yes | no |
| Messages to a running session | yes | with the Claude Code mod | with the Claude Code mod |
| `attach`, sidebar summary | yes | no | no |
| Set up by | `sessionhub join` | `sessionhub install-watcher` | |

`sessionhub install-watcher` needs systemd or Windows. On a Mac with Rex, run
`sessionhub watch` yourself.

## Install

On Linux or macOS (amd64 or arm64):

```sh
curl -fsSL https://raw.githubusercontent.com/abdallah/session-hub/main/install.sh | sh
```

The script downloads the latest release, checks it against `checksums.txt`, and
installs `sessionhub` to `~/.local/bin`. Set `SESSIONHUB_VERSION=v0.1.1` to pin a
release or `SESSIONHUB_INSTALL_DIR` to install elsewhere.

You can also download a binary from the [releases page](https://github.com/abdallah/session-hub/releases)
and put it at `~/.local/bin/sessionhub`, or build it:

```sh
go install github.com/abdallah/session-hub/cmd/sessionhub@latest
mkdir -p ~/.local/bin && cp "$(go env GOPATH)/bin/sessionhub" ~/.local/bin/
```

or, from a clone, `make install`. The hooks, the MCP registration, and the
herdr plugin all call `~/.local/bin/sessionhub`, so the binary must be there.

### Windows

In WSL, install sessionhub as on Linux. It finds the Rex app on the Windows
side without more setup; run `sessionhub install-watcher` once.

Native Windows is a machine of its own, a client only. From WSL, in a clone of
this repository:

```sh
make install-windows
```

Then, in PowerShell, join it to your server under its own name:

```powershell
~\.local\bin\sessionhub.exe join <server> --name pc-win
```

A move to native Windows needs a clone that doesn't convert line endings, and
`attach`, `inbox --watch`, and the herdr plugin aren't available there.
[`docs/windows.md`](docs/windows.md) has the steps and the limits.

## Quickstart

This runs the server and one client on the same machine, which takes about
five minutes. When you want more machines, follow
[`docs/self-hosting.md`](docs/self-hosting.md).

1. Create a server config. An empty file is enough; it tells `join` that this
   machine holds the server:

   ```sh
   mkdir -p ~/.config/sessionhub
   install -m 600 /dev/null ~/.config/sessionhub/server.toml
   ```

2. Start the server in another terminal (or as a service, see
   [`docs/self-hosting.md`](docs/self-hosting.md)):

   ```sh
   sessionhub server
   ```

3. Join this machine. That creates its token, writes
   `~/.config/sessionhub/config.toml`, adds the Claude Code hooks to
   `~/.claude/settings.json` (backing it up first), and registers the MCP
   server:

   ```sh
   sessionhub join localhost --name "$(hostname -s)"
   ```

   Optionally, add the Claude Code mod as well (see
   [`docs/cli.md`](docs/cli.md#sessionhub-install-mod)):

   ```sh
   sessionhub install-mod
   ```

4. Paste the snippet that `join` prints into `~/.claude/CLAUDE.md`, so
   sessions report their progress.

5. Start `claude` in any project and send a prompt. Then:

   ```sh
   sessionhub ls        # sessions on every machine
   sessionhub inbox     # the ones that need you
   sessionhub login --name laptop-browser   # a sign-in link for the dashboard
   ```

   Open the printed link to see the dashboard at `http://127.0.0.1:8787`.

## Documentation

| Doc | Covers |
|---|---|
| [`docs/usage.md`](docs/usage.md) | Day-to-day use: the inbox, approvals, knowledge, messages, resume, moves. |
| [`docs/self-hosting.md`](docs/self-hosting.md) | Running the server for several machines: systemd, Docker, a tunnel, Telegram, joining machines, upgrades, uninstall. |
| [`docs/cli.md`](docs/cli.md) | Every `sessionhub` command. |
| [`docs/server.md`](docs/server.md) | Server config, HTTP API, dashboard, and database. |
| [`docs/hooks.md`](docs/hooks.md) | The Claude Code hooks. |
| [`docs/mcp.md`](docs/mcp.md) | The MCP server and its tools. |
| [`docs/plugin.md`](docs/plugin.md) | The herdr plugin, the watcher, and Rex. |
| [`docs/windows.md`](docs/windows.md) | Windows: WSL, native, and both together. |
| [`docs/join.md`](docs/join.md) | `sessionhub join`. |
| [`docs/client.md`](docs/client.md) | The shared client library and the offline queue. |
| [`docs/upgrading.md`](docs/upgrading.md) | Release-specific upgrade steps. |
| [`docs/migrating-from-hub.md`](docs/migrating-from-hub.md) | Moving an install from the old `hub` name. |
| [`ARCHITECTURE.md`](ARCHITECTURE.md) | How the pieces fit, for contributors. |

## Security

The server authenticates every request itself: each machine has a bearer
token, and a browser (a phone, say) signs in with a one-time link from
`sessionhub login` that sets a 30-day secure cookie. A reverse proxy or
tunnel adds TLS but no access control is delegated to it.

The server can approve tool permissions and add instructions that every
session reads. Treat its URL and the machine tokens like SSH keys. Read
[`SECURITY.md`](SECURITY.md) before you expose the server beyond localhost.

## Status

sessionhub is a personal, single-user, self-hosted tool. One person runs it
across their own machines; there are no user accounts or teams. It is used
daily, and the API and database schema may still change between releases
(see [`docs/upgrading.md`](docs/upgrading.md)).

## Contributing

See [`CONTRIBUTING.md`](CONTRIBUTING.md).

## License

[MIT](LICENSE)
