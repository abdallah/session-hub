package api

import "time"

// Google Calendar accounts whose marked events send prompts. See
// docs/server.md, "Google Calendar".

// CalendarIn is the body of POST /v1/calendars: where sessions for the
// account's events start.
type CalendarIn struct {
	Machine string `json:"machine"`
	Dir     string `json:"dir"`
}

// CalendarLink is the Google page that connects an account.
type CalendarLink struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Calendar is one connected account. It never carries a token.
type Calendar struct {
	Email   string `json:"email"`
	Machine string `json:"machine"`
	Dir     string `json:"dir"`
	// SyncedAt is the last successful read; Error is why the latest one
	// failed, or "".
	SyncedAt *time.Time `json:"synced_at,omitempty"`
	Error    string     `json:"error,omitempty"`
	// Upcoming counts the events waiting to run. Skipped lists marked events
	// that will not run, with the reason.
	Upcoming int    `json:"upcoming"`
	Skipped  string `json:"skipped,omitempty"`
	// Claude: the account has a Claude calendar, which session hub writes to.
	Claude bool `json:"claude"`
}
