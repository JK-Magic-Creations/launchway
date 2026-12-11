package operate

import (
	"encoding/binary"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
)

// dailyAt is the schedule "every day at this wall-clock time in this time zone".
type dailyAt struct {
	hour, minute int
	zone         *time.Location
}

// maxJitter is the most the run of a periodic schedule is moved by an Organization's own spread: a tenth of the period, never
// more than this.
const maxJitter = 5 * time.Minute

// dailyJitter is the spread of a daily schedule: Organizations whose day starts at the same time do not all run in the same second.
const dailyJitter = time.Minute

// parseDaily reads "HH:MM" and the name of a time zone from the zone database ("UTC" and "Local" are not names a program should
// schedule by, and the empty name is refused: say the zone).
func parseDaily(at, zone string) (*dailyAt, error) {
	var h, m int
	if n, err := fmt.Sscanf(at, "%d:%d", &h, &m); err != nil || n != 2 || len(at) != 5 || at[2] != ':' || h < 0 || h > 23 || m < 0 || m > 59 {
		return nil, fmt.Errorf("%w: the time of day is HH:MM, from 00:00 to 23:59, not %q", ErrInvalid, at)
	}
	if zone == "" || zone == "Local" {
		return nil, fmt.Errorf("%w: name the time zone (for example America/Chicago)", ErrInvalid)
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, fmt.Errorf("%w: the time zone %q is not in the zone database", ErrInvalid, zone)
	}
	return &dailyAt{hour: h, minute: m, zone: loc}, nil
}

// next is the first run after t: the run of the earliest local day whose run is still to come. Each local calendar day that exists
// has one run, on that date: see onDay.
func (d *dailyAt) next(t time.Time) time.Time {
	local := t.In(d.zone)
	for day := range 4 {
		date := time.Date(local.Year(), local.Month(), local.Day()+day, 0, 0, 0, 0, time.UTC)
		if run, ok := d.onDay(date.Year(), date.Month(), date.Day()); ok && run.After(t) {
			return run
		}
	}
	return t.Add(24 * time.Hour)
}

// onDay is the run of one local calendar day: the first instant of that day whose wall clock has reached the time of day. Where the
// clock goes forward past the time (the hour does not exist) it is the first instant after the gap; where it goes back over it (the
// hour comes twice) it is the first of the two. Where the gap reaches the end of the day, so that the wall clock never shows the
// time, it is the last minute of the day, so the day still has its one run, on its own date. A day that does not exist (a zone
// that skipped it altogether) has no run, and says so.
func (d *dailyAt) onDay(year int, month time.Month, day int) (time.Time, bool) {
	start, ok := d.startOfDay(year, month, day)
	if !ok {
		return time.Time{}, false
	}
	want := d.hour*60 + d.minute
	last := start
	for t := start; sameDate(t.In(d.zone), year, month, day); t = t.Add(time.Minute) {
		if l := t.In(d.zone); l.Hour()*60+l.Minute() >= want {
			return t, true
		}
		last = t
	}
	return last, true
}

// startOfDay is the first instant of the local calendar day, found from midday backwards (a midnight that a clock change skips
// or repeats is not a place to start from), and whether the day exists.
func (d *dailyAt) startOfDay(year int, month time.Month, day int) (time.Time, bool) {
	t := time.Date(year, month, day, 12, 0, 0, 0, d.zone)
	if !sameDate(t.In(d.zone), year, month, day) {
		return time.Time{}, false
	}
	for {
		before := t.Add(-time.Minute)
		if !sameDate(before.In(d.zone), year, month, day) {
			return t, true
		}
		t = before
	}
}

// sameDate says whether the local time falls on the calendar date.
func sameDate(l time.Time, year int, month time.Month, day int) bool {
	y, m, d := l.Date()
	return y == year && m == month && d == day
}

// nextRun is when a per-Organization schedule of the kind runs after t: at the next whole period or the next time of day, moved by
// the Organization's own spread, which is the same every time for the same Organization (so its runs stay a period apart) and
// different between Organizations (so they do not all run together).
func nextRun(e kindEntry, org uuid.UUID, t time.Time) time.Time {
	if e.daily != nil {
		return e.daily.next(t).Add(spread(org, dailyJitter))
	}
	return nextWholePeriod(t, e.period).Add(spread(org, min(e.period/10, maxJitter)))
}

// spread is a fixed amount between zero and the window for the Organization, from its id.
func spread(org uuid.UUID, window time.Duration) time.Duration {
	if window <= 0 {
		return 0
	}
	v := binary.BigEndian.Uint64(org[8:]) % uint64(window)
	if v > math.MaxInt64 {
		return 0
	}
	return time.Duration(v)
}

// recurring says the kind has a schedule of its own for each Organization.
func (e kindEntry) recurring() bool { return e.period > 0 || e.daily != nil }
