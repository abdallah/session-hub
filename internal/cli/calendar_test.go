package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/abdallah/session-hub/internal/api"
	"github.com/abdallah/session-hub/internal/client"
)

type fakeCalendars struct {
	list  []api.Calendar
	added []api.CalendarIn
	rm    []string
}

func (f *fakeCalendars) ConnectCalendar(_ context.Context, in api.CalendarIn) (api.CalendarLink, error) {
	f.added = append(f.added, in)
	return api.CalendarLink{URL: "https://accounts.google.com/x?state=s", ExpiresAt: time.Now()}, nil
}
func (f *fakeCalendars) ListCalendars(context.Context) ([]api.Calendar, error) { return f.list, nil }
func (f *fakeCalendars) DeleteCalendar(_ context.Context, email string) error {
	f.rm = append(f.rm, email)
	return nil
}

func TestCalendar(t *testing.T) {
	f := &fakeCalendars{}
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		e := &env{cfg: client.Config{Machine: "tower"}, calendars: f, out: &out, getwd: func() (string, error) { return "/home/me/app", nil }}
		err := e.calendar(context.Background(), args)
		return out.String(), err
	}
	if out, err := run(); err != nil || !strings.Contains(out, "no Google accounts") {
		t.Errorf("empty: %q %v", out, err)
	}
	out, err := run("add")
	if err != nil || !strings.Contains(out, "https://accounts.google.com/x?state=s\n") || f.added[0] != (api.CalendarIn{Machine: "tower", Dir: "/home/me/app"}) {
		t.Errorf("add: %q %v %+v", out, err, f.added)
	}
	if _, err := run("add", "--machine", "blu", "--dir", "~/work"); err != nil || f.added[1] != (api.CalendarIn{Machine: "blu", Dir: "~/work"}) {
		t.Errorf("add elsewhere: %v %+v", err, f.added)
	}
	for _, args := range [][]string{{"add", "--machine", "blu"}, {"add", "x"}, {"rm"}, {"nope"}} {
		if _, err := run(args...); err == nil {
			t.Errorf("%q was accepted", args)
		}
	}
	if _, err := run("rm", "me@work.test"); err != nil || len(f.rm) != 1 {
		t.Errorf("rm: %v %v", err, f.rm)
	}
	at := time.Date(2026, 12, 23, 7, 0, 0, 0, time.UTC)
	f.list = []api.Calendar{{Email: "me@work.test", Machine: "tower", Dir: "/d", SyncedAt: &at, Upcoming: 2, Skipped: "\"a\": one; \"b\": two"},
		{Email: "me@home.test", Machine: "blu", Dir: "/h", Error: "denied\x1b[31m", Claude: true}}
	out, _ = run("ls")
	for _, want := range []string{"me@work.test  2 waiting, read Wed 23 Dec 2026 07:00 UTC, sessions on tower in /d", "skipped \"b\": two", "never read", "Claude calendar: on", "Claude calendar: off", "error: denied"} {
		if !strings.Contains(out, want) {
			t.Errorf("ls lacks %q: %s", want, out)
		}
	}
	if strings.Contains(out, "\x1b") {
		t.Error("ls printed an escape")
	}
}
