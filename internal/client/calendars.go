package client

import (
	"context"
	"net/http"
	"net/url"

	"github.com/abdallah/session-hub/internal/api"
)

// ConnectCalendar returns a Google link that connects an account.
func (c *Client) ConnectCalendar(ctx context.Context, in api.CalendarIn) (api.CalendarLink, error) {
	var out api.CalendarLink
	err := c.do(ctx, http.MethodPost, "/v1/calendars", in, &out)
	return out, err
}

// ListCalendars returns the connected Google accounts.
func (c *Client) ListCalendars(ctx context.Context) ([]api.Calendar, error) {
	var out []api.Calendar
	err := c.do(ctx, http.MethodGet, "/v1/calendars", nil, &out)
	return out, err
}

// DeleteCalendar disconnects a Google account.
func (c *Client) DeleteCalendar(ctx context.Context, email string) error {
	return c.do(ctx, http.MethodDelete, "/v1/calendars/"+url.PathEscape(email), nil, nil)
}
