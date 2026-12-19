package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/abdallah/session-hub/internal/api"
	"github.com/abdallah/session-hub/internal/cron"
)

// Schedule limits and timing. See docs/server.md, "Schedules".
const (
	MaxActiveSchedules  = 100
	maxScheduleSessions = 5
	maxScheduleTitle    = 120
	// scheduleGrace is how long a run waits for a session that went quiet
	// without ending, before it starts a new one. After a reboot the server
	// is up before the watchers have reported their sessions again.
	scheduleGrace = 3 * time.Minute
	// scheduleAlertAfter is how long a run may wait before it alerts.
	scheduleAlertAfter = 15 * time.Minute
	// scheduleLate is how late a run must be for its prompt to say so.
	scheduleLate = 5 * time.Minute
)

var scheduleIDRE = regexp.MustCompile(`^sch_[A-Za-z0-9_-]{22}$`)

// ValidScheduleID reports whether id has the shape of a schedule ID.
func ValidScheduleID(id string) bool { return scheduleIDRE.MatchString(id) }

// schedule is a stored schedule with the fields the API does not show.
type schedule struct {
	api.Schedule
	runStarted *time.Time
	attemptID  string
	alerted    bool
	lastURL    string
}

const scheduleSelect = `SELECT s.id, s.title, s.prompt, s.cron, s.tz, s.session_ids, m.name, s.dir, s.state, s.next_run, s.run_due,
	s.run_started, s.attempt_id, s.alerted, s.detail, s.last_run_at, s.last_ok, s.last_url, s.created_by, s.created_at
FROM schedules s JOIN machines m ON m.id = s.machine_id`

func scanSchedule(sc scanner) (schedule, error) {
	var x schedule
	var sessions, created string
	var next, due, started, last sql.NullString
	err := sc.Scan(&x.ID, &x.Title, &x.Prompt, &x.Cron, &x.TZ, &sessions, &x.Machine, &x.Dir, &x.State, &next, &due,
		&started, &x.attemptID, &x.alerted, &x.Detail, &last, &x.LastOK, &x.lastURL, &x.CreatedBy, &created)
	if err != nil {
		return schedule{}, err
	}
	x.SessionIDs = []string{}
	if sessions != "" {
		x.SessionIDs = strings.Split(sessions, ",")
	}
	if x.CreatedAt, err = parseTS(created); err != nil {
		return schedule{}, err
	}
	for _, f := range []struct {
		dst **time.Time
		src sql.NullString
	}{{&x.NextRun, next}, {&x.RunDue, due}, {&x.runStarted, started}, {&x.LastRunAt, last}} {
		if *f.dst, err = parseNullTS(f.src); err != nil {
			return schedule{}, err
		}
	}
	return x, nil
}

func nullTS(t *time.Time) any {
	if t == nil {
		return nil
	}
	return formatTS(*t)
}

