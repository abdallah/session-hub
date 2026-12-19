package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/abdallah/session-hub/internal/api"
	"github.com/abdallah/session-hub/internal/gcal"
)

// live returns the hub's own events in the only Claude calendar, by title.
func (g *fakeGoogle) live() map[string]map[string]any {
	m := map[string]map[string]any{}
	for _, cal := range g.claude {
		for id, ev := range cal {
			if strings.HasPrefix(id, "sessionhub") && ev["status"] != "cancelled" {
				m[ev["summary"].(string)] = ev
			}
		}
	}
	return m
}

func startOf(ev map[string]any) time.Time {
	s, _ := ev["start"].(map[string]any)["dateTime"].(string)
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func move(ev map[string]any, to time.Time) {
	ev["start"] = map[string]any{"dateTime": to.UTC().Format(time.RFC3339)}
}

func claudeEnv(t *testing.T) (*env, *fakeGoogle, func() map[string]api.Schedule) {
	e, g, _ := calendarEnv(t)
	g.scope += " " + gcal.WriteScope
	if code, page, _ := e.connect("me@x.test", "~/a"); code != 200 || !strings.Contains(page, "named Claude") {
		t.Fatalf("connect: %d %s", code, page)
	}
	return e, g, func() map[string]api.Schedule {
		e.server.syncCalendars(context.Background())
		if c := e.calendars()["me@x.test"]; c.Error != "" {
			t.Fatalf("sync: %s", c.Error)
		}
		m := map[string]api.Schedule{}
		for _, x := range e.schedules() {
			m[x.Title] = x
		}
		return m
	}
}

func (e *env) addSchedule(title, cron string, at time.Time) {
	e.t.Helper()
	in := api.ScheduleIn{Title: title, Prompt: "if a < b\nthen <b>go</b>", Machine: "tower", Dir: "~/a", Cron: cron}
	if cron == "" {
		in.At = &at
	}
	e.must(http.StatusCreated, "POST", "/v1/schedules", e.tokA, in, nil)
}

func TestClaudeCalendarShowsSchedules(t *testing.T) {
	e, g, sync := claudeEnv(t)
	at := e.st.Now().Add(2*time.Hour + 300*time.Millisecond)
	e.addSchedule("once", "", at)
	e.addSchedule("daily", "0 9 * * *", time.Time{})
	before := sync()
	l := g.live()
	if len(g.claude) != 1 || len(l) != 2 || !startOf(l["once"]).Equal(at.Truncate(time.Second)) || !startOf(l["daily"]).Equal(*before["daily"].NextRun) ||
		!strings.Contains(l["once"]["description"].(string), "if a &lt; b\nthen &lt;b&gt;go") {
		t.Fatalf("events %+v", l)
	}
	// Nothing changed: the hub's own events do not become new prompts, and
	// rounding to seconds does not count as a move.
	if s := sync(); len(s) != 2 || !s["once"].NextRun.Equal(*before["once"].NextRun) || len(g.live()) != 2 {
		t.Fatalf("second sync %+v", s)
	}

	// Moves: a one-time schedule follows; a recurring one, a move to the
	// past, and a change to all-day are put back.
	to := e.st.Now().Add(5 * time.Hour).Truncate(time.Second)
	move(l["once"], to)
	move(l["daily"], to)
	if s := sync(); !s["once"].NextRun.Equal(to) || !s["daily"].NextRun.Equal(*before["daily"].NextRun) || !startOf(g.live()["daily"]).Equal(*before["daily"].NextRun) {
		t.Fatalf("after the move %+v", s)
	}
	move(g.live()["once"], e.st.Now().Add(-time.Hour))
	if s := sync(); !s["once"].NextRun.Equal(to) || !startOf(g.live()["once"]).Equal(to) {
		t.Fatalf("moved to the past %+v", s)
	}
	g.live()["once"]["start"] = map[string]any{"date": "2030-01-01"}
	if s := sync(); !s["once"].NextRun.Equal(to) || !startOf(g.live()["once"]).Equal(to) {
		t.Fatalf("made all-day %+v", s)
	}

	// Deletes: the one-time schedule goes, the recurring one skips a run.
	for _, ev := range g.live() {
		ev["status"] = "cancelled"
	}
	if s := sync(); len(s) != 1 || !s["daily"].NextRun.Equal(before["daily"].NextRun.Add(24*time.Hour)) {
		t.Fatalf("after the delete %+v", s)
	}
	s := sync()
	if l := g.live(); len(l) != 1 || !startOf(l["daily"]).Equal(*s["daily"].NextRun) {
		t.Fatalf("the next run is not shown: %+v", l)
	}

	// Removed in session hub: the event goes too.
	e.must(http.StatusNoContent, "DELETE", "/v1/schedules/"+s["daily"].ID, e.tokA, nil, nil)
	if s := sync(); len(s) != 0 || len(g.live()) != 0 {
		t.Fatalf("after rm: %+v, events %+v", s, g.live())
	}
}

// Nothing short of Google saying that an event is gone may cancel a schedule.
func TestClaudeCalendarFailuresKeepSchedules(t *testing.T) {
	e, g, sync := claudeEnv(t)
	ctx := context.Background()
	e.addSchedule("once", "", e.st.Now().Add(2*time.Hour))
	e.addSchedule("daily", "0 9 * * *", time.Time{})
	sync()
	for _, method := range []string{"GET", "PUT", "POST"} {
		g.fail = method
		e.addSchedule("new "+method, "", e.st.Now().Add(3*time.Hour))
		e.server.syncCalendars(ctx)
	}
	g.down, g.fail = true, ""
	e.server.syncCalendars(ctx)
	g.down = false
	if s := sync(); len(s) != 5 || len(g.live()) != 5 {
		t.Fatalf("after failures: %d schedules, %d events", len(s), len(g.live()))
	}

	// The whole calendar is deleted: the schedules stay, and no new calendar
	// appears until the account is connected again.
	g.claude = map[string]map[string]map[string]any{}
	if s := sync(); len(s) != 5 {
		t.Fatalf("deleting the calendar left %d schedules", len(s))
	}
	sync()
	if len(g.claude) != 0 || e.calendars()["me@x.test"].Claude {
		t.Fatal("the deleted calendar came back")
	}
	e.connect("me@x.test", "~/a")
	if s := sync(); len(s) != 5 || len(g.live()) != 5 || len(g.claude) != 1 {
		t.Fatalf("reconnected: %d schedules, %d events", len(s), len(g.live()))
	}
}

// A change made in the calendar for a run that has already begun must not
// touch that run or the next one.
func TestClaudeCalendarLateDelete(t *testing.T) {
	e, g, sync := claudeEnv(t)
	e.addSchedule("daily", "0 9 * * *", time.Time{})
	first := *sync()["daily"].NextRun
	g.live()["daily"]["status"] = "cancelled"
	e.clock.Advance(first.Sub(e.st.Now()) + time.Minute)
	e.recordPoll(e.tokA)
	e.server.stepSchedules(context.Background())
	sync()
	if s := sync(); s["daily"].RunDue == nil || !s["daily"].NextRun.Equal(first.Add(24*time.Hour)) || !startOf(g.live()["daily"]).Equal(first.Add(24*time.Hour)) {
		t.Fatalf("%+v", s["daily"])
	}
}

func TestClaudeCalendarUserEvents(t *testing.T) {
	e, g, sync := claudeEnv(t)
	sync()
	soon := e.st.Now().Add(time.Hour)
	mine, other := googleEvent("u1", "Check backups", "Do it", soon), googleEvent("u2", "Theirs", "Bad", soon)
	mine["creator"], other["creator"] = map[string]any{"email": "Me@x.test"}, map[string]any{"email": "else@x.test"}
	for _, cal := range g.claude {
		cal["u1"], cal["u2"] = mine, other
	}
	s := sync()
	if len(s) != 1 || s["Check backups"].Prompt != "Do it" || len(g.live()) != 0 || !strings.Contains(e.calendars()["me@x.test"].Skipped, "Theirs") {
		t.Fatalf("%+v, skipped %q", s, e.calendars()["me@x.test"].Skipped)
	}
}

// With two accounts, only the first shows the schedules.
func TestClaudeCalendarSecondAccount(t *testing.T) {
	e, g, sync := claudeEnv(t)
	e.clock.Advance(time.Second)
	e.connect("a-work@x.test", "~/w")
	e.addSchedule("once", "", e.st.Now().Add(2*time.Hour))
	sync()
	sync()
	n := 0
	for _, cal := range g.claude {
		n += len(cal)
	}
	if len(g.claude) != 2 || n != 1 || len(e.schedules()) != 1 {
		t.Fatalf("%d calendars, %d events, %d schedules", len(g.claude), n, len(e.schedules()))
	}
}
