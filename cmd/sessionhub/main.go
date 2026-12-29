// Command sessionhub is the single binary for the sessionhub server and its clients.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"

	"github.com/abdallah/session-hub/internal/claudemod"
	"github.com/abdallah/session-hub/internal/cli"
	"github.com/abdallah/session-hub/internal/digest"
	"github.com/abdallah/session-hub/internal/hooks"
	"github.com/abdallah/session-hub/internal/join"
	"github.com/abdallah/session-hub/internal/mcp"
	"github.com/abdallah/session-hub/internal/modcmd"
	"github.com/abdallah/session-hub/internal/plugin"
	"github.com/abdallah/session-hub/internal/resume"
	"github.com/abdallah/session-hub/internal/server"
)

// version is set with -ldflags "-X main.version=...".
var version = "dev"

const usage = `usage: sessionhub <command> [args]

commands:
  server                        run the sessionhub server
  machine add|rm|ls             manage machines (server side)
  plugin startup|event|watch    herdr plugin entry points
  plugin open-picker            open the session picker
  plugin open-inbox             open the inbox pane
  install-plugin                install the herdr plugin
  uninstall-plugin              remove the herdr plugin
  watch                         run the watcher without herdr (a Rex machine)
  install-watcher               run the watcher in the background (systemd, or at sign-in on Windows)
  uninstall-watcher             stop the watcher and undo install-watcher
  hook <event>                  Claude Code hook handler (always exits 0)
  install-hooks                 add sessionhub hooks to Claude Code settings
  uninstall-hooks               remove sessionhub hooks
  install-mod                   install the sessionhub Claude Code mod
  uninstall-mod                 remove the sessionhub Claude Code mod
  mod <command>                 the Claude Code mod's calls (internal)
  mcp                           run the MCP server
  install-mcp                   register the MCP server with Claude Code
  uninstall-mcp                 remove the MCP registration
  ls                            list sessions
  show <id>                     show one session
  status                        show sessionhub connection status
  login --name <device>         sign a browser in to the dashboard
  login ls | rm <name|id>       list or sign out browsers
  attach [<login-url>|<id>]     mirror a session's terminal here (Ctrl-] detaches)
  share [<id>]                  a one-time link to attach to one session
  machines [--json]             each machine's addresses and sshd ports
  inbox [--json|--watch]        list the sessions that need you
  inbox dismiss|snooze <id>     dismiss or snooze an inbox item
  task add|ls|review|<verb> <id> manage tasks (accept, reject, start, done, drop, reopen, merge)
  task standup [--date D]       print the day's standup, ready to paste
  idea <text>                   park an idea; it waits under Ideas in the Tasks tab
  note <text>                   record a worklog note; sessionhub turns it into a task
  rules [ls|add <text>|rm <id>] list or edit the standing rules
  knowledge [ls|add|search]     list, propose, or search knowledge entries
  send <id>... -m <text>        send a message to sessions (or --machine M)
  approve [--yes] <id>          allow a pending permission prompt once
  deny [--yes] <id> [reason]    deny a pending permission prompt
  move <id> <machine|cloud>     move a session to another machine or the cloud
  move --status <move-id>       show a move
  move-key                      print this machine's move key fingerprint
  start <machine> [--dir D] [-m T]  start a new session with Remote Control on
  schedule add|ls|show|run|rm   send a prompt at a set time or on a cron schedule
  calendar [ls]|add|rm <email>  connect Google accounts; #claude events send prompts
  digest <id> | --all           send session digests to the sessionhub
  resume [--remote-control] <id>  resume a session on this machine
  remote-control <id>           turn on Remote Control for a running session
  join                          enroll this machine
  version                       print the version
  help                          print this help
`

type handler func(ctx context.Context, args []string) error

// routes maps a command (or "plugin open-picker" and "plugin open-inbox") to its handler. Tests
// substitute their own table.
var routes = map[string]handler{
	"server":             server.Run,
	"machine":            server.RunMachine,
	"plugin":             plugin.Run,
	"plugin open-picker": resume.RunOpenPicker,
	"plugin open-inbox":  resume.RunOpenInbox,
	"install-plugin":     plugin.RunInstall,
	"uninstall-plugin":   plugin.RunUninstall,
	"watch":              plugin.RunWatch,
	"install-watcher":    plugin.RunInstallWatcher,
	"uninstall-watcher":  plugin.RunUninstallWatcher,
	"hook":               hooks.Run,
	"install-hooks":      hooks.RunInstall,
	"uninstall-hooks":    hooks.RunUninstall,
	"install-mod":        claudemod.RunInstall,
	"uninstall-mod":      claudemod.RunUninstall,
	"mod":                modcmd.Run,
	"mcp":                mcp.Run,
	"install-mcp":        mcp.RunInstall,
	"uninstall-mcp":      mcp.RunUninstall,
	"ls":                 cli.RunLs,
	"show":               cli.RunShow,
	"status":             cli.RunStatus,
	"login":              cli.RunLogin,
	"attach":             cli.RunAttach,
	"share":              cli.RunShare,
	"machines":           cli.RunMachines,
	"inbox":              cli.RunInbox,
	"task":               cli.RunTask,
	"note":               cli.RunNote,
	"idea":               cli.RunIdea,
	"rules":              cli.RunRules,
	"knowledge":          cli.RunKnowledge,
	"send":               cli.RunSend,
	"approve":            cli.RunApprove,
	"deny":               cli.RunDeny,
	"move":               cli.RunMove,
	"move-key":           cli.RunMoveKey,
	"start":              cli.RunStart,
	"schedule":           cli.RunSchedule,
	"calendar":           cli.RunCalendar,
	"digest":             digest.Run,
	"resume":             resume.Run,
	"remote-control":     resume.RunRemoteControl,
	"join":               join.Run,
}

// notOnWindows need herdr, a Unix terminal, or a server host.
var notOnWindows = []string{"server", "machine", "attach", "install-plugin", "uninstall-plugin"}

func main() {
	os.Exit(run(context.Background(), os.Args[1:], routes, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, routes map[string]handler, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version":
		fmt.Fprintln(stdout, "sessionhub "+version)
		return 0
	}
	h, ok := routes[cmd]
	if cmd == "plugin" && len(rest) > 0 {
		if sub, found := routes["plugin "+rest[0]]; found {
			h, ok, rest = sub, true, rest[1:]
		}
	}
	if !ok {
		fmt.Fprintf(stderr, "sessionhub: unknown command %q\n\n%s", cmd, usage)
		return 2
	}
	if runtime.GOOS == "windows" && slices.Contains(notOnWindows, cmd) {
		fmt.Fprintf(stderr, "sessionhub: %s is not supported on Windows\n", cmd)
		return 1
	}
	if cmd == "hook" {
		// Hooks must never fail Claude Code: report errors and panics, exit 0.
		defer func() {
			if r := recover(); r != nil {
				fmt.Fprintf(stderr, "hook: panic: %v\n", r)
			}
		}()
		if err := h(ctx, rest); err != nil {
			fmt.Fprintln(stderr, err)
		}
		return 0
	}
	if err := h(ctx, rest); err != nil {
		var ee *cli.ExitError
		if errors.As(err, &ee) {
			return ee.Code // the command already said what it needed to
		}
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
