// Package gcal is the small part of Google's OAuth and Calendar APIs that
// sessionhub uses: connect an account, read the events of its primary
// calendar, and keep events in a calendar of its own.
package gcal

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Scope reads events on calendars the account owns, and nothing else.
const Scope = "https://www.googleapis.com/auth/calendar.events.owned.readonly"

// WriteScope creates calendars and changes events on those calendars only. The
// account's own calendars stay read-only.
const WriteScope = "https://www.googleapis.com/auth/calendar.app.created"

// ErrGone: the calendar or event does not exist, or was deleted.
var ErrGone = errors.New("Google Calendar: not found")

// ErrDenied: Google no longer accepts the account's refresh token, because
// access was revoked or the token expired. Only connecting again helps.
var ErrDenied = errors.New("Google no longer accepts this sign-in")

// Client calls Google as one OAuth client.
type Client struct {
	ID, Secret string
	HTTP       *http.Client
	// AuthBase, TokenBase, and APIBase are Google's hosts; tests replace them.
	AuthBase, TokenBase, APIBase string
}

// New returns a client for Google's real endpoints.
func New(id, secret string) *Client {
	return &Client{ID: id, Secret: secret, HTTP: &http.Client{Timeout: 15 * time.Second},
		AuthBase: "https://accounts.google.com", TokenBase: "https://oauth2.googleapis.com", APIBase: "https://www.googleapis.com"}
}

// AuthURL is the page where the user picks an account and grants access.
// prompt=consent makes Google return a refresh token also the second time.
func (c *Client) AuthURL(redirect, state string) string {
	return c.AuthBase + "/o/oauth2/v2/auth?" + url.Values{
		"client_id": {c.ID}, "redirect_uri": {redirect}, "response_type": {"code"}, "state": {state},
		"scope": {"openid email " + Scope + " " + WriteScope}, "access_type": {"offline"}, "prompt": {"select_account consent"},
	}.Encode()
}

type tokenOut struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
	IDToken      string `json:"id_token"`
	Error        string `json:"error"`
}

func (c *Client) token(ctx context.Context, form url.Values) (tokenOut, error) {
	form.Set("client_id", c.ID)
	form.Set("client_secret", c.Secret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.TokenBase+"/token", strings.NewReader(form.Encode()))
	if err != nil {
		return tokenOut{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out tokenOut
	status, err := c.do(req, &out)
	switch {
	case err != nil:
		return tokenOut{}, err
	case out.Error == "invalid_grant":
		return tokenOut{}, ErrDenied
	case status != http.StatusOK || out.AccessToken == "":
		return tokenOut{}, fmt.Errorf("Google token request: HTTP %d %.100q", status, out.Error)
	}
	return out, nil
}

// do sends req and decodes a JSON answer of any status.
func (c *Client) do(req *http.Request, out any) (int, error) {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return 0, err
	}
	if err := json.Unmarshal(b, out); err != nil && resp.StatusCode == http.StatusOK {
		return 0, fmt.Errorf("read Google's answer: %w", err)
	}
	return resp.StatusCode, nil
}

// Exchange turns the code from the callback into the account's email and a
// refresh token. write reports whether the user also granted WriteScope.
func (c *Client) Exchange(ctx context.Context, code, redirect string) (email, refresh string, write bool, err error) {
	out, err := c.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}})
	if err != nil {
		return "", "", false, err
	}
	// The user can leave the calendar box on the consent page unticked.
	if !slices.Contains(strings.Fields(out.Scope), Scope) {
		return "", "", false, errors.New("calendar access was not granted; connect again and leave the calendar box ticked")
	}
	if out.RefreshToken == "" {
		return "", "", false, errors.New("Google returned no refresh token")
	}
	// The token came straight from Google over TLS, so its signature needs no check.
	var claims struct {
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
	}
	parts := strings.Split(out.IDToken, ".")
	if len(parts) == 3 {
		if b, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
			_ = json.Unmarshal(b, &claims)
		}
	}
	if claims.Email == "" || !claims.Verified {
		return "", "", false, errors.New("Google returned no verified email address")
	}
	return strings.ToLower(claims.Email), out.RefreshToken, slices.Contains(strings.Fields(out.Scope), WriteScope), nil
}

