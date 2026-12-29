# Upgrade notes

The general upgrade steps and how to roll back are in
[`self-hosting.md`](self-hosting.md#upgrade). This page lists the releases
that need more than that. Newest first.

## Upgrade to native Windows support

Deploy the server first: an older one refuses `sessionhub start` with a Windows
directory. The database doesn't change. To add a Windows PC, see
[windows.md](windows.md).

## Upgrade to Rex in WSL

This release moves the database to schema version 28, which adds `place` to
`moves` and `start_requests`. Back up the database, deploy the server, then on
every machine run `make install` and `sessionhub install-plugin`. An older
watcher on Linux ignores `--rex`, so restart the target's watcher before you
use it. To roll back, restore the database backup and the previous binaries.

sessionhub no longer starts a Rex server. A machine counts as having Rex only
while its Rex server answers.

## Upgrade to Inbox answers

This release moves the database to schema version 19, which adds
`permission_requests.answers`. Deploy the server, then run `make install` on
every machine so the permission hook returns the answers. Back up the
database before the deploy; restoring it is the only rollback.

## Upgrade to snapshots

This release moves the database to schema version 18 and the move bundle to
format 3. Deploy the server first, then run `make install` and
`sessionhub install-plugin` on every machine: an older target refuses a
format 3 bundle. Back up the database before the deploy; restoring it is the
only rollback. Snapshots need `machine` set in each machine's client config.

## Upgrade to knowledge

This release replaces standing rules with knowledge entries and moves the
database to schema version 17. Deploy the server first; it upgrades the
database on its first start and copies each rule to an active global
convention. The migration is one way: to roll back, restore the pre-deploy
backup, because the version 16 binary refuses a version 17 database.

1. Back up the database, then deploy the server.
2. On every machine, run `make install` and `sessionhub install-plugin`
   together. A watcher from before this release drops queued knowledge
   proposals as an unknown op. The new watcher and `sessionhub hook
   refresh-instructions` write `knowledge.json`. Until then the hook keeps
   using `instructions.json`, and an old watcher keeps reading
   `/v1/instructions`, which returns the active global conventions.
3. Running sessions get repo entries, and ticket entries from the branch name,
   only after their next `SessionStart`: a resume, `/clear`, a compaction, or
   a new session.
4. Update your `CLAUDE.md` from `docs/CLAUDE-snippet.md` so agents propose and
   search knowledge.

## Upgrade to tasks

This release adds tasks and moves the database to schema version 13. Deploy
the server first; it upgrades the database on its first start. If any
version 13 binary has already opened the database, the old server refuses
to start, so deploy the new server before its next restart.

Old clients keep working against the new server; they don't use the task
routes. A new client against an old server gets `404` from
`sessionhub task`. The MCP task tools queue the call on that `404`, and the
next drain drops it with a log line, so the task is lost. Install the new binary on every machine; Claude Code sessions
started after that get the task tools, and running ones don't.

To roll back, stop the server, restore the database backup as described in
[self-hosting.md](self-hosting.md#upgrade), install the previous binary
everywhere, and start the server. The version 12 binary refuses a version 13
database.

## Upgrade to the Claude Code mod

This release adds the sessionhub Claude Code mod and moves the database to
schema version 12. Deploy the server first; it upgrades the database on its
first start. A new client against an old server finds no targets for
`sessionhub send --machine`, because the old server doesn't send
`messageable`.

Then, on every machine where you want the mod, install the new binary and
run:

```sh
sessionhub install-plugin
sessionhub install-mod
```

`sessionhub install-mod` writes the mod to
`~/.local/share/sessionhub/claude-mod/` and adds that directory to
`env.CLAUDE_CODE_PLUGIN_DIRS` in `~/.claude/settings.json`, after a backup.
Sessions started after that load the mod; running ones don't. From now on,
`make deploy` reruns `sessionhub install-mod` on the server host when the mod
is installed there; on other machines, rerun it after each upgrade.

To roll back, run `sessionhub uninstall-mod` with the new binary on every
machine that has the mod. Then stop the server, restore the database backup
as described in [self-hosting.md](self-hosting.md#upgrade), install the
previous binary everywhere, and start the server. The version 11 binary
refuses a version 12 database.

## Upgrade to start trust checks

This release moves the database to schema version 11. Deploy the server
first, then install the new binary on every machine and run
`sessionhub install-plugin` to restart the watcher. Until a machine's
watcher runs the new binary, it ignores `--trust` and starts Claude in an
untrusted folder as before, where Claude stops at its trust prompt.

To roll back, stop the server, restore the database backup as described in
[self-hosting.md](self-hosting.md#upgrade), install the previous binary
everywhere, and start the server. The version 10 binary refuses a version 11
database.

## Upgrade to new sessions

This release moves the database to schema version 10. Deploy the server
first (it upgrades the database on its first start), then install the new
binary on every machine and run `sessionhub install-plugin`, so the watcher
can take start requests. A watcher on an older binary fails them at once
with "unknown action start".

To roll back, stop the server, restore the database backup as described in
[self-hosting.md](self-hosting.md#upgrade), install the previous binary
everywhere, and start the server. The version 9 binary refuses a version 10
database.

## Upgrade to moves

This release moves the database to schema version 9. Deploy with
`make deploy`, which backs up the database first and reinstalls the plugin
on `tower`; the first start upgrades the database. Then, on every other
machine, run `make install` and `sessionhub install-plugin`. The new watcher creates
`~/.config/sessionhub/move.key` and registers its public key within a minute. It
registers the key again every hour, so a database restored from a backup
learns it back.

Check the keys out of band: `sessionhub machine ls` on `tower` shows each machine's
`MOVE_KEY`, and `sessionhub move-key` on each machine prints its own. They must
match.

To roll back, stop the server, restore the database backup as described
in [self-hosting.md](self-hosting.md#upgrade), install the previous binary on `tower`, and start the server; then
install the previous binary on every machine and run `sessionhub install-plugin`.
The version 8 binary refuses a version 9 database, so restoring the backup
is the only way back. `move.key` can stay; the old binary ignores it.

## Upgrade to session actions

This release moves the database to schema version 8 and adds hook entries.
Deploy with `make deploy`, which backs up the database first and reinstalls
the plugin on `tower`; the first start upgrades the database. Then, on every
machine, `tower` included:

1. Run `make install` (not needed on `tower` after `make deploy`), then
   `sessionhub install-plugin`, so the new watcher delivers messages and copies the
   rules.
2. Run `sessionhub install-hooks`. It adds the `context` entry to `SessionStart`
   and `UserPromptSubmit` and a new `PermissionRequest` entry with a
   660-second timeout. Sessions that were running pick up the new hooks only
   after a restart.

To roll back, stop the server, restore the database backup as described
in [self-hosting.md](self-hosting.md#upgrade), install the previous binary on `tower`, and start the server. The
version 7 binary refuses a version 8 database, so restoring the backup is the
only way back. On every machine, first run `sessionhub uninstall-hooks` with the
new binary (the older `install-hooks` on its own does not remove the
`PermissionRequest` and `context` entries), then install the previous
binary and run `sessionhub install-plugin` and `sessionhub install-hooks`.

## Upgrade to inbox alerts

This release moves the database to schema version 7. Deploy with
`make deploy`, which backs up the database first and reinstalls the plugin on
`tower`; the first start upgrades the database. On each other machine, run
`make install`, then `sessionhub install-plugin`: the plugin manifest gains the
`inbox` pane and action, and the new watcher writes the sidebar count. Then
turn on Telegram alerts and add the `$inbox` sidebar row if you want them.

To roll back, stop the server, restore the database backup as described
in [self-hosting.md](self-hosting.md#upgrade), install the previous binary on `tower`, and start the server. The
version 6 binary refuses a version 7 database, so restoring the backup is the
only way back. On the other machines, install the previous binary and run
`sessionhub install-plugin` again.

## Upgrade to the inbox

This release moves the database to schema version 6. Deploy with
`make deploy`, which backs up the database first; the first start upgrades
it. Run `make install` on the other machines to get `sessionhub inbox`. Sessions
that were already idle enter the inbox only after their next turn.

To roll back, stop the server, restore the database backup as described
in [self-hosting.md](self-hosting.md#upgrade), install the previous binary on `tower`, and start the server.

## Upgrade to web sign-in

This release replaces the dashboard's read token with sign-in links. The
database moves to schema version 5. Clients (hooks, the herdr watcher, MCP)
are unchanged: they use machine tokens.

1. Deploy with `make deploy`, which backs up the database first. The first
   start upgrades it to version 5.
2. Keep the `read_token` line in `tower:~/.config/sessionhub/server.toml` until the
   upgrade is confirmed. The new server ignores it and logs one warning; the
   previous binary needs it if you roll back.
3. Sign in each device. On `tower`, or on a machine where you ran `make install`
   with the new version (`make deploy` updates only the server host):

   ```sh
   sessionhub login --name windows
   sessionhub login --name phone
   ```

   Open each link on its device, or scan the QR code with the phone, and
   press **Sign in**.
4. Delete the `read_token` line, then restart the server:
   `systemctl --user restart sessionhub`.

To roll back, stop the server (`systemctl --user stop sessionhub`), restore the
database backup and the previous binary as described above, put `read_token`
back if you deleted it, and start the server. Browsers sign in with
`?token=` again.
