package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/abdallah/session-hub/internal/api"
)

// Triage limits. See docs/server.md, "Inbox".
const (
	// TriageSinceSkew is how far ahead of the server clock a triage since
	// may be.
	TriageSinceSkew = 5 * time.Minute
	// MaxSnooze is the longest snooze.
	MaxSnooze = 7 * 24 * time.Hour
	// FinishedExpiry is how long a Finished item stays in the inbox.
	FinishedExpiry = 12 * time.Hour
)

// inboxRank orders the groups. A session appears only in its first match.
var inboxRank = map[string]int{api.InboxMoveFailed: 0, api.InboxBlocked: 1, api.InboxWaiting: 2, api.InboxFinished: 3, api.InboxWaitingOthers: 4}

// automatedPrompts start a prompt that no person typed in the session: the
// harness's notices, other sessions' messages, schedules, and the CLI's
// send, which sessions run too. A dashboard message is the user's.
var automatedPrompts = []string{
	"<task-notification", "<agent-message", "<cross-session-message", "<system-reminder",
	"[SYSTEM NOTIFICATION", "[Cross-session", "[sessionhub schedule ",
	"From session ", "From the user via sessionhub (cli on ",
}

func automatedPrompt(p string) bool {
	p = strings.TrimSpace(p)
	return slices.ContainsFunc(automatedPrompts, func(s string) bool { return strings.HasPrefix(p, s) })
}

// SetOwnerNames sets the names that mark a waiting_on item as the owner's.
// "user" and "you" always do. Without names, every item is the owner's. Call
// it before serving.
func (s *Store) SetOwnerNames(names []string) {
	s.ownerRE = nil
	if len(names) == 0 {
		return
	}
	alts := []string{"user", "you", "your"}
	for _, n := range names {
		alts = append(alts, regexp.QuoteMeta(n))
	}
	s.ownerRE = regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(?:` + strings.Join(alts, "|") + `)(?:[^\pL\pN]|$)`)
}

// ownerItems puts the owner's waiting_on items first and says whether there
// are any.
func (s *Store) ownerItems(items []string) ([]string, bool) {
	if s.ownerRE == nil {
		return items, true
	}
	var mine, others []string
	for _, it := range items {
		if s.ownerRE.MatchString(it) {
			mine = append(mine, it)
		} else {
			others = append(others, it)
		}
	}
	return append(mine, others...), len(mine) > 0
}

// classifyInbox returns x's inbox item without its session, or ok=false when
// x needs nothing. st is its inbox columns and triage.
func (s *Store) classifyInbox(x api.Session, st inboxState) (item api.InboxItem, ok bool) {
	if x.EndedAt != nil {
		return item, false
	}
	if m := x.Move; m != nil && m.State == api.MoveFailed && notAfter(x.LastPromptAt, m.UpdatedAt) {
		return api.InboxItem{Group: api.InboxMoveFailed, Since: m.UpdatedAt}, true
	}
	if x.AgentState == "blocked" {
		// blocked_at is when the state last moved into blocked. Rows from
		// before it existed fall back to state_ts, then to started_at, which
		// stays stable across polls so a dismiss sticks.
		since := x.StartedAt
		switch {
		case st.blockedAt != nil:
			since = *st.blockedAt
		case st.stateTS != nil:
			since = *st.stateTS
		}
		return api.InboxItem{Group: api.InboxBlocked, Since: since}, true
	}
	if r := x.LatestReport; r != nil && len(r.WaitingOn) > 0 {
		items, mine := s.ownerItems(r.WaitingOn)
		untouched := notAfter(x.LastPromptAt, r.TS)
		// Only the user answers the user's question. Once an automated prompt
		// moved the session on, a dismissed question no longer hides what
		// the session does next.
		dismissed := st.snoozeUntil == nil && st.triagedSince != nil && !r.TS.After(*st.triagedSince)
		switch {
		case mine && (untouched || notAfter(st.userPromptAt, r.TS) && !dismissed):
			return api.InboxItem{Group: api.InboxWaiting, Since: r.TS, WaitingOn: items}, true
		case !mine && untouched:
			return api.InboxItem{Group: api.InboxWaitingOthers, Since: r.TS, WaitingOn: items}, true
		}
	}
	if (x.AgentState == "idle" || x.AgentState == "done") && st.turnEndedAt != nil && notAfter(x.LastPromptAt, *st.turnEndedAt) {
		return api.InboxItem{Group: api.InboxFinished, Since: *st.turnEndedAt}, true
	}
	return item, false
}

// notAfter reports whether the prompt time p is unset or not later than t.
func notAfter(p *time.Time, t time.Time) bool { return p == nil || !p.After(t) }

// triageHides reports whether a triage row hides an item whose trigger time
// is since: the row is for this trigger or a later one, and it is a dismiss
// or a snooze that has not ended.
func triageHides(since time.Time, triagedSince, snoozeUntil *time.Time, now time.Time) bool {
	if triagedSince == nil || since.After(*triagedSince) {
		return false
	}
	return snoozeUntil == nil || now.Before(*snoozeUntil)
}

// inboxState is what Inbox reads besides the session object.
type inboxState struct {
	blockedAt, stateTS, turnEndedAt, userPromptAt, triagedSince, snoozeUntil *time.Time
}

// inboxStateColumns are the columns scanInboxState reads, after its leading
// destinations.
const inboxStateColumns = `s.blocked_at, s.state_ts, s.turn_ended_at, s.last_user_prompt_at, t.triaged_since, t.snooze_until
	FROM sessions s LEFT JOIN inbox_triage t ON t.session_id = s.id`

func scanInboxState(sc scanner, lead ...any) (st inboxState, err error) {
	dst := []**time.Time{&st.blockedAt, &st.stateTS, &st.turnEndedAt, &st.userPromptAt, &st.triagedSince, &st.snoozeUntil}
	raw := make([]sql.NullString, len(dst))
	for i := range raw {
		lead = append(lead, &raw[i])
	}
	if err := sc.Scan(lead...); err != nil {
		return st, err
	}
	for i, d := range dst {
		if *d, err = parseNullTS(raw[i]); err != nil {
			return st, err
		}
	}
	return st, nil
}

// inboxStates reads the inbox columns of every session that has not ended.
func (s *Store) inboxStates(ctx context.Context) (map[string]inboxState, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.id, `+inboxStateColumns+` WHERE s.ended_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]inboxState{}
	for rows.Next() {
		var id string
		st, err := scanInboxState(rows, &id)
		if err != nil {
			return nil, err
		}
		out[id] = st
	}
	return out, rows.Err()
}

// Inbox returns the sessions that need you: a failed move, blocked, waiting
// on you, or finished a turn less than FinishedExpiry ago, without the ones a
// dismiss or snooze hides. Items are
// sorted by group, then since, then session ID. Counts cover the returned
// items only.
func (s *Store) Inbox(ctx context.Context) (api.Inbox, error) {
	out := api.Inbox{Items: []api.InboxItem{}}
	states, err := s.inboxStates(ctx)
	if err != nil {
		return out, err
	}
	list, err := s.ListSessions(ctx, ListFilter{})
	if err != nil {
		return out, err
	}
	perms, err := s.openPermissions(ctx)
	if err != nil {
		return out, err
	}
	now := s.Now()
	for _, x := range list {
		st, ok := states[x.ID]
		if !ok {
			continue // ended, or registered between the two reads
		}
		item, ok := s.classifyInbox(x, st)
		if !ok || triageHides(item.Since, st.triagedSince, st.snoozeUntil, now) {
			continue
		}
		if item.Group == api.InboxFinished && now.Sub(item.Since) > FinishedExpiry {
			continue
		}
		item.Session = x
		if p, ok := perms[x.ID]; ok && item.Group == api.InboxBlocked {
			item.Permission = &p
		}
		out.Items = append(out.Items, item)
		switch item.Group {
		case api.InboxMoveFailed:
			out.Counts.MoveFailed++
		case api.InboxBlocked:
			out.Counts.Blocked++
		case api.InboxWaiting:
			out.Counts.Waiting++
		case api.InboxFinished:
			out.Counts.Finished++
		case api.InboxWaitingOthers:
			out.Counts.WaitingOthers++
		}
	}
	sort.SliceStable(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if ra, rb := inboxRank[a.Group], inboxRank[b.Group]; ra != rb {
			return ra < rb
		}
		if !a.Since.Equal(b.Since) {
			return a.Since.Before(b.Since)
		}
		return a.Session.ID < b.Session.ID
	})
	return out, nil
}

// Triage dismisses session id's inbox item (snoozeUntil nil) or snoozes it
// until snoozeUntil. since is the item's since as the caller showed it; an
// item with a later since shows again. One row per session: a new triage
// replaces the old one. It records no event and leaves last_seen_at alone.
func (s *Store) Triage(ctx context.Context, id string, since time.Time, snoozeUntil *time.Time) error {
	now := s.Now()
	if since.IsZero() {
		return invalidf("since is required")
	}
	if since.After(now.Add(TriageSinceSkew)) {
		return invalidf("since %s is more than %s ahead of the server clock", since.UTC().Format(time.RFC3339), TriageSinceSkew)
	}
	var until any // NULL for a dismiss
	if snoozeUntil != nil {
		switch {
		case !snoozeUntil.After(now):
			return invalidf("until %s is not in the future", snoozeUntil.UTC().Format(time.RFC3339))
		case snoozeUntil.After(now.Add(MaxSnooze)):
			return invalidf("until %s is more than 7 days ahead", snoozeUntil.UTC().Format(time.RFC3339))
		}
		until = formatTS(*snoozeUntil)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var one int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM sessions WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: session %s", ErrNotFound, id)
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO inbox_triage (session_id, triaged_since, snooze_until, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(session_id) DO UPDATE SET triaged_since = excluded.triaged_since,
			snooze_until = excluded.snooze_until, updated_at = excluded.updated_at`,
		id, formatTS(since), until, formatTS(now)); err != nil {
		return err
	}
	return tx.Commit()
}

