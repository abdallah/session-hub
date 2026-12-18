// Package cron parses five-field cron expressions and finds their next time.
package cron

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Expr is a parsed expression. Each field is a bit set of allowed values.
type Expr struct {
	minute, hour, dom, month, dow uint64
	// domAny and dowAny: the field starts with "*". When neither does, a day
	// matches if either field matches, as in crontab(5).
	domAny, dowAny bool
}

// Parse reads "minute hour day-of-month month day-of-week". A field is a
// comma-separated list of *, N, N-M, each with an optional /STEP. Days of the
// week are 0 to 7; 0 and 7 are Sunday. Names such as mon are not supported.
func Parse(s string) (Expr, error) {
	f := strings.Fields(s)
	if len(f) != 5 {
		return Expr{}, fmt.Errorf("cron %q has %d fields, want 5: minute hour day-of-month month day-of-week", s, len(f))
	}
	var e Expr
	for i, p := range []struct {
		name   string
		lo, hi int
		dst    *uint64
	}{{"minute", 0, 59, &e.minute}, {"hour", 0, 23, &e.hour}, {"day-of-month", 1, 31, &e.dom},
		{"month", 1, 12, &e.month}, {"day-of-week", 0, 7, &e.dow}} {
		set, err := parseField(f[i], p.lo, p.hi)
		if err != nil {
			return Expr{}, fmt.Errorf("cron %s %q: %w", p.name, f[i], err)
		}
		*p.dst = set
	}
	if e.dow&(1<<7) != 0 {
		e.dow |= 1
	}
	e.domAny, e.dowAny = strings.HasPrefix(f[2], "*"), strings.HasPrefix(f[4], "*")
	return e, nil
}

func parseField(field string, lo, hi int) (uint64, error) {
	var set uint64
	for _, part := range strings.Split(field, ",") {
		rng, stepS, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepS)
			if err != nil || n < 1 || n > hi {
				return 0, fmt.Errorf("step %q: want 1 to %d", stepS, hi)
			}
			step = n
		}
		from, to := lo, hi
		if rng != "*" {
			a, b, isRange := strings.Cut(rng, "-")
			var err error
			if from, err = number(a, lo, hi); err != nil {
				return 0, err
			}
			switch {
			case isRange:
				if to, err = number(b, lo, hi); err != nil {
					return 0, err
				}
				if to < from {
					return 0, fmt.Errorf("range %q runs backwards", rng)
				}
			case !hasStep:
				to = from
			}
		}
		for v := from; v <= to; v += step {
			set |= 1 << v
		}
	}
	return set, nil
}

func number(s string, lo, hi int) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < lo || n > hi {
		return 0, fmt.Errorf("%q: want a number from %d to %d", s, lo, hi)
	}
	return n, nil
}

func (e Expr) dayMatches(d time.Time) bool {
	if e.month&(1<<int(d.Month())) == 0 {
		return false
	}
	dom, dow := e.dom&(1<<d.Day()) != 0, e.dow&(1<<int(d.Weekday())) != 0
	if e.domAny || e.dowAny {
		return dom && dow
	}
	return dom || dow
}

// Next is the first matching time after after, in loc. ok is false when none
// comes within eight years, such as 30 February.
//
// A time that a clock change skips runs at the shifted time, so a daily 02:30
// still runs that day.
// shortcut: in the hour a clock change repeats, only the first pass runs; use
// UTC for a schedule that must run every hour of the year.
func (e Expr) Next(after time.Time, loc *time.Location) (next time.Time, ok bool) {
	y, m, d := after.In(loc).Date()
	for i := range 8*366 + 1 {
		// Noon exists on every day in every zone; midnight does not.
		if !e.dayMatches(time.Date(y, m, d+i, 12, 0, 0, 0, loc)) {
			continue
		}
		for h := range 24 {
			if e.hour&(1<<h) == 0 {
				continue
			}
			for mi := range 60 {
				if e.minute&(1<<mi) == 0 {
					continue
				}
				t := time.Date(y, m, d+i, h, mi, 0, 0, loc)
				if t.After(after) && (!ok || t.Before(next)) {
					next, ok = t, true
				}
			}
		}
		if ok {
			return next, true
		}
	}
	return time.Time{}, false
}