// nextRun is the first time after now that the cron expression matches.
func nextRun(expr, tz string, now time.Time) (time.Time, error) {
	e, err := cron.Parse(expr)
	if err != nil {
		return time.Time{}, invalidf("%v", err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil || tz == "Local" {
		return time.Time{}, invalidf("time zone %q: want an IANA name such as Europe/Athens", tz)
	}
	t, ok := e.Next(now, loc)
	if !ok {
		return time.Time{}, invalidf("cron %q never matches", expr)
	}
	return t, nil
}

// AddSchedule stores a schedule. Every session must exist; by is who created
// it, as a message sender.
func (s *Store) AddSchedule(ctx context.Context, in api.ScheduleIn, by string) (api.Schedule, error) {
	now := s.Now()
	in.Prompt, in.Title = strings.TrimSpace(in.Prompt), strings.TrimSpace(in.Title)
	if err := checkMessageText(in.Prompt); err != nil {
		return api.Schedule{}, err
	}
	if n := utf8.RuneCountInString(in.Prompt); n > api.MaxSchedulePromptRunes {
		return api.Schedule{}, invalidf("prompt is %d characters, at most %d allowed", n, api.MaxSchedulePromptRunes)
	}
	if in.Title == "" {
		line, _, _ := strings.Cut(in.Prompt, "\n")
		in.Title = firstRunes(strings.TrimSpace(strings.ReplaceAll(line, "\t", " ")), 70)
	}
	if err := checkText("title", in.Title, maxScheduleTitle); err != nil {
		return api.Schedule{}, err
	}
	if in.TZ == "" {
		in.TZ = "UTC"
	}
	var next time.Time
	switch {
	case (in.At == nil) == (in.Cron == ""):
		return api.Schedule{}, invalidf("set either at or cron")
	case in.At != nil:
		if next = in.At.UTC(); !next.After(now) {
			return api.Schedule{}, invalidf("%s is in the past", next.Format(time.RFC3339))
		}
		in.TZ = "UTC"
	default:
		var err error
		if next, err = nextRun(in.Cron, in.TZ, now); err != nil {
			return api.Schedule{}, err
		}
	}
	if len(in.SessionIDs) > maxScheduleSessions {
		return api.Schedule{}, invalidf("session_ids has %d sessions, at most %d allowed", len(in.SessionIDs), maxScheduleSessions)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return api.Schedule{}, err
	}
	defer tx.Rollback()
	for i, id := range in.SessionIDs {
		var machine, cwd string
		err := tx.QueryRowContext(ctx, `SELECT m.name, s.cwd FROM sessions s JOIN machines m ON m.id = s.machine_id WHERE s.id = ?`, id).
			Scan(&machine, &cwd)
		if errors.Is(err, sql.ErrNoRows) {
			return api.Schedule{}, fmt.Errorf("%w: session %q", ErrNotFound, id)
		}
		if err != nil {
			return api.Schedule{}, err
		}
		if i == 0 && in.Machine == "" {
			in.Machine = machine
			if in.Dir == "" {
				in.Dir = cwd
			}
		}
	}
	if in.Machine == "" {
		return api.Schedule{}, invalidf("no session and no machine to start one on")
	}
	if err := checkStartIn(api.StartIn{Dir: in.Dir}); err != nil {
		return api.Schedule{}, err
	}
	var machineID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM machines WHERE name = ?`, in.Machine).Scan(&machineID)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Schedule{}, fmt.Errorf("%w: machine %q", ErrNotFound, in.Machine)
	}
	if err != nil {
		return api.Schedule{}, err
	}
	var active int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM schedules WHERE state = ? AND account = ''`, api.ScheduleActive).Scan(&active); err != nil {
		return api.Schedule{}, err
	}
	if active >= MaxActiveSchedules {
		return api.Schedule{}, fmt.Errorf("%w: %d schedules are active, at most %d allowed", ErrFull, active, MaxActiveSchedules)
	}
	id, err := newRandomID("sch_")
	if err != nil {
		return api.Schedule{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schedules (id, title, prompt, cron, tz, session_ids, machine_id, dir, state,
		next_run, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.Title, in.Prompt, in.Cron, in.TZ, strings.Join(in.SessionIDs, ","), machineID, in.Dir, api.ScheduleActive,
		formatTS(next), by, formatTS(now)); err != nil {
		return api.Schedule{}, err
	}
	x, err := scanSchedule(tx.QueryRowContext(ctx, scheduleSelect+` WHERE s.id = ?`, id))
	if err != nil {
		return api.Schedule{}, err
	}
	return x.Schedule, tx.Commit()
}

// ListSchedules returns every schedule, the next one due first and the
// finished ones last.
func (s *Store) ListSchedules(ctx context.Context) ([]api.Schedule, error) {
	rows, err := s.db.QueryContext(ctx, scheduleSelect+` ORDER BY s.state != ?, COALESCE(s.run_due, s.next_run, s.last_run_at), s.rowid`,
		api.ScheduleActive)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Schedule{}
	for rows.Next() {
		x, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x.Schedule)
	}
	return out, rows.Err()
}

// DeleteSchedule removes a schedule. A prompt it already handed over still
// arrives. A calendar event's schedule is marked done instead, or the next
// read of the calendar would add it again.
func (s *Store) DeleteSchedule(ctx context.Context, id string) error {
	if !ValidScheduleID(id) {
		return invalidf("schedule id %q: want sch_ and 22 base64url characters", id)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE schedules SET state = ?, next_run = NULL, run_due = NULL, run_started = NULL,
		attempt_id = '', detail = 'removed', last_ok = 1, last_run_at = ? WHERE id = ? AND account != ''`,
		api.ScheduleDone, formatTS(s.Now()), id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	if res, err = s.db.ExecContext(ctx, `DELETE FROM schedules WHERE id = ?`, id); err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, fmt.Errorf("%w: schedule %s", ErrNotFound, id))
	}
	return nil
}

// TriggerSchedule starts a run now, also of a finished one-time schedule. A
// one-time schedule does not run again at its set time. A run in progress is
// ErrConflict.
func (s *Store) TriggerSchedule(ctx context.Context, id string) (api.Schedule, error) {
	if !ValidScheduleID(id) {
		return api.Schedule{}, invalidf("schedule id %q: want sch_ and 22 base64url characters", id)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return api.Schedule{}, err
	}
	defer tx.Rollback()
	x, err := scanSchedule(tx.QueryRowContext(ctx, scheduleSelect+` WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return api.Schedule{}, fmt.Errorf("%w: schedule %s", ErrNotFound, id)
	}
	if err != nil {
		return api.Schedule{}, err
	}
	if x.RunDue != nil {
		return api.Schedule{}, fmt.Errorf("%w: a run is already in progress", ErrConflict)
	}
	now := s.Now()
	if err := x.begin(now, now); err != nil {
		return api.Schedule{}, err
	}
	if err := x.save(ctx, tx); err != nil {
		return api.Schedule{}, err
	}
	return x.Schedule, tx.Commit()
}

// begin opens the run that was due at due and finds the next one. Runs missed
// in between are dropped: a machine that was off for a week gets one run.
func (x *schedule) begin(due, now time.Time) error {
	x.State, x.RunDue, x.runStarted = api.ScheduleActive, &due, &now
	x.attemptID, x.alerted, x.Detail, x.NextRun = "", false, "", nil
	return x.advance(now)
}

// advance sets a recurring schedule's next run after now.
func (x *schedule) advance(now time.Time) error {
	if x.Cron == "" {
		return nil
	}
	next, err := nextRun(x.Cron, x.TZ, now)
	if err != nil {
		return err
	}
	x.NextRun = &next
	return nil
}

// finish closes the run in progress.
func (x *schedule) finish(now time.Time, ok bool, detail string) error {
	x.RunDue, x.runStarted, x.attemptID = nil, nil, ""
	x.LastRunAt, x.LastOK, x.Detail = &now, ok, detail
	if x.Cron == "" {
		x.State = api.ScheduleDone
		if !ok {
			x.State = api.ScheduleFailed
		}
		return nil
	}
	if x.NextRun == nil || !x.NextRun.After(now) {
		return x.advance(now) // it came due while this run waited
	}
	return nil
}

func (x *schedule) save(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `UPDATE schedules SET state = ?, next_run = ?, run_due = ?, run_started = ?, attempt_id = ?,
		alerted = ?, detail = ?, last_run_at = ?, last_ok = ?, last_url = ? WHERE id = ?`,
		x.State, nullTS(x.NextRun), nullTS(x.RunDue), nullTS(x.runStarted), x.attemptID,
		x.alerted, x.Detail, nullTS(x.LastRunAt), x.LastOK, x.lastURL, x.ID)
	return err
}

// ScheduleStep is what one schedule needs after a step: the machine whose
// long poll to wake, and whether to alert.
type ScheduleStep struct {
	Schedule api.Schedule
	Wake     string
	Alert    bool
}

// StepSchedules moves every due schedule one step: it opens the run, hands
// the prompt to a session or to a new one, and records how that ended. Each
// schedule has its own transaction, which holds both the handover and the
// note that it happened, so a crash neither loses a run nor sends it twice.
// An error on one schedule does not stop the others.
func (s *Store) StepSchedules(ctx context.Context) ([]ScheduleStep, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM schedules WHERE state = ? AND (run_due IS NOT NULL OR next_run <= ?)
		ORDER BY COALESCE(run_due, next_run), rowid`, api.ScheduleActive, formatTS(s.Now()))
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []ScheduleStep
	var errs []error
	for _, id := range ids {
		st, err := s.stepSchedule(ctx, id)
		if err != nil {
			errs = append(errs, fmt.Errorf("schedule %s: %w", id, err))
			continue
		}
		out = append(out, st)
	}
	return out, errors.Join(errs...)
}

func (s *Store) stepSchedule(ctx context.Context, id string) (ScheduleStep, error) {
	now := s.Now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ScheduleStep{}, err
	}
	defer tx.Rollback()
	x, err := scanSchedule(tx.QueryRowContext(ctx, scheduleSelect+` WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ScheduleStep{}, nil // removed since the list was read
	}
	if err != nil {
		return ScheduleStep{}, err
	}
	if x.RunDue == nil {
		if x.NextRun == nil || x.NextRun.After(now) {
			return ScheduleStep{}, nil
		}
		if err := x.begin(*x.NextRun, now); err != nil {
			return ScheduleStep{}, err
		}
	}
	var st ScheduleStep
	if x.attemptID != "" {
		if err := s.checkAttemptTx(ctx, tx, &x, now); err != nil {
			return ScheduleStep{}, err
		}
	}
	if x.RunDue != nil && x.attemptID == "" {
		if st.Wake, err = s.attemptTx(ctx, tx, &x, now); err != nil {
			return ScheduleStep{}, err
		}
	}
	switch {
	case x.RunDue == nil:
		st.Alert = !x.LastOK
	case !x.alerted && now.Sub(*x.runStarted) >= scheduleAlertAfter:
		x.alerted, st.Alert = true, true
	}
	if err := x.save(ctx, tx); err != nil {
		return ScheduleStep{}, err
	}
	st.Schedule = x.Schedule
	return st, tx.Commit()
}