// autoDismissSeenTx dismisses session id's Finished item inside tx, with
// triaged_since set to the item's since (turn_ended_at). Callers run it after
// an update that moved agent_state from done to idle, which is herdr marking
// the pane seen. A Blocked or Waiting item, or no item, is left alone.
//
// Every read goes through tx: the store has one connection, and the
// transaction holds it, so a read on s.db here would wait forever.
func (s *Store) autoDismissSeenTx(ctx context.Context, tx *sql.Tx, id string, now time.Time) error {
	x, err := s.scanSession(tx.QueryRowContext(ctx, sessionSelect+" WHERE s.id = ?", id), now)
	if err != nil {
		return err
	}
	st, err := scanInboxState(tx.QueryRowContext(ctx, `SELECT `+inboxStateColumns+` WHERE s.id = ?`, id))
	if err != nil {
		return err
	}
	item, ok := s.classifyInbox(x, st)
	if !ok || item.Group != api.InboxFinished {
		return nil
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO inbox_triage (session_id, triaged_since, snooze_until, updated_at)
		VALUES (?, ?, NULL, ?)
		ON CONFLICT(session_id) DO UPDATE SET triaged_since = excluded.triaged_since,
			snooze_until = NULL, updated_at = excluded.updated_at
			WHERE excluded.triaged_since >= inbox_triage.triaged_since`,
		id, formatTS(item.Since), formatTS(now))
	return err
}
