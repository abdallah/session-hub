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
	email, token, err := s.google.Exchange(r.Context(), q.Get("code"), s.publicURL+calendarCallback)
	if err != nil {
		s.log.Printf("calendar: connect: %v", err)
		again(http.StatusBadGateway, "The account is not connected: "+termtext.Clean(err.Error(), 200))
		return
	}
	sealed, err := s.sealToken(email, token)
	if err == nil {
		err = s.store.PutCalendar(r.Context(), email, sealed, machineID, dir)
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	s.log.Printf("calendar: connected %s", termtext.Clean(email, 0))
	s.writeLoginPage(w, http.StatusOK, loginPage{Message: "Connected " + email + ". Events with #claude in the title now send their description to Claude when they start. You can close this page."})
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
	events, err := s.google.Events(ctx, token, now.Add(-calendarBack), until)
	if err != nil {
		return err
	}
	var run []store.CalendarEvent
	var skipped []string
	for _, ev := range events {
		if !ev.Marked() {
			continue
		}
		if why := ev.Refusal(); why != "" {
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
	return s.store.SyncCalendar(ctx, a.Email, run, note, until)
}
