package server

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/abdallah/session-hub/internal/api"
	"github.com/abdallah/session-hub/internal/cli/termtext"
	"github.com/abdallah/session-hub/internal/gcal"
	"github.com/abdallah/session-hub/internal/store"
)

const (
	// calendarEvery is how often each account's events are read.
	calendarEvery = 2 * time.Minute
	// calendarBack and calendarAhead are the window that is read. Events in
	// it are stored, so they also run while Google can't be reached.
	calendarBack  = time.Hour
	calendarAhead = 7 * 24 * time.Hour
	// calendarCallback is the redirect path registered with Google.
	calendarCallback = "/google/callback"
)

// SetGoogle turns on Google Calendar.
func (s *Server) SetGoogle(g *gcal.Client) { s.google = g }

func (s *Server) googleOff(w http.ResponseWriter) bool {
	if s.google == nil {
		writeError(w, http.StatusConflict, "Google Calendar is off: set google_client_id and google_client_secret in server.toml")
		return true
	}
	return false
}

// tokenCipher seals refresh tokens with a key from the client secret. The
// email is authenticated, so a token cannot be moved to another account.
func (s *Server) tokenCipher() (cipher.AEAD, error) {
	key := sha256.Sum256([]byte("sessionhub calendar token\x00" + s.google.Secret))
	b, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func (s *Server) sealToken(email, token string) (string, error) {
	c, err := s.tokenCipher()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, c.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(c.Seal(nonce, nonce, []byte(token), []byte(email))), nil
}

func (s *Server) openToken(email, sealed string) (string, error) {
	c, err := s.tokenCipher()
	if err != nil {
		return "", err
	}
	b, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(b) < c.NonceSize() {
		return "", errors.New("the stored sign-in is damaged")
	}
	tok, err := c.Open(nil, b[:c.NonceSize()], b[c.NonceSize():], []byte(email))
	if err != nil {
		return "", errors.New("google_client_secret changed since this account was connected")
	}
	return string(tok), nil
}

// postCalendar is POST /v1/calendars: a one-time Google link that connects an
// account.
func (s *Server) postCalendar(w http.ResponseWriter, r *http.Request, _ principal) {
	var in api.CalendarIn
	if !decode(w, r, &in) || s.googleOff(w) {
		return
	}
	state, exp, err := s.store.CreateCalendarLink(r.Context(), in)
	if err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, api.CalendarLink{URL: s.google.AuthURL(s.publicURL+calendarCallback, state), ExpiresAt: exp})
}

