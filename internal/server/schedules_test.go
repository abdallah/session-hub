package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/abdallah/session-hub/internal/api"
)

func TestScheduleFlow(t *testing.T) {
	e := newEnv(t)
	e.controllable(sid1, "w1:p1")
	var alerts []api.Schedule
	e.server.scheduleAlert = func(x api.Schedule) { alerts = append(alerts, x) }

	at := e.st.Now().Add(time.Minute)
	in := api.ScheduleIn{Prompt: "check it", At: &at, SessionIDs: []string{sid1[:8]}, FromSession: sid1}
	var x api.Schedule
	e.must(http.StatusCreated, "POST", "/v1/schedules", e.tokA, in, &x)
	if x.SessionIDs[0] != sid1 || x.CreatedBy != "session "+sid1[:8] || x.Machine != "tower" {
		t.Fatalf("created %+v", x)
	}
	// Another machine cannot sign a schedule as this session.
	if code, b, _ := e.do("POST", "/v1/schedules", e.tokB, in); code != http.StatusConflict {
		t.Errorf("foreign from_session: %d %s", code, b)
	}
	if code, b, _ := e.do("POST", "/v1/schedules", e.tokA, api.ScheduleIn{Prompt: "x", Cron: "bad"}); code != http.StatusBadRequest {
		t.Errorf("bad cron: %d %s", code, b)
	}

	e.must(http.StatusAccepted, "POST", "/v1/schedules/"+x.ID+"/run", e.tokA, nil, nil)
	if code, b, _ := e.do("POST", "/v1/schedules/"+x.ID+"/run", e.tokA, nil); code != http.StatusConflict {
		t.Errorf("second run: %d %s", code, b)
	}
	e.server.stepSchedules(context.Background())
	var claim api.ControlClaim
	e.must(http.StatusOK, "GET", "/v1/machines/self/control?wait=1", e.tokA, nil, &claim)
	if claim.Request.Action != api.ActionMessage || !strings.Contains(claim.Text, "check it") {
		t.Fatalf("claim %+v", claim)
	}
	if len(alerts) != 0 {
		t.Fatalf("alerts %+v", alerts)
	}

	e.must(http.StatusNoContent, "DELETE", "/v1/schedules/"+x.ID, e.tokA, nil, nil)
	if code, _, _ := e.do("DELETE", "/v1/schedules/"+x.ID, e.tokA, nil); code != http.StatusNotFound {
		t.Errorf("second delete: %d", code)
	}
}

func TestScheduleMessage(t *testing.T) {
	due := time.Now()
	id := "sch_AAAAAAAAAAAAAAAAAAAAAA"
	stuck := scheduleMessage(api.Schedule{ID: id, Title: "nightly\x1b[31m", Detail: "machine offline", RunDue: &due})
	failed := scheduleMessage(api.Schedule{ID: id, Title: "nightly", Detail: "no such directory"})
	if !strings.Contains(stuck, "still waiting") || strings.Contains(stuck, "\x1b") || !strings.Contains(stuck, "machine offline") {
		t.Errorf("stuck: %q", stuck)
	}
	if !strings.Contains(failed, "failed: nightly\nno such directory\n") || !strings.HasSuffix(failed, "schedule run sch_AAAAAAAA") {
		t.Errorf("failed: %q", failed)
	}
}
