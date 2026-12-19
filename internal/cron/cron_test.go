package cron

import (
	"testing"
	"time"
)

func TestNext(t *testing.T) {
	athens, err := time.LoadLocation("Europe/Athens")
	if err != nil {
		t.Skip("no tzdata:", err)
	}
	const layout = "2006-01-02 15:04"
	for _, tc := range []struct {
		expr, after string
		loc         *time.Location
		want        string // UTC; "" for never
	}{
		{"0 9 * * 1-5", "2026-12-18 09:00", time.UTC, "2026-12-21 09:00"}, // Friday, exactly due: Monday
		{"0 9 * * 1-5", "2026-12-18 08:59", time.UTC, "2026-12-18 09:00"},
		{"*/15 * * * *", "2026-12-18 09:07", time.UTC, "2026-12-18 09:15"},
		{"5/20 * * * *", "2026-12-18 09:26", time.UTC, "2026-12-18 09:45"},
		{"0 0 1 1 *", "2026-12-18 09:07", time.UTC, "2027-01-01 00:00"},
		{"0 0 * * 7", "2026-12-18 09:07", time.UTC, "2026-12-20 00:00"},
		{"0 0 * * 0", "2026-12-18 09:07", time.UTC, "2026-12-20 00:00"},
		{"0 0 25 * 6", "2026-12-18 09:07", time.UTC, "2026-12-19 00:00"}, // either day field
		{"0 0 29 2 *", "2026-12-18 09:07", time.UTC, "2028-02-29 00:00"},
		{"0 0 30 2 *", "2026-12-18 09:07", time.UTC, ""},
		{"0 9 * * *", "2026-12-18 06:00", athens, "2026-12-18 07:00"},  // UTC+2
		{"0 9 * * *", "2026-07-01 00:00", athens, "2026-07-01 06:00"},  // UTC+3
		{"30 3 * * *", "2027-03-27 12:00", athens, "2027-03-28 01:30"}, // skipped 03:30 runs shifted
		{"30 3 * * *", "2027-03-28 01:30", athens, "2027-03-29 00:30"}, // and only once
	} {
		e, err := Parse(tc.expr)
		if err != nil {
			t.Fatal(err)
		}
		after, _ := time.Parse(layout, tc.after)
		got, ok := e.Next(after, tc.loc)
		s := ""
		if ok {
			s = got.UTC().Format(layout)
		}
		if s != tc.want {
			t.Errorf("%q after %s in %s: %q, want %q", tc.expr, tc.after, tc.loc, s, tc.want)
		}
	}
}

func TestParseRejects(t *testing.T) {
	for _, s := range []string{"", "* * * *", "* * * * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "* * * 13 *",
		"* * * * 8", "5-1 * * * *", "*/0 * * * *", "a * * * *", "1,,2 * * * *", "-1 * * * *", "* * * * mon", "*/x * * * *"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("%q parsed", s)
		}
	}
}
