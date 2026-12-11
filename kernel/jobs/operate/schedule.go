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

// next is the first run after t: today's if it is still to come, else tomorrow's. On the day a clock goes forward past the time
// (the hour does not exist) the run is at the first instant after the gap; on the day it goes back over it (the hour comes twice)
// the run is at the first of the two, once.
func (d *dailyAt) next(t time.Time) time.Time {
	local := t.In(d.zone)
	for day := range 3 {
		date := time.Date(local.Year(), local.Month(), local.Day()+day, 0, 0, 0, 0, d.zone)
		if run := d.onDay(date); run.After(t) {
			return run
		}
	}
	return t.Add(24 * time.Hour)
}

// onDay is the first instant of the local day of date whose wall clock has reached the time of day.
func (d *dailyAt) onDay(date time.Time) time.Time {
	want := d.hour*60 + d.minute
	for t := date; ; t = t.Add(time.Minute) {
		l := t.In(d.zone)
		if l.Day() != date.Day() {
			return t
		}
		if l.Hour()*60+l.Minute() >= want {
			return t
		}
	}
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
