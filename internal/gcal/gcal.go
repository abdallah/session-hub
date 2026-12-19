// Package gcal is the small part of Google's OAuth and Calendar APIs that
// sessionhub uses: connect an account and read the events of its primary
// calendar.
package gcal

import (
	"context"
	"encoding/base64"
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
		"scope": {"openid email " + Scope}, "access_type": {"offline"}, "prompt": {"select_account consent"},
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
// refresh token.
func (c *Client) Exchange(ctx context.Context, code, redirect string) (email, refresh string, err error) {
	out, err := c.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}})
	if err != nil {
		return "", "", err
	}
	// The user can leave the calendar box on the consent page unticked.
	if !slices.Contains(strings.Fields(out.Scope), Scope) {
		return "", "", errors.New("calendar access was not granted; connect again and leave the calendar box ticked")
	}
	if out.RefreshToken == "" {
		return "", "", errors.New("Google returned no refresh token")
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
		return "", "", errors.New("Google returned no verified email address")
	}
	return strings.ToLower(claims.Email), out.RefreshToken, nil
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
	Summary     string `json:"summary"`
	Description string `json:"description"`
	Type        string `json:"eventType"`
	Start       struct {
		DateTime time.Time `json:"dateTime"` // zero for an all-day event
	} `json:"start"`
	Creator struct {
		Self bool `json:"self"`
	} `json:"creator"`
	Organizer struct {
		Self bool `json:"self"`
	} `json:"organizer"`
	GuestsCanModify bool `json:"guestsCanModify"`
}

// Events lists the primary calendar's events that end after from and start
// before to, in order of start. It returns all of them or an error.
func (c *Client) Events(ctx context.Context, refresh string, from, to time.Time) ([]Event, error) {
	tok, err := c.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
	if err != nil {
		return nil, err
	}
	q := url.Values{"timeMin": {from.Format(time.RFC3339)}, "timeMax": {to.Format(time.RFC3339)},
		"singleEvents": {"true"}, "orderBy": {"startTime"}, "maxResults": {"2500"}}
	var all []Event
	for range 20 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.APIBase+"/calendar/v3/calendars/primary/events?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
		var out struct {
			Items []Event `json:"items"`
			Next  string  `json:"nextPageToken"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		status, err := c.do(req, &out)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("Google Calendar: HTTP %d %.200s", status, out.Error.Message)
		}
		all = append(all, out.Items...)
		if out.Next == "" {
			return all, nil
		}
		q.Set("pageToken", out.Next)
	}
	return nil, errors.New("Google Calendar: too many events")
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
// event whose guests can edit it, would let others instruct Claude.
func (e Event) Refusal() string {
	switch {
	case !e.Creator.Self || !e.Organizer.Self:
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