// Revoke ends the access that refresh grants.
func (c *Client) Revoke(ctx context.Context, refresh string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.TokenBase+"/revoke",
		strings.NewReader(url.Values{"token": {refresh}}.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out struct{}
	status, err := c.do(req, &out)
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("HTTP %d", status)
	}
	return err
}

// Event is one event, or one instance of a recurring event.
type Event struct {
	ID          string `json:"id"`
	Status      string `json:"status"` // cancelled when deleted
	Summary     string `json:"summary"`
	Description string `json:"description"`
	Type        string `json:"eventType"`
	Start       struct {
		DateTime time.Time `json:"dateTime"` // zero for an all-day event
	} `json:"start"`
	Creator struct {
		Self  bool   `json:"self"`
		Email string `json:"email"`
	} `json:"creator"`
	Organizer struct {
		Self bool `json:"self"`
	} `json:"organizer"`
	GuestsCanModify bool `json:"guestsCanModify"`
}

// Access turns a refresh token into an access token, which the calls below
// take. It works for about an hour.
func (c *Client) Access(ctx context.Context, refresh string) (string, error) {
	tok, err := c.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
	return tok.AccessToken, err
}

// call sends one Calendar API request. A missing or deleted target is ErrGone.
func (c *Client) call(ctx context.Context, access, method, path string, in, out any) (int, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.APIBase+"/calendar/v3"+path, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	var raw json.RawMessage
	status, err := c.do(req, &raw)
	if err != nil {
		return status, err
	}
	switch {
	case status == http.StatusNotFound || status == http.StatusGone:
		return status, ErrGone
	case status >= 300:
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return status, fmt.Errorf("Google Calendar: HTTP %d %.200s", status, e.Error.Message)
	case out != nil:
		return status, json.Unmarshal(raw, out)
	}
	return status, nil
}

// Primary is the ID of an account's own main calendar.
const Primary = "primary"

func eventsPath(calendar string) string { return "/calendars/" + url.PathEscape(calendar) + "/events" }

func (c *Client) list(ctx context.Context, access, calendar string, q url.Values) ([]Event, error) {
	q.Set("maxResults", "2500")
	var all []Event
	for range 20 {
		var out struct {
			Items []Event `json:"items"`
			Next  string  `json:"nextPageToken"`
		}
		if _, err := c.call(ctx, access, http.MethodGet, eventsPath(calendar)+"?"+q.Encode(), nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Items...)
		if out.Next == "" {
			return all, nil
		}
		q.Set("pageToken", out.Next)
	}
	return nil, errors.New("Google Calendar: too many events")
}

// Events lists the calendar's events that end after from and start before to,
// in order of start. It returns all of them or an error.
func (c *Client) Events(ctx context.Context, access, calendar string, from, to time.Time) ([]Event, error) {
	return c.list(ctx, access, calendar, url.Values{"timeMin": {from.Format(time.RFC3339)}, "timeMax": {to.Format(time.RFC3339)},
		"singleEvents": {"true"}, "orderBy": {"startTime"}})
}

const ownPrefix = "sessionhub"

// NewEventID returns an ID for OwnEvent. Google allows the characters 0-9 and
// a-v; choosing the ID here makes a repeated PutOwn harmless.
func NewEventID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails
	return ownPrefix + hex.EncodeToString(b)
}

// Own reports whether sessionhub made the event.
func (e Event) Own() bool { return strings.HasPrefix(e.ID, ownPrefix) }

// OwnEvents lists the live events that PutOwn made and that end after from,
// by ID.
func (c *Client) OwnEvents(ctx context.Context, access, calendar string, from time.Time) (map[string]Event, error) {
	l, err := c.list(ctx, access, calendar, url.Values{"timeMin": {from.Format(time.RFC3339)}, "privateExtendedProperty": {"sessionhub=1"}})
	m := make(map[string]Event, len(l))
	for _, e := range l {
		if e.Status != "cancelled" {
			m[e.ID] = e
		}
	}
	return m, err
}

