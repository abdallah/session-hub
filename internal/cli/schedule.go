package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/abdallah/session-hub/internal/api"
	"github.com/abdallah/session-hub/internal/client"
)

// scheduleAPI is the part of *client.Client that sessionhub schedule uses.
type scheduleAPI interface {
	AddSchedule(ctx context.Context, in api.ScheduleIn) (api.Schedule, error)
	ListSchedules(ctx context.Context) ([]api.Schedule, error)
	DeleteSchedule(ctx context.Context, id string) error
	RunSchedule(ctx context.Context, id string) (api.Schedule, error)
}

var _ scheduleAPI = (*client.Client)(nil)

const scheduleUsage = `usage:
  sessionhub schedule [ls] [--all]
  sessionhub schedule add "<when>" -m "<prompt>" [--title T] [--tz ZONE]
      [--session ID[,ID...] | --new] [--machine M] [--dir D]
  sessionhub schedule show|run|rm <id>

<when> is a time ("2026-12-23 08:23") or a cron expression ("0 9 * * 1-5"),
in --tz, which is UTC by default.`

// RunSchedule implements `sessionhub schedule`.
func RunSchedule(ctx context.Context, args []string) error {
	return runWith(ctx, args, (*env).schedule)
}

func (e *env) schedule(ctx context.Context, args []string) error {
	cmd := "ls"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	switch {
	case cmd == "ls" && (len(args) == 0 || len(args) == 1 && args[0] == "--all"):
		return e.scheduleLs(ctx, len(args) == 1)
	case cmd == "add":
		return e.scheduleAdd(ctx, args)
	case (cmd == "show" || cmd == "run" || cmd == "rm") && len(args) == 1:
		return e.scheduleOne(ctx, cmd, args[0])
	}
	return errors.New(scheduleUsage)
}

// scheduleTimes are the one-time formats. A time without an offset is in --tz.
var scheduleTimes = []string{time.RFC3339, "2006-01-02T15:04Z07:00", "2006-01-02 15:04Z07:00",
	"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02T15:04:05"}

func (e *env) scheduleAdd(ctx context.Context, args []string) error {
	fail := func(err error) error { return fmt.Errorf("schedule add: %w\n%s", err, scheduleUsage) }
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return fail(errors.New("the first argument is when to run"))
	}
	when := strings.TrimSpace(args[0])
	fs := flag.NewFlagSet("schedule add", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	prompt := fs.String("m", "", "prompt")
	title := fs.String("title", "", "title")
	tz := fs.String("tz", "UTC", "time zone")
	session := fs.String("session", "", "sessions to send to, the first running one wins")
	fresh := fs.Bool("new", false, "always start a new session")
	machine := fs.String("machine", "", "machine for a new session")
	dir := fs.String("dir", "", "directory for a new session")
	if err := fs.Parse(args[1:]); err != nil {
		return fail(err)
	}
	switch {
	case fs.NArg() > 0:
		return fail(fmt.Errorf("unexpected argument %q; quote <when> and the prompt", clean(fs.Arg(0), 0)))
	case strings.TrimSpace(*prompt) == "":
		return fail(errors.New("-m needs a prompt"))
	case *fresh && *session != "":
		return fail(errors.New("use --session or --new, not both"))
	}
	in := api.ScheduleIn{Title: *title, Prompt: *prompt, TZ: *tz, Machine: *machine, Dir: *dir}
	loc, err := time.LoadLocation(*tz)
	if err != nil || *tz == "Local" {
		return fail(fmt.Errorf("--tz %q: want an IANA name such as Europe/Athens", clean(*tz, 0)))
	}
	if len(strings.Fields(when)) == 5 {
		in.Cron = when
	} else {
		for _, layout := range scheduleTimes {
			if t, err := time.ParseInLocation(layout, when, loc); err == nil {
				in.At = &t
				break
			}
		}
		if in.At == nil {
			return fail(fmt.Errorf("%q is neither a time like \"2026-12-23 08:23\" nor a five-field cron expression", clean(when, 0)))
		}
	}
	if sid := e.getenv("CLAUDE_CODE_SESSION_ID"); sessionIDRE.MatchString(sid) {
		in.FromSession = sid
	}
	switch {
	case *session != "":
		in.SessionIDs = strings.Split(*session, ",")
	case !*fresh && in.FromSession != "":
		in.SessionIDs = []string{in.FromSession}
	}
	if len(in.SessionIDs) == 0 {
		if in.Machine == "" {
			in.Machine = e.cfg.Machine
		}
		if in.Dir == "" {
			if in.Machine != e.cfg.Machine {
				return fail(errors.New("--machine needs --dir"))
			}
			if in.Dir, err = e.getwd(); err != nil {
				return fail(err)
			}
		}
	} else if in.Machine != "" && in.Dir == "" {
		return fail(errors.New("--machine needs --dir"))
	}
	x, err := e.schedules.AddSchedule(ctx, in)
	if err != nil {
		return fmt.Errorf("schedule add: %s", errText(err))
	}
	fmt.Fprintf(e.out, "%s  next run %s\n", scheduleShortID(x.ID), scheduleTime(x.NextRun, x.TZ))
	fmt.Fprintf(e.out, "goes to %s\n", scheduleTarget(x))
	return nil
}

