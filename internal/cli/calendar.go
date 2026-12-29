package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/abdallah/session-hub/internal/api"
	"github.com/abdallah/session-hub/internal/client"
)

// calendarAPI is the part of *client.Client that sessionhub calendar uses.
type calendarAPI interface {
	ConnectCalendar(ctx context.Context, in api.CalendarIn) (api.CalendarLink, error)
	ListCalendars(ctx context.Context) ([]api.Calendar, error)
	DeleteCalendar(ctx context.Context, email string) error
}

var _ calendarAPI = (*client.Client)(nil)

const calendarUsage = `usage:
  sessionhub calendar [ls]
  sessionhub calendar add [--machine M] [--dir D]
  sessionhub calendar rm <email>`

// RunCalendar implements `sessionhub calendar`.
func RunCalendar(ctx context.Context, args []string) error {
	return runWith(ctx, args, (*env).calendar)
}

func (e *env) calendar(ctx context.Context, args []string) error {
	switch {
	case len(args) == 0 || len(args) == 1 && args[0] == "ls":
		return e.calendarLs(ctx)
	case args[0] == "add":
		return e.calendarAdd(ctx, args[1:])
	case args[0] == "rm" && len(args) == 2:
		if err := e.calendars.DeleteCalendar(ctx, args[1]); err != nil {
			return fmt.Errorf("calendar rm: %s", errText(err))
		}
		fmt.Fprintf(e.out, "disconnected %s\n", clean(args[1], 0))
		return nil
	}
	return errors.New(calendarUsage)
}

func (e *env) calendarAdd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("calendar add", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	machine := fs.String("machine", e.cfg.Machine, "machine where sessions start")
	dir := fs.String("dir", "", "directory where sessions start")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return errors.New(calendarUsage)
	}
	if *dir == "" {
		if *machine != e.cfg.Machine {
			return errors.New("calendar add: --machine needs --dir")
		}
		wd, err := e.getwd()
		if err != nil {
			return err
		}
		*dir = wd
	}
	link, err := e.calendars.ConnectCalendar(ctx, api.CalendarIn{Machine: *machine, Dir: *dir})
	if err != nil {
		return fmt.Errorf("calendar add: %s", errText(err))
	}
	fmt.Fprintf(e.out, "Open this link in a browser and pick the Google account. It works once, until %s.\n\n%s\n\n",
		link.ExpiresAt.Local().Format("15:04 MST"), clean(link.URL, 0))
	fmt.Fprintf(e.out, "Its #claude events start sessions on %s in %s.\n", clean(*machine, 0), clean(*dir, 0))
	return nil
}

func (e *env) calendarLs(ctx context.Context) error {
	list, err := e.calendars.ListCalendars(ctx)
	if err != nil {
		return fmt.Errorf("calendar: %s", errText(err))
	}
	if len(list) == 0 {
		fmt.Fprintln(e.out, "no Google accounts; connect one with sessionhub calendar add")
		return nil
	}
	for _, c := range list {
		read := "never read"
		if c.SyncedAt != nil {
			read = "read " + scheduleTime(c.SyncedAt, "UTC")
		}
		fmt.Fprintf(e.out, "%s  %d waiting, %s, sessions on %s in %s\n", clean(c.Email, 0), c.Upcoming, read, clean(c.Machine, 0), clean(c.Dir, 0))
		if c.Claude {
			fmt.Fprintln(e.out, "    Claude calendar: on")
		} else {
			fmt.Fprintln(e.out, "    Claude calendar: off; run sessionhub calendar add for this account to get one")
		}
		if c.Error != "" {
			fmt.Fprintf(e.out, "    error: %s\n", clean(c.Error, 0))
		}
		for _, s := range strings.Split(c.Skipped, "; ") {
			if s != "" {
				fmt.Fprintf(e.out, "    skipped %s\n", clean(s, 0))
			}
		}
	}
	return nil
}