// Get returns one event; a deleted one is ErrGone.
func (c *Client) Get(ctx context.Context, access, calendar, id string) (Event, error) {
	var e Event
	_, err := c.call(ctx, access, http.MethodGet, eventsPath(calendar)+"/"+url.PathEscape(id), nil, &e)
	if err == nil && e.Status == "cancelled" {
		err = ErrGone
	}
	return e, err
}

// PutOwn writes one of sessionhub's events: a 15-minute entry that does not
// block time and has no reminder. exists says whether to expect it there.
func (c *Client) PutOwn(ctx context.Context, access, calendar, id, title, text string, start time.Time, exists bool) error {
	ev := map[string]any{
		"id": id, "summary": title, "description": html.EscapeString(text), "transparency": "transparent",
		"start":              map[string]any{"dateTime": start.UTC().Format(time.RFC3339)},
		"end":                map[string]any{"dateTime": start.Add(15 * time.Minute).UTC().Format(time.RFC3339)},
		"reminders":          map[string]any{"useDefault": false},
		"extendedProperties": map[string]any{"private": map[string]any{"sessionhub": "1"}},
	}
	if !exists {
		status, err := c.call(ctx, access, http.MethodPost, eventsPath(calendar), ev, nil)
		if status != http.StatusConflict { // 409: an earlier try got through
			return err
		}
	}
	_, err := c.call(ctx, access, http.MethodPut, eventsPath(calendar)+"/"+id, ev, nil)
	return err
}

// Delete removes one event; one that is already gone is fine.
func (c *Client) Delete(ctx context.Context, access, calendar, id string) error {
	_, err := c.call(ctx, access, http.MethodDelete, eventsPath(calendar)+"/"+url.PathEscape(id), nil, nil)
	if errors.Is(err, ErrGone) {
		return nil
	}
	return err
}

// CreateCalendar makes a calendar that this client may change.
func (c *Client) CreateCalendar(ctx context.Context, access, name, description string) (id string, err error) {
	var out struct {
		ID string `json:"id"`
	}
	_, err = c.call(ctx, access, http.MethodPost, "/calendars", map[string]string{"summary": name, "description": description}, &out)
	if err == nil && out.ID == "" {
		err = errors.New("Google Calendar returned no calendar ID")
	}
	return out.ID, err
}

var (
	markerRE = regexp.MustCompile(`(?i)(^|\s)#claude($|[\s:,.])`)
	breakRE  = regexp.MustCompile(`(?i)<br\s*/?>|</(p|div|li|h[1-6])>`)
	tagRE    = regexp.MustCompile(`</?[a-zA-Z][^<>]*>`)
)

// Marked reports whether the event's title holds #claude.
func (e Event) Marked() bool { return markerRE.MatchString(e.Summary) }

// Refusal says why a marked event must not send its prompt, or "". Only the
// account itself may write a prompt: an invitation from someone else, or an
// event whose guests can edit it, would let others instruct Claude. owner is
// the account's email: on a secondary calendar Google sets creator.self for
// the calendar, not for the person.
func (e Event) Refusal(owner string) string {
	switch {
	case !e.Creator.Self && !strings.EqualFold(e.Creator.Email, owner) || !e.Organizer.Self:
		return "someone else created it"
	case e.GuestsCanModify:
		return "its guests can edit it"
	case e.Type != "" && e.Type != "default":
		return "it is not a regular event"
	case e.Start.DateTime.IsZero():
		return "it is an all-day event"
	}
	return ""
}

// Title is the event's title without the marker.
func (e Event) Title() string {
	return strings.Join(strings.Fields(cleanText(markerRE.ReplaceAllString(e.Summary, " "))), " ")
}

// Prompt is the description as plain text, or the title when it is empty.
func (e Event) Prompt() string {
	s := tagRE.ReplaceAllString(breakRE.ReplaceAllString(e.Description, "\n"), "")
	s = strings.TrimSpace(cleanText(strings.ReplaceAll(html.UnescapeString(s), "\u00a0", " ")))
	if s == "" {
		return e.Title()
	}
	return s
}

// cleanText drops control characters other than newlines and tabs.
func cleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}
