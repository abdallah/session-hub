package api

import "time"

// Schedules: prompts the server sends at a set time or on a cron schedule.
// See docs/server.md, "Schedules".
const (
	// MaxSchedulePromptRunes leaves room in a message for the header that
	// says which schedule sent the prompt.
	MaxSchedulePromptRunes = 3000

	ScheduleActive = "active"
	ScheduleDone   = "done"   // a one-time schedule that ran
	ScheduleFailed = "failed" // a one-time schedule whose run failed
)

// ScheduleIn is the body of POST /v1/schedules. Exactly one of At and Cron is
// set. Machine and Dir are where a new session starts when none of SessionIDs
// is running; empty, they come from the first session.
type ScheduleIn struct {
	Title      string     `json:"title,omitempty"`
	Prompt     string     `json:"prompt"`
	At         *time.Time `json:"at,omitempty"`
	Cron       string     `json:"cron,omitempty"`
	TZ         string     `json:"tz,omitempty"` // IANA name, for Cron; empty is UTC
	SessionIDs []string   `json:"session_ids,omitempty"`
	Machine    string     `json:"machine,omitempty"`
	Dir        string     `json:"dir,omitempty"`
	// FromSession is the session that creates the schedule, if one does.
	FromSession string `json:"from_session,omitempty"`
}

// Schedule is one stored schedule.
type Schedule struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Prompt     string   `json:"prompt"`
	Cron       string   `json:"cron,omitempty"`
	TZ         string   `json:"tz"`
	SessionIDs []string `json:"session_ids"`
	Machine    string   `json:"machine"`
	Dir        string   `json:"dir"`
	State      string   `json:"state"`
	// NextRun is when the next run is due; nil when none is left.
	NextRun *time.Time `json:"next_run,omitempty"`
	// RunDue is when the run in progress was due; nil when none is.
	RunDue *time.Time `json:"run_due,omitempty"`
	// Detail says what the run in progress waits for, else how the last run
	// ended.
	Detail    string     `json:"detail,omitempty"`
	LastRunAt *time.Time `json:"last_run_at,omitempty"`
	LastOK    bool       `json:"last_ok"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
}
