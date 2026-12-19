package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/abdallah/session-hub/internal/api"
)

const (
	// CalendarLinkTTL is how long a connect link works.
	CalendarLinkTTL = 10 * time.Minute
	// calendarLate is how long after its start a newly seen event still runs.
	calendarLate = 15 * time.Minute
	// calendarErrorAfter is how long reads may fail before one alert.
	calendarErrorAfter = time.Hour
	// calendarKeep is how long a finished event's schedule stays listed. It
	// must outlast the window SyncCalendar reads, or an event runs twice.
	calendarKeep = 30 * 24 * time.Hour
	// MaxCalendarEvents caps one account's waiting events.
	MaxCalendarEvents = 100
)

func hashState(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

// CreateCalendarLink stores a one-time OAuth state that connects an account
// whose sessions start on in.Machine in in.Dir.
func (s *Store) CreateCalendarLink(ctx context.Context, in api.CalendarIn) (state string, expires time.Time, err error) {
	if err := checkStartIn(api.StartIn{Dir: in.Dir}); err != nil {
		return "", time.Time{}, err
	}
	var machineID int64
	err = s.db.QueryRowContext(ctx, `SELECT id FROM machines WHERE name = ?`, in.Machine).Scan(&machineID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, fmt.Errorf("%w: machine %q", ErrNotFound, in.Machine)
	}
	if err != nil {
		return "", time.Time{}, err
	}
	if state, err = newRandomID(""); err != nil {
		return "", time.Time{}, err
	}
	now := s.Now()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM calendar_links WHERE expires_at <= ?`, formatTS(now)); err != nil {
		return "", time.Time{}, err
	}
	expires = now.Add(CalendarLinkTTL)
	_, err = s.db.ExecContext(ctx, `INSERT INTO calendar_links (state_hash, machine_id, dir, expires_at) VALUES (?, ?, ?, ?)`,
		hashState(state), machineID, in.Dir, formatTS(expires))
	return state, expires, err
}

// UseCalendarLink redeems a state once. An unknown, used, or expired one is
// ErrCodeGone.
func (s *Store) UseCalendarLink(ctx context.Context, state string) (machineID int64, dir string, err error) {
	err = s.db.QueryRowContext(ctx, `DELETE FROM calendar_links WHERE state_hash = ? AND expires_at > ? RETURNING machine_id, dir`,
		hashState(state), formatTS(s.Now())).Scan(&machineID, &dir)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrCodeGone
	}
	return machineID, dir, err
}

// PutCalendar connects an account, or replaces its sign-in and target. write
// says whether the account gets a Claude calendar.
func (s *Store) PutCalendar(ctx context.Context, email, sealedToken string, machineID int64, dir string, write bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_accounts (email, refresh_token, machine_id, dir, created_at)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT(email) DO UPDATE SET refresh_token = excluded.refresh_token,
		machine_id = excluded.machine_id, dir = excluded.dir, error = '', alerted = 0`,
		email, sealedToken, machineID, dir, formatTS(s.Now())); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE schedules SET machine_id = ?, dir = ? WHERE account = ? AND state = ?`,
		machineID, dir, email, api.ScheduleActive); err != nil {
		return err
	}
	if !write {
		if err := dropClaudeTx(ctx, tx, email); err != nil {
			return err
		}
	} else if _, err := tx.ExecContext(ctx, `UPDATE calendar_accounts SET claude_since = COALESCE(claude_since, ?) WHERE email = ?`,
		formatTS(s.Now()), email); err != nil {
		return err
	}
	return tx.Commit()
}

// CalendarToken is an account's email and sealed refresh token. Claude: it
// has a Claude calendar, with ClaudeID once that is created.
type CalendarToken struct {
	Email, Sealed string
	Claude        bool
	ClaudeID      string
}

// CalendarTokens returns every account's token, for the calendar reader only.
func (s *Store) CalendarTokens(ctx context.Context) ([]CalendarToken, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT email, refresh_token, claude_since IS NOT NULL, claude_id FROM calendar_accounts ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CalendarToken
	for rows.Next() {
		var t CalendarToken
		if err := rows.Scan(&t.Email, &t.Sealed, &t.Claude, &t.ClaudeID); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListCalendars returns the connected accounts.
func (s *Store) ListCalendars(ctx context.Context) ([]api.Calendar, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.email, m.name, c.dir, c.synced_at, c.error, c.skipped, c.claude_since IS NOT NULL,
		(SELECT COUNT(*) FROM schedules s WHERE s.account = c.email AND s.state = ?)
		FROM calendar_accounts c JOIN machines m ON m.id = c.machine_id ORDER BY c.email`, api.ScheduleActive)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Calendar{}
	for rows.Next() {
		var c api.Calendar
		var synced sql.NullString
		if err := rows.Scan(&c.Email, &c.Machine, &c.Dir, &synced, &c.Error, &c.Skipped, &c.Claude, &c.Upcoming); err != nil {
			return nil, err
		}
		if c.SyncedAt, err = parseNullTS(synced); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteCalendar disconnects an account and drops its schedules that are not
// running. It returns the sealed token, so the caller can revoke it.
func (s *Store) DeleteCalendar(ctx context.Context, email string) (sealed string, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `DELETE FROM calendar_accounts WHERE email = ? RETURNING refresh_token`, email).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: calendar account %q", ErrNotFound, email)
	}
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM schedules WHERE account = ? AND state = ? AND run_due IS NULL`,
		email, api.ScheduleActive); err != nil {
		return "", err
	}
	return sealed, tx.Commit()
}

// CalendarError records a failed read. alert is true once per outage: at
// once when only the user can fix it (denied), else after an hour.
func (s *Store) CalendarError(ctx context.Context, email, msg string, denied bool) (alert bool, err error) {
	now := s.Now()
	err = s.db.QueryRowContext(ctx, `UPDATE calendar_accounts SET error = ?,
		alerted = alerted + (CASE WHEN ? OR COALESCE(synced_at, created_at) <= ? THEN 1 ELSE 0 END)
		WHERE email = ? RETURNING alerted = 1 AND (? OR COALESCE(synced_at, created_at) <= ?)`,
		msg, denied, formatTS(now.Add(-calendarErrorAfter)), email, denied, formatTS(now.Add(-calendarErrorAfter))).Scan(&alert)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil // disconnected meanwhile
	}
	return alert, err
}

// CalendarEvent is a marked event that may send its prompt.
type CalendarEvent struct {
	ID, Title, Prompt string
	Start             time.Time
}

// SyncCalendar makes the account's waiting schedules match events: every
// marked event that starts before until. A changed event updates its
// schedule, and a missing one drops it. A schedule that is running or
// finished stays as it is, so an event runs once.
func (s *Store) SyncCalendar(ctx context.Context, email string, events []CalendarEvent, skipped string, until time.Time) error {
	now := s.Now()
	nowS := formatTS(now)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var machineID int64
	var dir string
	err = tx.QueryRowContext(ctx, `UPDATE calendar_accounts SET synced_at = ?, error = '', alerted = 0, skipped = ?
		WHERE email = ? RETURNING machine_id, dir`, nowS, skipped, email).Scan(&machineID, &dir)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // disconnected while Google answered
	}
	if err != nil {
		return err
	}
	// An event that is due stays: the scheduler is about to run it.
	stale := map[string]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT event_id FROM schedules WHERE account = ? AND state = ? AND run_due IS NULL
		AND next_run > ? AND next_run < ?`, email, api.ScheduleActive, nowS, formatTS(until))
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		stale[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	by := firstRunes("calendar "+email, maxSenderRunes)
	for _, ev := range events[:min(len(events), MaxCalendarEvents)] {
		delete(stale, ev.ID)
		title, prompt, start := firstRunes(ev.Title, maxScheduleTitle), ev.Prompt, formatTS(ev.Start)
		if title == "" {
			title = "(no title)"
		}
		if strings.TrimSpace(prompt) == "" {
			prompt = title
		}
		if utf8.RuneCountInString(prompt) > api.MaxSchedulePromptRunes {
			const cut = "\n(The event description was cut here.)"
			prompt = firstRunes(prompt, api.MaxSchedulePromptRunes-len(cut)) + cut
		}
		var known int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM schedules WHERE account = ? AND event_id = ?`, email, ev.ID).Scan(&known); err != nil {
			return err
		}
		if known > 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE schedules SET title = ?, prompt = ?, next_run = ? WHERE account = ? AND event_id = ?
				AND state = ? AND run_due IS NULL`, title, prompt, start, email, ev.ID, api.ScheduleActive); err != nil {
				return err
			}
			continue
		}
		if ev.Start.Before(now.Add(-calendarLate)) {
			continue
		}
		id, err := newRandomID("sch_")
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schedules (id, title, prompt, tz, machine_id, dir, state, next_run, created_by,
			created_at, account, event_id) VALUES (?, ?, ?, 'UTC', ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, title, prompt, machineID, dir, api.ScheduleActive, start, by, nowS, email, ev.ID); err != nil {
			return err
		}
	}
	for id := range stale {
		if _, err := tx.ExecContext(ctx, `DELETE FROM schedules WHERE account = ? AND event_id = ?`, email, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM schedules WHERE account = ? AND state != ? AND last_run_at < ?`,
		email, api.ScheduleActive, formatTS(now.Add(-calendarKeep))); err != nil {
		return err
	}
	return tx.Commit()
}