// checkAttemptTx reads how the request that carries the run ended. It clears
// attemptID when the prompt certainly did not arrive, so the caller tries
// again. A start that a watcher claimed is never retried: Claude may be
// running even though the result says otherwise.
func (s *Store) checkAttemptTx(ctx context.Context, tx *sql.Tx, x *schedule, now time.Time) error {
	if strings.HasPrefix(x.attemptID, "st_") {
		if err := expireStartsTx(ctx, tx, formatTS(now)); err != nil {
			return err
		}
		r, err := scanStart(tx.QueryRowContext(ctx, startSelect+` WHERE r.id = ?`, x.attemptID))
		switch {
		case errors.Is(err, sql.ErrNoRows):
			x.attemptID = ""
			return nil
		case err != nil:
			return err
		case r.State == api.ControlPending || r.State == api.ControlClaimed:
			return nil
		case r.State == api.ControlDone:
			x.lastURL = r.URL
			return x.finish(now, true, strings.TrimSpace("started a new session on "+r.Machine+" "+r.URL))
		case r.State == api.ControlExpired && r.ClaimedAt == nil:
			x.attemptID = ""
			return nil
		}
		why := r.Detail
		if r.State == api.ControlExpired {
			why = "the watcher never reported back; check whether the session is running"
		}
		return x.finish(now, false, "starting a session on "+r.Machine+" failed: "+why)
	}
	if err := expireMessagesTx(ctx, tx, now); err != nil {
		return err
	}
	var state, session string
	err := tx.QueryRowContext(ctx, `SELECT state, session_id FROM messages WHERE id = ?`, x.attemptID).Scan(&state, &session)
	switch {
	case errors.Is(err, sql.ErrNoRows): // it went with its session
		x.attemptID = ""
	case err != nil:
		return err
	case state == api.MessageDelivered:
		return x.finish(now, true, "delivered to session "+firstRunes(session, 8))
	case state != api.MessageQueued:
		x.attemptID = ""
	}
	return nil
}

