package client

import (
	"context"
	"net/http"
	"net/url"

	"github.com/abdallah/session-hub/internal/api"
)

// AddSchedule stores a schedule on the server.
func (c *Client) AddSchedule(ctx context.Context, in api.ScheduleIn) (api.Schedule, error) {
	var out api.Schedule
	err := c.do(ctx, http.MethodPost, "/v1/schedules", in, &out)
	return out, err
}

// ListSchedules returns every schedule, the next one due first.
func (c *Client) ListSchedules(ctx context.Context) ([]api.Schedule, error) {
	var out []api.Schedule
	err := c.do(ctx, http.MethodGet, "/v1/schedules", nil, &out)
	return out, err
}

// DeleteSchedule removes a schedule.
func (c *Client) DeleteSchedule(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/schedules/"+url.PathEscape(id), nil, nil)
}

// RunSchedule starts a run of a schedule now.
func (c *Client) RunSchedule(ctx context.Context, id string) (api.Schedule, error) {
	var out api.Schedule
	err := c.do(ctx, http.MethodPost, "/v1/schedules/"+url.PathEscape(id)+"/run", nil, &out)
	return out, err
}
