# Using sessionhub

- `sessionhub ls` lists live and blocked sessions on every machine; `--all` adds
  stale and ended ones.
- `sessionhub show <id-prefix>` prints one session with its reports and events.
- `sessionhub resume <id-prefix>` focuses the session's herdr pane, restarts it in
  herdr, or prints the `ssh` command for a session on another machine. The
  herdr plugin's **resume** action opens a picker. Add `--remote-control` to
  start Claude with Remote Control on. Add `--jump` to jump the way the inbox's
  **Enter** does: a session on another machine opens in a tab on this machine's
  herdr instead of printing the `ssh` command.
- `sessionhub remote-control <id-prefix>` turns on Claude Code Remote Control for a
  running session on this machine and prints its `claude.ai/code` URL. For a
  session on another machine it asks that machine through the sessionhub, and
  prints the `ssh` command when that fails.
- The dashboard is at `https://sessionhub.example.com/`. To sign a browser in, run
  `sessionhub login --name <device>` on any joined machine, then open the printed
  link on that device or scan the QR code, and press **Sign in**. The browser
  stays signed in for 30 days after its last visit. `sessionhub login ls` lists
  signed-in browsers, and `sessionhub login rm <name>` signs one out. To let
  someone see and reply to one session only, add `--session <id>`; see
  [Share one session](cli.md#share-one-session).
  A guest can also open that session's terminal with
  `sessionhub attach <link>`; see [`sessionhub attach`](cli.md#sessionhub-attach).
  That gives the guest Claude's keyboard, including `!` shell commands, so
  it is shell access to the machine as you.
- On the dashboard, **Remote Control** turns on Claude Code Remote Control for
  a session in herdr, and **Resume with Remote Control** restarts an ended one
  with it on, in a new herdr workspace on its machine. Tap **Open in Claude**
  to continue in the Claude app.
- The dashboard's **Inbox** tab, and `sessionhub inbox` in a terminal, list the
  sessions that need you: a failed move, blocked on a prompt, waiting on you,
  or finished a turn you haven't answered in the last 12 hours. Open one from there, or dismiss or snooze it.
  Triage is shared across browsers and machines. When herdr marks a finished
  pane seen, its **Finished** item leaves on its own.
- A blocked session plays herdr's request sound with a notification on its
  machine and, after 30 seconds, sends you a Telegram message if you set
  that up (see [Turn on Telegram alerts](self-hosting.md#turn-on-telegram-alerts)).
- In herdr, the plugin's **sessionhub: inbox** action, or `sessionhub plugin open-inbox`,
  opens the inbox in a pane. **j** and **k** move, **Enter** jumps to the
  session on any machine, **d** dismisses, **s** snoozes, and **q** quits.
  A jump to another machine runs `ssh -o BatchMode=yes`, so it needs
  key-based SSH (see [Resume across machines](self-hosting.md#resume-across-machines));
  without it, it shows the resume command instead.
- Knowledge reaches the Claude sessions it applies to, at their start and with
  their prompts: global conventions in every session, and facts and decisions
  scoped to a repo, a ticket, or a machine. Claude proposes entries with
  `propose_knowledge`, and you can propose one with
  `sessionhub knowledge add --kind K --scope S "<text>"`. A proposal reaches
  no session until you approve it on the dashboard's **Knowledge** tab, which
  also lists entries to review and retire. Ask Claude to `remember` something to
  add a global convention at once. `sessionhub knowledge` lists entries and
  `sessionhub knowledge search "<query>"` searches them.
  Keep each to one line of 300 characters; global conventions hold 2,000 characters in all.
- `sessionhub send <id-prefix>... -m "<text>"` types a message into sessions,
  prefixed with who sent it, once each one's agent is idle. On the
  dashboard, **Select** the sessions and use the **Send a message** bar.
  Sessions in herdr on a machine whose watcher runs can take one, and so
  can sessions whose sessionhub mod polls.
- `sessionhub install-mod` installs the sessionhub Claude Code mod on this
  machine. In sessions started after that, an `AskUserQuestion` shows in the
  inbox with its question (answer it there: tap an option, or type under
  **Other**, then **Send answer**), the dashboard shows each session's context window
  fill, `sessionhub send` reaches sessions outside herdr, and the status line
  shows the inbox counts. In Claude Code, `/inbox` opens the inbox in a pane
  where you allow, deny, or dismiss items; see
  [The inbox pane](cli.md#the-inbox-pane-inbox). Run it once on each machine;
  `sessionhub uninstall-mod` removes it. See
  [`cli.md`](cli.md#sessionhub-install-mod).
- When a session waits on a permission prompt, the inbox row shows the tool
  and command with **Allow once** and **Deny**, and the Telegram alert names
  them; `sessionhub approve <id-prefix>` and `sessionhub deny <id-prefix> ["reason"]` do
  the same in a terminal, after they show the full request and ask you to
  confirm. The prompt still shows in the terminal, and
  whichever answer comes first wins. sessionhub never adds an "always allow" rule.
  To keep a machine out of this, add `remote_permissions = false` to
  `~/.config/sessionhub/config.toml`.
- `sessionhub schedule add "<time or cron>" -m "<prompt>"` sends a prompt
  later or on a schedule, to this session or to a new one if it is gone. See
  [`docs/cli.md`](cli.md#sessionhub-schedule).
- **New session** on the dashboard's Sessions tab, or
  `sessionhub start <machine> --dir <dir> [--trust] [-m "<first prompt>"]`,
  starts a new Claude session on any machine whose watcher runs, with Remote
  Control on, in a new herdr workspace, and gives you its **Open in Claude**
  link. The directory must be inside that machine's home directory, and
  Claude there must already trust it; if it doesn't, the start fails and
  says so. To trust that one folder as part of the start, pass `--trust` or
  tick **Trust this folder** on the dashboard. To keep a machine
  out of this, add `remote_start = false` to its
  `~/.config/sessionhub/config.toml`.
- `sessionhub move <id-prefix> tower` moves a session to `tower`: its conversation,
  its branch, and its uncommitted changes, resumed there in a new herdr
  workspace. `sessionhub move <id-prefix> cloud` hands a session in a GitHub
  repository to a new Claude Code cloud session. On the dashboard, expand
  the card and use **Move to…**. The session must be idle in herdr, the
  target needs a clean clone of the same repository under `~/Code` (or a
  `move_roots` entry in `~/.config/sessionhub/config.toml`), and both machines must
  run the same Claude Code version. The bundle is encrypted between the two
  machines; the server only relays it. Files such as `.env` stay behind, and
  the result says which. Press Ctrl+C to stop following; the move goes on,
  and the command exits with status 130 and prints the `sessionhub move --status`
  command that checks it.

## Tasks

Tasks are a daily record of the work you would name in a standup: a ticket,
an email request, a chat request. They are separate from the small steps a
session reports with `report_progress`.

- Open the dashboard's **Tasks** tab, or run `sessionhub task ls`, to see a
  day. The dashboard shows three groups, each task as one line with its
  working time; tap a line for its notes and its buttons (**Done**,
  **Start**, **Drop**, and so on):
  - **Open**: in order, ⏳ worked on in the last 15 minutes, 💬 waiting
    (its session's latest report waits on someone or something, and the
    session has not worked since), ▶️ worked on today, ○ todo, and ⏸️ still
    open with no time that day. A task leaves ⏸️ after 3 days with no
    activity; a note routed to it brings it back.
  - **💡 Ideas**, shown when there are any.
  - **Done**. On a wide screen it sits beside **Open**.

  `sessionhub task ls` lists the same tasks in sections: **Now**, **Waiting
  on**, **Done**, **Touched, not finished**, **Todo**, **Ideas**, and
  **Carried over**.

  Todo tasks carry over to each later day until you start, finish, or drop
  them. A past day is rebuilt from the task's history, and it is read-only
  on the dashboard.
- Add a task with **Add task** or `sessionhub task add "<title>"`. It starts
  as todo, or in progress with `--now`.
- Park an idea with the **Park an idea** box, `sessionhub idea "<text>"`, or
  by asking any Claude session to park it. An idea is a todo task with
  source `idea`: it waits under **Ideas** on every day until you start,
  finish, or drop it with **Move**, and the standup leaves it out.
- **Standup** on the **Tasks** tab, and `sessionhub task standup`, print the
  shown day's standup, ready to paste: **Yesterday** is the done and
  worked-on tasks of the last earlier day with work (up to 7 days back, so
  Monday covers Friday), **Today** is the open, todo, and done tasks, and
  **Blockers** is what the open tasks wait on. **Copy** puts it on the
  clipboard.
- A session proposes a task when it has a clear goal, and proposes it done
  when the goal is finished. Nothing an agent proposes reaches **Done**
  until you confirm it. The review strip on the **Tasks** tab, and
  `sessionhub task review`, list the proposals and the sessions that have
  no task. Accept, merge, or reject a proposal, and confirm or reject a done
  proposal, from either place.
- **Sessions with no task** starts collapsed on the dashboard and does not
  count toward the **Review** total. Expand it to turn a session into a
  task with **Make task**, or hide it with **Ignore**. **Ignore all** hides
  every session in the list; an ignored session does not come back.
- A task shows the sessions linked to it and the `done` items they reported
  that day.
- Agents follow the task rule in the `initialize` instructions of the MCP
  server and in the `CLAUDE.md` snippet that `sessionhub join` prints
  (`docs/CLAUDE-snippet.md`). See [`mcp.md`](mcp.md#tasks).

Every command is documented in [`cli.md`](cli.md).