// listCalendars is GET /v1/calendars.
func (s *Server) listCalendars(w http.ResponseWriter, r *http.Request, _ principal) {
	list, err := s.store.ListCalendars(r.Context())
	if err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// deleteCalendar is DELETE /v1/calendars/{email}. It also asks Google to end
// the access; the account is gone here even when that fails.
func (s *Server) deleteCalendar(w http.ResponseWriter, r *http.Request, _ principal) {
	email := strings.ToLower(r.PathValue("email"))
	sealed, err := s.store.DeleteCalendar(r.Context(), email)
	if err != nil {
		s.storeError(w, err)
		return
	}
	if s.google != nil {
		tok, err := s.openToken(email, sealed)
		if err == nil {
			err = s.google.Revoke(r.Context(), tok)
		}
		if err != nil {
			s.log.Printf("calendar: %s is disconnected, but Google did not confirm the revocation: %v", termtext.Clean(email, 0), err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// googleCallback is GET /google/callback, where Google sends the browser
// after the consent page. The one-time state, which only a machine can
// request, is its authorization.
func (s *Server) googleCallback(w http.ResponseWriter, r *http.Request) {
	again := func(status int, msg string) {
		s.writeLoginPage(w, status, loginPage{Message: msg, Command: "sessionhub calendar add", Tail: " again."})
	}
	q := r.URL.Query()
	if s.google == nil {
		s.writeLoginPage(w, http.StatusConflict, loginPage{Message: "Google Calendar is off on this server."})
		return
	}
	machineID, dir, err := s.store.UseCalendarLink(r.Context(), q.Get("state"))
	if errors.Is(err, store.ErrCodeGone) {
		again(http.StatusGone, "This link expired or was already used.")
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	if q.Get("code") == "" {
		again(http.StatusBadRequest, "Google did not grant access: "+termtext.Clean(q.Get("error"), 100))
		return
	}
	email, token, write, err := s.google.Exchange(r.Context(), q.Get("code"), s.publicURL+calendarCallback)
	if err != nil {
		s.log.Printf("calendar: connect: %v", err)
		again(http.StatusBadGateway, "The account is not connected: "+termtext.Clean(err.Error(), 200))
		return
	}
	sealed, err := s.sealToken(email, token)
	if err == nil {
		err = s.store.PutCalendar(r.Context(), email, sealed, machineID, dir, write)
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	s.log.Printf("calendar: connected %s", termtext.Clean(email, 0))
	claude := "It has no Claude calendar, because you did not grant that access."
	if write {
		claude = "A calendar named Claude appears in this account within 2 minutes."
	}
	s.writeLoginPage(w, http.StatusOK, loginPage{Message: "Connected " + email + ". Events with #claude in the title now send their description to Claude when they start. " + claude + " You can close this page."})
}

// runCalendars reads every account's calendar at once, then every
// calendarEvery, until ctx ends.
func (s *Server) runCalendars(ctx context.Context) {
	if s.google == nil {
		return
	}
	t := time.NewTicker(calendarEvery)
	defer t.Stop()
	for {
		s.syncCalendars(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// syncCalendars reads each account on its own, so one that fails does not
// hold up the others.
func (s *Server) syncCalendars(ctx context.Context) {
	accounts, err := s.store.CalendarTokens(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Printf("calendar: %v", err)
		}
		return
	}
	for _, a := range accounts {
		err := s.syncCalendar(ctx, a)
		if err == nil || ctx.Err() != nil {
			continue
		}
		denied := errors.Is(err, gcal.ErrDenied)
		msg := termtext.Clean(err.Error(), 300)
		if denied {
			msg += "; run sessionhub calendar add and pick this account"
		}
		alert, err := s.store.CalendarError(ctx, a.Email, msg, denied)
		if err != nil {
			s.log.Printf("calendar: %v", err)
		}
		if alert {
			s.log.Printf("calendar: %s: %s", termtext.Clean(a.Email, 0), msg)
			if s.notice != nil {
				s.notice("📅 Can't read the calendar of " + termtext.Clean(a.Email, 100) + "\n" + msg)
			}
		}
	}
}

func (s *Server) syncCalendar(ctx context.Context, a store.CalendarToken) error {
	token, err := s.openToken(a.Email, a.Sealed)
	if err != nil {
		return err
	}
	now := s.store.Now()
	until := now.Add(calendarAhead)
	access, err := s.google.Access(ctx, token)
	if err != nil {
		return err
	}
	events, err := s.google.Events(ctx, access, gcal.Primary, now.Add(-calendarBack), until)
	if err != nil {
		return err
	}
	events = slices.DeleteFunc(events, func(ev gcal.Event) bool { return !ev.Marked() })
	if a.Claude {
		// Every event the user adds to the Claude calendar counts as marked.
		own, err := s.claudeEvents(ctx, access, &a, now, until)
		if err != nil {
			return err
		}
		events = append(events, own...)
		slices.SortStableFunc(events, func(x, y gcal.Event) int { return x.Start.DateTime.Compare(y.Start.DateTime) })
	}
	var run []store.CalendarEvent
	var skipped []string
	for _, ev := range events {
		if why := ev.Refusal(a.Email); why != "" {
			skipped = append(skipped, fmt.Sprintf("%q: %s", termtext.Clean(ev.Title(), 60), why))
			continue
		}
		run = append(run, store.CalendarEvent{ID: ev.ID, Title: ev.Title(), Prompt: ev.Prompt(), Start: ev.Start.DateTime})
	}
	if n := len(run) - store.MaxCalendarEvents; n > 0 {
		skipped = append([]string{fmt.Sprintf("the last %d events: at most %d wait at a time", n, store.MaxCalendarEvents)}, skipped...)
	}
	note := strings.Join(skipped[:min(len(skipped), 5)], "; ")
	if len(skipped) > 5 {
		note += fmt.Sprintf("; and %d more", len(skipped)-5)
	}
	if err := s.store.SyncCalendar(ctx, a.Email, run, note, until); err != nil || a.ClaudeID == "" {
		return err
	}
	return s.mirrorSchedules(ctx, access, a)
}

// claudeEvents reads the events that the user added to the account's Claude
// calendar, and creates the calendar the first time. When the user deleted
// the calendar, it turns the calendar off and clears a.ClaudeID.
func (s *Server) claudeEvents(ctx context.Context, access string, a *store.CalendarToken, now, until time.Time) ([]gcal.Event, error) {
	if a.ClaudeID == "" {
		// shortcut: a crash before the ID is stored leaves an extra empty
		// calendar; look for one first if that ever happens.
		id, err := s.google.CreateCalendar(ctx, access, "Claude", "Prompts that session hub sends to Claude. Events you add here send their description when they start.")
		if err != nil {
			return nil, err
		}
		if err := s.store.SetClaudeCalendar(ctx, a.Email, id); err != nil {
			return nil, err
		}
		a.ClaudeID = id
	}
	events, err := s.google.Events(ctx, access, a.ClaudeID, now.Add(-calendarBack), until)
	if errors.Is(err, gcal.ErrGone) {
		s.log.Printf("calendar: the Claude calendar of %s was deleted; sessionhub calendar add makes a new one", termtext.Clean(a.Email, 0))
		a.ClaudeID = ""
		return nil, s.store.DropClaudeCalendar(ctx, a.Email)
	}
	return slices.DeleteFunc(events, gcal.Event.Own), err
}

// mirrorSchedules makes the Claude calendar show the next run of every
// schedule, and applies what the user moved or deleted there. Only an answer
// from Google that the event itself is gone counts as deleted.
func (s *Server) mirrorSchedules(ctx context.Context, access string, a store.CalendarToken) error {
	mirrors, err := s.store.Mirrors(ctx, a.Email, gcal.NewEventID)
	if err != nil || len(mirrors) == 0 {
		return err
	}
	now := s.store.Now()
	live, err := s.google.OwnEvents(ctx, access, a.ClaudeID, now.Add(-calendarBack))
	if err != nil {
		return err
	}
	for _, m := range mirrors {
		if err := s.mirrorSchedule(ctx, access, a, m, live, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) mirrorSchedule(ctx context.Context, access string, a store.CalendarToken, m store.Mirror, live map[string]gcal.Event, now time.Time) error {
	x := m.Schedule
	if x == nil || x.State != api.ScheduleActive {
		// The event of a run that happened stays, as a record.
		if x == nil || m.Written != nil && m.Written.After(now) {
			if err := s.google.Delete(ctx, access, a.ClaudeID, m.EventID); err != nil {
				return err
			}
		}
		return s.store.DropMirror(ctx, m.ScheduleID)
	}
	if x.NextRun == nil {
		return nil // a one-time schedule that is running
	}
	next := *x.NextRun
	if m.Written != nil {
		ev, ok := live[m.EventID]
		if !ok {
			var err error
			ev, err = s.google.Get(ctx, access, a.ClaudeID, m.EventID)
			if errors.Is(err, gcal.ErrGone) {
				changed, err := s.store.MirrorDeleted(ctx, m)
				if changed {
					s.log.Printf("calendar: %s: the event was deleted, so the run at %s is cancelled", m.ScheduleID, next.Format(time.RFC3339))
				}
				return err
			}
			if err != nil {
				return err
			}
		}
		start := ev.Start.DateTime
		if start.Equal(next.Truncate(time.Second)) {
			if m.Written.Equal(next) {
				return nil
			}
			return s.store.MirrorWritten(ctx, m.ScheduleID, next)
		}
		if x.Cron == "" && m.Written.Equal(next) && start.After(now) {
			changed, err := s.store.MirrorMoved(ctx, m, start)
			if changed {
				s.log.Printf("calendar: %s: moved to %s", m.ScheduleID, start.UTC().Format(time.RFC3339))
			}
			return err
		}
	}
	if err := s.google.PutOwn(ctx, access, a.ClaudeID, m.EventID, x.Title, mirrorText(*x), next, m.Written != nil); err != nil {
		return err
	}
	return s.store.MirrorWritten(ctx, m.ScheduleID, next)
}

// mirrorText is the description of a schedule's event.
func mirrorText(x api.Schedule) string {
	how := "Move this event to change the time, or delete it to cancel."
	if x.Cron != "" {
		how = fmt.Sprintf("Repeats: %s (%s). This event shows the next run. Delete it to skip that run; moving it has no effect.", x.Cron, x.TZ)
	}
	return fmt.Sprintf("%s\n\n--\nsession hub schedule %s, on %s in %s.\n%s Changes to the text are not read.", x.Prompt, x.ID, x.Machine, x.Dir, how)
}
