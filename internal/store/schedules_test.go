package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/abdallah/session-hub/internal/api"
)

// schedEnv is a controlEnv (clock at 2026-09-30 12:00 UTC, a Wednesday) with
// session sess-a on tower.
func schedEnv(t *testing.T) *controlEnv {
	e := newControlEnv(t)
	e.session(e.tower, "sess-a", "w1:p1")
	e.poll(e.tower)
	return e
}

func (e *controlEnv) add(in api.ScheduleIn) api.Schedule {
	e.t.Helper()
	if in.Prompt == "" {
		in.Prompt = "check the pipeline"
	}
	x, err := e.s.AddSchedule(context.Background(), in, "session sess-a")
	if err != nil {
		e.t.Fatal(err)
	}
	return x
}

func (e *controlEnv) after(d time.Duration) *time.Time { t := e.clock.Now().Add(d); return &t }

// step runs one scheduler step and returns what it did, at most one thing.
func (e *controlEnv) step() ScheduleStep {
	e.t.Helper()
	st, err := e.s.StepSchedules(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	if len(st) > 1 {
		e.t.Fatalf("%d steps", len(st))
	}
	if len(st) == 0 {
		return ScheduleStep{}
	}
	return st[0]
}

func (e *controlEnv) only() api.Schedule {
	e.t.Helper()
	l, err := e.s.ListSchedules(context.Background())
	if err != nil || len(l) != 1 {
		e.t.Fatalf("list: %d, %v", len(l), err)
	}
	return l[0]
}

func (e *controlEnv) msgs() int   { return e.count(`SELECT COUNT(*) FROM messages`) }
func (e *controlEnv) starts() int { return e.count(`SELECT COUNT(*) FROM start_requests`) }

// deliver claims the queued message as the watcher does and delivers it.
func (e *controlEnv) deliver() string {
	e.t.Helper()
	ctx := context.Background()
	c, ok, err := e.s.ClaimMessage(ctx, e.tower.ID)
	if err != nil || !ok {
		e.t.Fatalf("claim message: ok %v, %v", ok, err)
	}
	if _, err := e.s.FinishMessage(ctx, e.tower.ID, c.Request.ID, api.ControlResultIn{State: api.MessageDelivered}); err != nil {
		e.t.Fatal(err)
	}
	return c.Text
}

// finishStart claims the pending start and posts its result.
func (e *controlEnv) finishStart(in api.ControlResultIn) *api.StartRequest {
	e.t.Helper()
	ctx := context.Background()
	c, ok, err := e.s.ClaimStart(ctx, e.tower.ID)
	if err != nil || !ok {
		e.t.Fatalf("claim start: ok %v, %v", ok, err)
	}
	if _, err := e.s.FinishStart(ctx, e.tower.ID, c.Start.ID, in); err != nil {
		e.t.Fatal(err)
	}
	return c.Start
}

func (e *controlEnv) end(id string) {
	e.t.Helper()
	if _, err := e.s.db.Exec(`UPDATE sessions SET ended_at = ? WHERE id = ?`, formatTS(e.clock.Now()), id); err != nil {
		e.t.Fatal(err)
	}
}

func TestScheduleOnceToSession(t *testing.T) {
	e := schedEnv(t)
	x := e.add(api.ScheduleIn{At: e.after(time.Minute), SessionIDs: []string{"sess-a"}})
	if x.Machine != "tower" || x.Dir != "/home/user/proj" || x.Title != "check the pipeline" {
		t.Fatalf("added %+v", x)
	}
	e.step()
	if e.msgs() != 0 {
		t.Fatal("sent before it was due")
	}
	e.clock.Advance(time.Minute)
	if st := e.step(); st.Wake != "tower" || e.msgs() != 1 {
		t.Fatalf("due: %+v, %d messages", st, e.msgs())
	}
	// Steps while it waits, as after a server restart, do not send it again.
	e.step()
	e.step()
	if e.msgs() != 1 {
		t.Fatalf("%d messages after more steps", e.msgs())
	}
	text := e.deliver()
	for _, want := range []string{"From session sess-a via sessionhub", "due 2026-09-30 12:01 UTC", "check the pipeline"} {
		if !strings.Contains(text, want) {
			t.Errorf("prompt %q lacks %q", text, want)
		}
	}
	if st := e.step(); st.Alert {
		t.Error("a delivered run alerted")
	}
	if x := e.only(); x.State != api.ScheduleDone || !x.LastOK || x.NextRun != nil {
		t.Fatalf("after delivery: %+v", x)
	}
	e.clock.Advance(time.Hour)
	e.step()
	if e.msgs() != 1 || e.starts() != 0 {
		t.Fatal("a finished one-time schedule ran again")
	}
}

func TestScheduleEndedSessionStartsNew(t *testing.T) {
	e := schedEnv(t)
	e.add(api.ScheduleIn{Cron: "*/30 * * * *", SessionIDs: []string{"sess-a"}})
	e.end("sess-a")
	e.clock.Advance(30 * time.Minute)
	e.poll(e.tower)
	if e.step(); e.starts() != 1 || e.msgs() != 0 {
		t.Fatalf("%d starts, %d messages", e.starts(), e.msgs())
	}
	r := e.finishStart(api.ControlResultIn{State: api.ControlDone, URL: testLink})
	if r.Dir != "/home/user/proj" || !strings.Contains(r.Prompt, "is not running") || !strings.HasSuffix(r.Prompt, "check the pipeline") {
		t.Fatalf("start %+v", r)
	}
	e.step()
	if x := e.only(); !x.LastOK || x.State != api.ScheduleActive || x.RunDue != nil ||
		x.NextRun == nil || !x.NextRun.Equal(time.Date(2026, 9, 30, 13, 0, 0, 0, time.UTC)) {
		t.Fatalf("after the start: %+v", x)
	}

	// The next run goes to the session the first one started.
	e.clock.Advance(30 * time.Minute)
	e.session(e.tower, "sess-new", "w2:p1")
	if _, err := e.s.db.Exec(`UPDATE sessions SET rc_url = ? WHERE id = 'sess-new'`, testLink); err != nil {
		t.Fatal(err)
	}
	e.poll(e.tower)
	if e.step(); e.starts() != 1 || e.count(`SELECT COUNT(*) FROM messages WHERE session_id = 'sess-new'`) != 1 {
		t.Fatalf("second run: %d starts, %d messages", e.starts(), e.msgs())
	}
}

func TestScheduleFallbackSession(t *testing.T) {
	e := schedEnv(t)
	e.session(e.tower, "sess-b", "w1:p2")
	e.add(api.ScheduleIn{At: e.after(time.Minute), SessionIDs: []string{"sess-a", "sess-b"}})
	e.end("sess-a")
	e.clock.Advance(time.Minute)
	if e.step(); e.count(`SELECT COUNT(*) FROM messages WHERE session_id = 'sess-b'`) != 1 || e.starts() != 0 {
		t.Fatal("the second session did not get the prompt")
	}
}

// After a reboot every session looks stale until its watcher reports. The run
// waits for it, and starts a new one only when it stays away.
func TestScheduleAfterReboot(t *testing.T) {
	for _, back := range []bool{true, false} {
		e := schedEnv(t)
		e.add(api.ScheduleIn{At: e.after(time.Minute), SessionIDs: []string{"sess-a"}})
		e.clock.Advance(2 * time.Hour)
		e.poll(e.tower) // the watcher polls before it reports sessions
		if e.step(); e.msgs()+e.starts() != 0 {
			t.Fatal("did not wait for the session")
		}
		e.clock.Advance(time.Minute)
		if back {
			e.session(e.tower, "sess-a", "w1:p1")
			if e.step(); e.msgs() != 1 || e.starts() != 0 {
				t.Fatalf("session back: %d messages, %d starts", e.msgs(), e.starts())
			}
			if text := e.deliver(); !strings.Contains(text, "late") {
				t.Errorf("late run does not say so: %q", text)
			}
			continue
		}
		e.clock.Advance(scheduleGrace)
		e.poll(e.tower)
		if e.step(); e.msgs() != 0 || e.starts() != 1 {
			t.Fatalf("session gone: %d messages, %d starts", e.msgs(), e.starts())
		}
	}
}

func TestScheduleOfflineMachineRetriesAndAlertsOnce(t *testing.T) {
	e := schedEnv(t)
	e.add(api.ScheduleIn{Cron: "0 * * * *", Machine: "tower", Dir: "~/app"})
	e.clock.Advance(time.Hour)
	alerts := 0
	for range 5 * 60 { // five hours offline, one step a minute
		if e.step().Alert {
			alerts++
		}
		e.clock.Advance(time.Minute)
	}
	if alerts != 1 || e.starts() != 0 || !strings.Contains(e.only().Detail, "offline") {
		t.Fatalf("offline: %d alerts, %d starts, %+v", alerts, e.starts(), e.only())
	}
	// Back online: one run, not one for each missed hour.
	for range 3 {
		e.poll(e.tower)
		e.step()
	}
	e.finishStart(api.ControlResultIn{State: api.ControlDone})
	e.step()
	e.step()
	if x := e.only(); e.starts() != 1 || !x.LastOK || !x.NextRun.After(e.clock.Now()) {
		t.Fatalf("back online: %d starts, %+v", e.starts(), x)
	}
}

func TestScheduleStartResults(t *testing.T) {
	ctx := context.Background()
	open := func(t *testing.T) *controlEnv {
		e := schedEnv(t)
		e.add(api.ScheduleIn{At: e.after(time.Minute), Machine: "tower", Dir: "~/app"})
		e.clock.Advance(time.Minute)
		if e.step(); e.starts() != 1 {
			t.Fatal("no start request")
		}
		return e
	}
	t.Run("failed", func(t *testing.T) {
		e := open(t)
		e.finishStart(api.ControlResultIn{State: api.ControlFailed, Detail: "no such directory"})
		if st := e.step(); !st.Alert || st.Schedule.State != api.ScheduleFailed || !strings.Contains(st.Schedule.Detail, "no such directory") {
			t.Fatalf("%+v", st)
		}
		if st := e.step(); st.Alert || e.starts() != 1 {
			t.Fatal("a failed run alerted twice or ran again")
		}
		// Run it again by hand.
		if _, err := e.s.TriggerSchedule(ctx, e.only().ID); err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.TriggerSchedule(ctx, e.only().ID); !errors.Is(err, ErrConflict) {
			t.Fatalf("second trigger: %v", err)
		}
		if e.step(); e.starts() != 2 {
			t.Fatal("the triggered run did not start")
		}
	})
	t.Run("never claimed", func(t *testing.T) {
		e := open(t)
		e.clock.Advance(ControlTTL)
		e.poll(e.tower)
		if st := e.step(); st.Alert || e.starts() != 2 {
			t.Fatalf("not retried: %+v, %d starts", st, e.starts())
		}
	})
	t.Run("claimed, no result", func(t *testing.T) {
		e := open(t)
		if _, ok, err := e.s.ClaimStart(ctx, e.tower.ID); !ok || err != nil {
			t.Fatal(ok, err)
		}
		e.clock.Advance(ControlTTL)
		e.poll(e.tower)
		// Claude may be running: alert, and do not start a second one.
		if st := e.step(); !st.Alert || e.starts() != 1 {
			t.Fatalf("%+v, %d starts", st, e.starts())
		}
	})
}

func TestScheduleExpiredMessageRetries(t *testing.T) {
	e := schedEnv(t)
	e.add(api.ScheduleIn{At: e.after(time.Minute), SessionIDs: []string{"sess-a"}})
	e.clock.Advance(time.Minute)
	e.step()
	e.clock.Advance(MessageTTL)
	e.session(e.tower, "sess-a", "w1:p1") // still running, and busy
	e.poll(e.tower)
	if e.step(); e.msgs() != 2 || e.starts() != 0 {
		t.Fatalf("%d messages, %d starts", e.msgs(), e.starts())
	}
}

func TestAddScheduleRejects(t *testing.T) {
	e := schedEnv(t)
	ok := api.ScheduleIn{Prompt: "p", Cron: "0 9 * * *", SessionIDs: []string{"sess-a"}}
	for name, tc := range map[string]struct {
		edit func(*api.ScheduleIn)
		want error
	}{
		"no time":         {func(x *api.ScheduleIn) { x.Cron = "" }, ErrInvalid},
		"both times":      {func(x *api.ScheduleIn) { x.At = e.after(time.Hour) }, ErrInvalid},
		"past":            {func(x *api.ScheduleIn) { x.Cron, x.At = "", e.after(-time.Hour) }, ErrInvalid},
		"bad cron":        {func(x *api.ScheduleIn) { x.Cron = "61 * * * *" }, ErrInvalid},
		"never":           {func(x *api.ScheduleIn) { x.Cron = "0 0 30 2 *" }, ErrInvalid},
		"bad zone":        {func(x *api.ScheduleIn) { x.TZ = "Mars/Base" }, ErrInvalid},
		"empty prompt":    {func(x *api.ScheduleIn) { x.Prompt = " " }, ErrInvalid},
		"escape":          {func(x *api.ScheduleIn) { x.Prompt = "a\x1bb" }, ErrInvalid},
		"long prompt":     {func(x *api.ScheduleIn) { x.Prompt = strings.Repeat("a", api.MaxSchedulePromptRunes+1) }, ErrInvalid},
		"unknown session": {func(x *api.ScheduleIn) { x.SessionIDs = []string{"nope"} }, ErrNotFound},
		"unknown machine": {func(x *api.ScheduleIn) { x.Machine, x.Dir = "nope", "/d" }, ErrNotFound},
		"no target":       {func(x *api.ScheduleIn) { x.SessionIDs = nil }, ErrInvalid},
		"relative dir":    {func(x *api.ScheduleIn) { x.Machine, x.Dir = "tower", "app" }, ErrInvalid},
	} {
		in := ok
		tc.edit(&in)
		if _, err := e.s.AddSchedule(context.Background(), in, "dashboard"); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM schedules`); n != 0 {
		t.Fatalf("%d rows after refusals", n)
	}
	// The longest prompt and title still fit in a message with the header.
	e.add(api.ScheduleIn{Prompt: strings.Repeat("é", api.MaxSchedulePromptRunes), Title: strings.Repeat("\"", maxScheduleTitle),
		At: e.after(time.Minute), SessionIDs: []string{"sess-a"}})
	e.clock.Advance(time.Minute)
	if e.step(); e.msgs() != 1 {
		t.Fatal("the longest prompt was not sent")
	}
}