// attemptTx hands the prompt to the first session that can take it, else asks
// the schedule's machine to start a new one. It returns the machine to wake.
// When neither works yet, Detail says why and the next step tries again.
func (s *Store) attemptTx(ctx context.Context, tx *sql.Tx, x *schedule, now time.Time) (wake string, err error) {
	targets := slices.Clone(x.SessionIDs)
	if x.lastURL != "" {
		// The session an earlier run started, so a recurring schedule does
		// not open a new one every time.
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id FROM sessions WHERE rc_url = ? ORDER BY last_seen_at DESC LIMIT 1`, x.lastURL).Scan(&id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		if err == nil {
			targets = append(targets, id)
		}
	}
	mayReturn := ""
	for _, id := range targets {
		var lastSeenS string
		var ended, modSeenS sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT last_seen_at, ended_at, mod_seen_at FROM sessions WHERE id = ?`, id).
			Scan(&lastSeenS, &ended, &modSeenS)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && ended.Valid) {
			continue
		}
		if err != nil {
			return "", err
		}
		lastSeen, err := parseTS(lastSeenS)
		if err != nil {
			return "", err
		}
		modSeen, err := parseNullTS(modSeenS)
		if err != nil {
			return "", err
		}
		if now.Sub(lastSeen) > s.staleAfter && !modFresh(modSeen, now) {
			mayReturn = id
			continue
		}
		res, machines, err := sendMessagesTx(ctx, tx, []string{id}, x.text(now, false), x.CreatedBy, "schedule:"+x.ID, now)
		if err != nil {
			return "", err
		}
		if res[0].State == api.MessageQueued {
			x.attemptID, x.Detail = res[0].ID, "waiting for session "+firstRunes(id, 8)+" to take the prompt"
			return machines[0], nil
		}
		mayReturn = id
	}
	if mayReturn != "" && now.Sub(*x.runStarted) < scheduleGrace {
		x.Detail = "waiting for session " + firstRunes(mayReturn, 8) + " to come back"
		return "", nil
	}
	in := api.StartIn{Dir: x.Dir, Prompt: x.text(now, true)}
	r, err := createStartTx(ctx, tx, x.Machine, in, "schedule:"+x.ID, now)
	if errors.Is(err, ErrNotControllable) || errors.Is(err, ErrTooMany) {
		x.Detail = "can't start a session yet: " + err.Error()
		return "", nil
	}
	if err != nil {
		return "", err
	}
	x.attemptID, x.Detail = r.ID, "starting a new session on "+x.Machine
	return x.Machine, nil
}

// text is the prompt with a header that says what sent it, how late it is,
// and, for a new session, why it is one.
func (x *schedule) text(now time.Time, newSession bool) string {
	head := fmt.Sprintf("[sessionhub schedule %s %q, due %s, set by %s]", firstRunes(x.ID, 12), x.Title,
		x.RunDue.UTC().Format("2006-01-02 15:04 UTC"), x.CreatedBy)
	if late := now.Sub(*x.RunDue); late > scheduleLate {
		head += fmt.Sprintf("\n(This run is %s late.)", late.Round(time.Minute))
	}
	if newSession && len(x.SessionIDs) > 0 {
		head += "\n(Session " + firstRunes(x.SessionIDs[0], 8) + ", which this was for, is not running. This is a new session in its folder.)"
	}
	return head + "\n\n" + x.Prompt
}
