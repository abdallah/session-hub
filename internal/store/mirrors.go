package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/abdallah/session-hub/internal/api"
)

// An account's Claude calendar shows the schedules that did not come from a
// calendar. With several such accounts, the first one to get its Claude
// calendar shows them.

// SetClaudeCalendar stores the ID of the calendar made for the account.
func (s *Store) SetClaudeCalendar(ctx context.Context, email, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE calendar_accounts SET claude_id = ? WHERE email = ?`, id, email)
	return err
}

// DropClaudeCalendar turns the account's Claude calendar off, after it was
// deleted in Google. The schedules it showed stay.
func (s *Store) DropClaudeCalendar(ctx context.Context, email string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := dropClaudeTx(ctx, tx, email); err != nil {
		return err
	}
	return tx.Commit()
}

func dropClaudeTx(ctx context.Context, tx *sql.Tx, email string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM calendar_mirrors WHERE email = ?`, email); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE calendar_accounts SET claude_since = NULL, claude_id = '' WHERE email = ?`, email)
	return err
}

// Mirror is one schedule and its event in a Claude calendar.
type Mirror struct {
	ScheduleID, EventID string
	// Written is the next run last written to the event; nil before that.
	Written *time.Time
	// Schedule is nil when it was removed.
	Schedule *api.Schedule
}

// Mirrors returns the schedules that the account's Claude calendar shows, and
// the events left over from removed or finished ones. newID makes an event ID
// for each schedule that has none yet.
func (s *Store) Mirrors(ctx context.Context, email string, newID func() string) ([]Mirror, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var host string
	err = tx.QueryRowContext(ctx, `SELECT email FROM calendar_accounts WHERE claude_since IS NOT NULL ORDER BY claude_since, email LIMIT 1`).Scan(&host)
	if errors.Is(err, sql.ErrNoRows) || err == nil && host != email {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var fresh []string
	rows, err := tx.QueryContext(ctx, `SELECT id FROM schedules WHERE account = '' AND state = ? AND next_run IS NOT NULL
		AND id NOT IN (SELECT schedule_id FROM calendar_mirrors)`, api.ScheduleActive)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		fresh = append(fresh, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range fresh {
		if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_mirrors (schedule_id, email, event_id) VALUES (?, ?, ?)`, id, email, newID()); err != nil {
			return nil, err
		}
	}
	var out []Mirror
	rows, err = tx.QueryContext(ctx, `SELECT schedule_id, event_id, NULLIF(start_at, '') FROM calendar_mirrors WHERE email = ? ORDER BY rowid`, email)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m Mirror
		var written sql.NullString
		if err := rows.Scan(&m.ScheduleID, &m.EventID, &written); err != nil {
			rows.Close()
			return nil, err
		}
		if m.Written, err = parseNullTS(written); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		x, err := scanSchedule(tx.QueryRowContext(ctx, scheduleSelect+` WHERE s.id = ?`, out[i].ScheduleID))
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[i].Schedule = &x.Schedule
	}
	return out, tx.Commit()
}

// MirrorWritten records that the event now shows a run at start.
func (s *Store) MirrorWritten(ctx context.Context, scheduleID string, start time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE calendar_mirrors SET start_at = ? WHERE schedule_id = ?`, formatTS(start), scheduleID)
	return err
}

// DropMirror forgets the event of a schedule.
func (s *Store) DropMirror(ctx context.Context, scheduleID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM calendar_mirrors WHERE schedule_id = ?`, scheduleID)
	return err
}

// waitingFor matches a schedule whose next run is still the one the user saw
// in the calendar, so a change made there never hits a later run.
const waitingFor = ` WHERE id = ? AND state = 'active' AND run_due IS NULL AND next_run = ? AND next_run > ?`

// MirrorMoved moves a one-time schedule to where the user moved its event.
func (s *Store) MirrorMoved(ctx context.Context, m Mirror, to time.Time) (changed bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE schedules SET next_run = ?`+waitingFor+` AND cron = ''`,
		formatTS(to), m.ScheduleID, formatTS(*m.Written), formatTS(s.Now()))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE calendar_mirrors SET start_at = ? WHERE schedule_id = ?`, formatTS(to), m.ScheduleID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// MirrorDeleted applies that the user deleted the event: a one-time schedule
// is removed, and a recurring one skips the run the event showed.
func (s *Store) MirrorDeleted(ctx context.Context, m Mirror) (changed bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	args := []any{m.ScheduleID, formatTS(*m.Written), formatTS(s.Now())}
	var res sql.Result
	if m.Schedule.Cron == "" {
		res, err = tx.ExecContext(ctx, `DELETE FROM schedules`+waitingFor, args...)
	} else {
		var next time.Time
		if next, err = nextRun(m.Schedule.Cron, m.Schedule.TZ, *m.Written); err != nil {
			return false, err
		}
		res, err = tx.ExecContext(ctx, `UPDATE schedules SET next_run = ?`+waitingFor, append([]any{formatTS(next)}, args...)...)
	}
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM calendar_mirrors WHERE schedule_id = ?`, m.ScheduleID); err != nil {
		return false, err
	}
	return n > 0, tx.Commit()
}
