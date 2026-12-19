package server

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/abdallah/session-hub/internal/api"
	"github.com/abdallah/session-hub/internal/store"
)

// scheduleEvery is how often due schedules are checked.
const scheduleEvery = 15 * time.Second

// runScheduler steps the schedules at once, then every scheduleEvery, until
// ctx ends.
func (s *Server) runScheduler(ctx context.Context) {
	t := time.NewTicker(scheduleEvery)
	defer t.Stop()
	for {
		s.stepSchedules(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) stepSchedules(ctx context.Context) {
	steps, err := s.store.StepSchedules(ctx)
	if err != nil && ctx.Err() == nil {
		s.log.Printf("schedules: %v", err)
	}
	for _, st := range steps {
		if st.Wake != "" {
			s.control.notify(st.Wake)
		}
		if st.Alert {
			s.log.Printf("schedules: %s: %s", st.Schedule.ID, st.Schedule.Detail)
			if s.notice != nil {
				s.notice(scheduleMessage(st.Schedule))
			}
		}
	}
}

// postSchedule is POST /v1/schedules.
func (s *Server) postSchedule(w http.ResponseWriter, r *http.Request, p principal) {
	var in api.ScheduleIn
	if !decode(w, r, &in) {
		return
	}
	for i, id := range in.SessionIDs {
		full, err := s.store.ResolveID(r.Context(), id)
		if err != nil {
			s.storeError(w, err)
			return
		}
		in.SessionIDs[i] = full
	}
	by := api.SenderDashboard
	if p.web == nil {
		by = "cli on " + p.machine.Name
		if in.FromSession != "" {
			if !store.ValidSessionID(in.FromSession) {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid from_session %q", in.FromSession))
				return
			}
			// A machine may name only its own sessions as the creator.
			if err := s.store.CheckSessionOwner(r.Context(), p.machine.ID, in.FromSession); err != nil {
				s.storeError(w, err)
				return
			}
			by = "session " + in.FromSession[:min(8, len(in.FromSession))]
		}
	}
	x, err := s.store.AddSchedule(r.Context(), in, by)
	if err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, x)
}

// listSchedules is GET /v1/schedules.
func (s *Server) listSchedules(w http.ResponseWriter, r *http.Request, _ principal) {
	list, err := s.store.ListSchedules(r.Context())
	if err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// deleteSchedule is DELETE /v1/schedules/{id}.
func (s *Server) deleteSchedule(w http.ResponseWriter, r *http.Request, _ principal) {
	if err := s.store.DeleteSchedule(r.Context(), r.PathValue("id")); err != nil {
		s.storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// runSchedule is POST /v1/schedules/{id}/run. The scheduler's next check
// hands the prompt over.
func (s *Server) runSchedule(w http.ResponseWriter, r *http.Request, _ principal) {
	x, err := s.store.TriggerSchedule(r.Context(), r.PathValue("id"))
	if err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, x)
}