func (e *env) scheduleLs(ctx context.Context, all bool) error {
	list, err := e.schedules.ListSchedules(ctx)
	if err != nil {
		return fmt.Errorf("schedule: %s", errText(err))
	}
	shown := 0
	for _, x := range list {
		if x.State == api.ScheduleDone && !all {
			continue
		}
		shown++
		when := "next " + scheduleTime(x.NextRun, x.TZ)
		switch {
		case x.RunDue != nil:
			when = "running, due " + scheduleTime(x.RunDue, x.TZ)
		case x.NextRun == nil:
			when = x.State + " " + scheduleTime(x.LastRunAt, x.TZ)
		}
		if x.Cron != "" {
			when += "  (" + clean(x.Cron, 0) + ")"
		}
		fmt.Fprintf(e.out, "%s  %s  %s\n", scheduleShortID(x.ID), when, clean(x.Title, 0))
		if x.Detail != "" && (x.RunDue != nil || !x.LastOK) {
			fmt.Fprintf(e.out, "    %s\n", clean(x.Detail, 0))
		}
	}
	if shown == 0 {
		fmt.Fprintln(e.out, "no schedules")
	}
	return nil
}

// scheduleOne runs cmd on the one schedule whose ID starts with prefix.
func (e *env) scheduleOne(ctx context.Context, cmd, prefix string) error {
	list, err := e.schedules.ListSchedules(ctx)
	if err != nil {
		return fmt.Errorf("schedule %s: %s", cmd, errText(err))
	}
	var found []api.Schedule
	for _, x := range list {
		if strings.HasPrefix(x.ID, prefix) || strings.HasPrefix(x.ID, "sch_"+prefix) {
			found = append(found, x)
		}
	}
	if len(found) != 1 {
		return fmt.Errorf("schedule %s: %q matches %d schedules, want 1; see sessionhub schedule ls --all", cmd, clean(prefix, 0), len(found))
	}
	x := found[0]
	switch cmd {
	case "rm":
		if err := e.schedules.DeleteSchedule(ctx, x.ID); err != nil {
			return fmt.Errorf("schedule rm: %s", errText(err))
		}
		fmt.Fprintf(e.out, "removed %s  %s\n", scheduleShortID(x.ID), clean(x.Title, 0))
		return nil
	case "run":
		if _, err := e.schedules.RunSchedule(ctx, x.ID); err != nil {
			return fmt.Errorf("schedule run: %s", errText(err))
		}
		fmt.Fprintf(e.out, "%s runs within 15 seconds\n", scheduleShortID(x.ID))
		return nil
	}
	last := "never"
	if x.LastRunAt != nil {
		last = scheduleTime(x.LastRunAt, x.TZ)
	}
	fmt.Fprintf(e.out, "id:       %s\ntitle:    %s\nstate:    %s\n", clean(x.ID, 0), clean(x.Title, 0), clean(x.State, 0))
	if x.Cron != "" {
		fmt.Fprintf(e.out, "cron:     %s (%s)\n", clean(x.Cron, 0), clean(x.TZ, 0))
	}
	fmt.Fprintf(e.out, "next run: %s\nlast run: %s\ndetail:   %s\ngoes to:  %s\nset by:   %s\n\n",
		scheduleTime(x.NextRun, x.TZ), last, orDash(clean(x.Detail, 0)), scheduleTarget(x), clean(x.CreatedBy, 0))
	for _, line := range strings.Split(x.Prompt, "\n") {
		fmt.Fprintln(e.out, clean(line, 0))
	}
	return nil
}

// scheduleShortID is enough of the ID to name a schedule: sch_ and 8 more.
func scheduleShortID(id string) string { return clean(id[:min(12, len(id))], 0) }

// scheduleTime prints t in zone tz, and in UTC too when that differs.
func scheduleTime(t *time.Time, tz string) string {
	if t == nil {
		return "-"
	}
	const layout = "Mon 2 Jan 2006 15:04"
	utc := t.UTC().Format(layout) + " UTC"
	loc, err := time.LoadLocation(tz)
	if err != nil || tz == "UTC" {
		return utc
	}
	return t.In(loc).Format(layout) + " " + clean(tz, 0) + " (" + utc + ")"
}

func scheduleTarget(x api.Schedule) string {
	start := "a new session on " + clean(x.Machine, 0) + " in " + clean(x.Dir, 0)
	if len(x.SessionIDs) == 0 {
		return start
	}
	ids := make([]string, len(x.SessionIDs))
	for i, id := range x.SessionIDs {
		ids[i] = shortID(id)
	}
	return "session " + strings.Join(ids, ", then ") + ", else " + start
}
