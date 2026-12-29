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

type fakeSchedules struct {
	list  []api.Schedule
	added []api.ScheduleIn
	calls []string
}

func (f *fakeSchedules) AddSchedule(_ context.Context, in api.ScheduleIn) (api.Schedule, error) {
	f.added = append(f.added, in)
	next := time.Date(2026, 12, 23, 7, 0, 0, 0, time.UTC)
	return api.Schedule{ID: "sch_AAAAAAAAAAAAAAAAAAAAAA", NextRun: &next, TZ: in.TZ, SessionIDs: in.SessionIDs, Machine: "tower", Dir: "/d"}, nil
}
func (f *fakeSchedules) ListSchedules(context.Context) ([]api.Schedule, error) { return f.list, nil }
func (f *fakeSchedules) DeleteSchedule(_ context.Context, id string) error {
	f.calls = append(f.calls, "rm "+id)
	return nil
}
func (f *fakeSchedules) RunSchedule(_ context.Context, id string) (api.Schedule, error) {
	f.calls = append(f.calls, "run "+id)
	return api.Schedule{}, nil
}

func runSchedule(f *fakeSchedules, session string, args ...string) (string, error) {
	var out bytes.Buffer
	e := &env{cfg: client.Config{Machine: "tower"}, schedules: f, out: &out,
		getenv: func(k string) string {
			if k == "CLAUDE_CODE_SESSION_ID" {
				return session
			}
			return ""
		},
		getwd: func() (string, error) { return "/home/me/app", nil }}
	err := e.schedule(context.Background(), args)
	return out.String(), err
}

func TestScheduleAdd(t *testing.T) {
	f := &fakeSchedules{}
	// From a session: it is the target, and the server fills in the rest.
	out, err := runSchedule(f, "sess-a", "add", "0 9 * * 1-5", "-m", "check", "--tz", "Europe/Athens")
	if err != nil {
		t.Fatal(err)
	}
	if in := f.added[0]; in.Cron != "0 9 * * 1-5" || in.At != nil || in.TZ != "Europe/Athens" || in.Machine != "" ||
		in.FromSession != "sess-a" || len(in.SessionIDs) != 1 || in.SessionIDs[0] != "sess-a" {
		t.Errorf("cron: %+v", in)
	}
	if !strings.Contains(out, "09:00 Europe/Athens (Wed 23 Dec 2026 07:00 UTC)") {
		t.Errorf("output %q", out)
	}
	// From a shell: a new session, here.
	want := time.Date(2026, 12, 23, 8, 23, 0, 0, time.UTC)
	for _, when := range []string{"2026-12-23 08:23", "2026-12-23T08:23Z", "2026-12-23T10:23+02:00", "2026-12-23T08:23:00Z"} {
		f.added = nil
		if _, err := runSchedule(f, "", "add", when, "-m", "check"); err != nil {
			t.Fatal(err)
		}
		if in := f.added[0]; in.At == nil || !in.At.Equal(want) || in.Machine != "tower" || in.Dir != "/home/me/app" || len(in.SessionIDs) != 0 {
			t.Errorf("%s: %+v", when, in)
		}
	}
	f.added = nil
	if _, err := runSchedule(f, "sess-a", "add", "2026-12-23 10:23", "--tz", "Europe/Athens", "--new", "-m", "check"); err != nil {
		t.Fatal(err)
	}
	if in := f.added[0]; !in.At.Equal(want) || len(in.SessionIDs) != 0 || in.Machine != "tower" {
		t.Errorf("--new: %+v", in)
	}

	f.added = nil
	for _, args := range [][]string{{"add"}, {"add", "-m", "x"}, {"add", "tomorrow", "-m", "x"}, {"add", "0 9 * * *"},
		{"add", "0", "9", "*", "*", "*", "-m", "x"}, {"add", "0 9 * * *", "-m", "x", "--tz", "Mars/Base"},
		{"add", "0 9 * * *", "-m", "x", "--new", "--session", "a"}, {"add", "0 9 * * *", "-m", "x", "--machine", "mac"},
		{"nope"}, {"rm"}} {
		if _, err := runSchedule(f, "", args...); err == nil {
			t.Errorf("%q was accepted", args)
		}
	}
	if len(f.added) != 0 {
		t.Errorf("refused commands added %+v", f.added)
	}
}

func TestScheduleLsAndOne(t *testing.T) {
	next := time.Date(2026, 12, 23, 7, 0, 0, 0, time.UTC)
	f := &fakeSchedules{list: []api.Schedule{
		{ID: "sch_AAAAAAAAAAAAAAAAAAAAAA", Title: "daily\x1b[31m", Cron: "0 7 * * *", TZ: "UTC", State: api.ScheduleActive, NextRun: &next,
			Detail: "starting failed", Prompt: "line one\nline two"},
		{ID: "sch_ABBBBBBBBBBBBBBBBBBBBB", Title: "old", TZ: "UTC", State: api.ScheduleDone, LastOK: true, LastRunAt: &next},
	}}
	out, err := runSchedule(f, "")
	if err != nil || !strings.Contains(out, "sch_AAAAAAAA  next Wed 23 Dec 2026 07:00 UTC  (0 7 * * *)  daily") ||
		!strings.Contains(out, "starting failed") || strings.Contains(out, "old") || strings.Contains(out, "\x1b") {
		t.Errorf("ls: %q %v", out, err)
	}
	if out, _ := runSchedule(f, "", "ls", "--all"); !strings.Contains(out, "done Wed 23 Dec 2026 07:00 UTC  old") {
		t.Errorf("ls --all: %q", out)
	}
	if out, _ := runSchedule(f, "", "show", "sch_AA"); !strings.Contains(out, "line one\nline two\n") {
		t.Errorf("show: %q", out)
	}
	for _, p := range []string{"sch_A", "zzz"} { // two matches, none
		if _, err := runSchedule(f, "", "rm", p); err == nil {
			t.Errorf("rm %s was accepted", p)
		}
	}
	runSchedule(f, "", "run", "AA")
	runSchedule(f, "", "rm", "sch_AB")
	if got := strings.Join(f.calls, ","); got != "run sch_AAAAAAAAAAAAAAAAAAAAAA,rm sch_ABBBBBBBBBBBBBBBBBBBBB" {
		t.Errorf("calls %s", got)
	}
}
