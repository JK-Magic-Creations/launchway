package operate

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func mustDaily(t *testing.T, at, zone string) *dailyAt {
	t.Helper()
	d, err := parseDaily(at, zone)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestADailyScheduleRunsAtTheTimeOnTheClockOfItsZone(t *testing.T) {
	d := mustDaily(t, "09:00", "America/Chicago")
	got := d.next(time.Date(2026, 6, 10, 8, 0, 0, 0, time.UTC)) // 03:00 in Chicago
	if want := time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("summer: %v, want %v", got, want)
	}
	got = d.next(got) // just run: tomorrow
	if want := time.Date(2026, 6, 11, 14, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("the next day: %v, want %v", got, want)
	}
	got = d.next(time.Date(2026, 1, 10, 16, 0, 0, 0, time.UTC)) // 10:00 in Chicago, after the time
	if want := time.Date(2026, 1, 11, 15, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("winter: %v, want %v", got, want)
	}
}

func TestADailyScheduleOnTheDaysTheClockMovesRunsAtTheFirstInstantAfterAGapAndOnceForARepeatedHour(t *testing.T) {
	chicago := "America/Chicago"
	for name, c := range map[string]struct {
		at         string
		from       time.Time // when the schedule is asked
		want, then time.Time // the next run, and the one after it
	}{
		// 2026-03-08: at 02:00 the clocks go to 03:00, so 02:30 does not exist: the run is at 03:00 CDT, and the day after at 02:30 CDT.
		"the hour is skipped": {"02:30", time.Date(2026, 3, 7, 18, 0, 0, 0, time.UTC), time.Date(2026, 3, 8, 8, 0, 0, 0, time.UTC), time.Date(2026, 3, 9, 7, 30, 0, 0, time.UTC)},
		// 2026-11-01: at 02:00 CDT the clocks go back to 01:00 CST, so 01:30 happens twice: the run is at the first, once.
		"the hour comes twice": {"01:30", time.Date(2026, 10, 31, 18, 0, 0, 0, time.UTC), time.Date(2026, 11, 1, 6, 30, 0, 0, time.UTC), time.Date(2026, 11, 2, 7, 30, 0, 0, time.UTC)},
	} {
		d := mustDaily(t, c.at, chicago)
		got := d.next(c.from)
		if !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
		if then := d.next(got); !then.Equal(c.then) {
			t.Errorf("%s, the run after: %v, want %v", name, then, c.then)
		}
	}
}

func TestADailyScheduleIsCheckedWhenItIsRegistered(t *testing.T) {
	for name, c := range map[string][2]string{
		"no zone": {"09:00", ""}, "local": {"09:00", "Local"}, "an unknown zone": {"09:00", "Mars/Olympus"},
		"hour 24": {"24:00", "UTC"}, "minute 60": {"09:60", "UTC"}, "no colon": {"0900", "UTC"}, "words": {"nine", "UTC"}, "one digit": {"9:00", "UTC"},
	} {
		if _, err := parseDaily(c[0], c[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	reg := NewRegistry()
	if err := reg.EveryOrganizationAt("nothing", "09:00", "UTC"); !errors.Is(err, ErrUnknownKind) {
		t.Errorf("an unknown kind: %v", err)
	}
	h := func(context.Context, tenancy.Tx, Lease, []byte) error { return nil }
	if err := reg.Register("digest", h, KindOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := reg.EveryOrganizationAt("digest", "09:00", "Mars/Olympus"); !errors.Is(err, ErrInvalid) {
		t.Errorf("an unknown zone at registration: %v", err)
	}
	if err := reg.EveryOrganizationAt("digest", "09:00", "America/Chicago"); err != nil {
		t.Errorf("a good schedule: %v", err)
	}
}

func TestEachOrganizationsRunIsMovedByItsOwnFixedSpread(t *testing.T) {
	entry := kindEntry{period: time.Hour}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	seen := map[time.Duration]bool{}
	for range 50 {
		org := uuid.New()
		a, b := nextRun(entry, org, base), nextRun(entry, org, base)
		if !a.Equal(b) {
			t.Fatalf("the same Organization got two times: %v and %v", a, b)
		}
		off := a.Sub(base.Add(time.Hour))
		if off < 0 || off >= maxJitter {
			t.Fatalf("a spread of %v is outside the window", off)
		}
		seen[off] = true
	}
	if len(seen) < 40 {
		t.Errorf("only %d different spreads among 50 Organizations", len(seen))
	}
	daily := kindEntry{daily: mustDaily(t, "09:00", "UTC")}
	if off := nextRun(daily, uuid.New(), base).Sub(base.Add(9 * time.Hour)); off < 0 || off >= dailyJitter {
		t.Errorf("a daily spread of %v is outside the window", off)
	}
}

// utcAt is an instant given in UTC.
func utcAt(y int, m time.Month, d, h, minute int) time.Time {
	return time.Date(y, m, d, h, minute, 0, 0, time.UTC)
}

// A daily run is on its own local date, wherever the clock changes: at midnight (a day that begins at 01:00, an hour that comes
// twice at the end of a day), by half an hour, and where a whole day is left out.
func TestADailyScheduleRunsOnItsOwnLocalDateWhereTheClockChangesAtMidnightByHalfAnHourOrSkipsADay(t *testing.T) {
	for name, c := range map[string]struct {
		at, zone   string
		from       time.Time // when the schedule is asked
		want, then time.Time // the next run, and the one after it
	}{
		// Chile, 2026-09-06: at midnight the clocks go to 01:00, so the day begins at 01:00 and 00:30 does not exist; the run is
		// at 01:00 on the 6th (not at 23:00 on the 5th), and the day after at 00:30.
		"midnight does not exist, 00:30": {"00:30", "America/Santiago", utcAt(2026, 9, 5, 5, 0), utcAt(2026, 9, 6, 4, 0), utcAt(2026, 9, 7, 3, 30)},
		"midnight does not exist, 00:00": {"00:00", "America/Santiago", utcAt(2026, 9, 5, 5, 0), utcAt(2026, 9, 6, 4, 0), utcAt(2026, 9, 7, 3, 0)},
		// The day before the change runs at its own midnight.
		"the day before":  {"00:00", "America/Santiago", utcAt(2026, 9, 4, 5, 0), utcAt(2026, 9, 5, 4, 0), utcAt(2026, 9, 6, 4, 0)},
		"the last minute": {"23:59", "America/Santiago", utcAt(2026, 9, 5, 5, 0), utcAt(2026, 9, 6, 3, 59), utcAt(2026, 9, 7, 2, 59)},
		// Lord Howe changes by half an hour: the half hour from 01:30 comes twice in April (the first, once) and 02:00 to 02:30 is
		// left out in October (the run is at 02:30).
		"half an hour comes twice": {"01:45", "Australia/Lord_Howe", utcAt(2026, 4, 4, 0, 0), utcAt(2026, 4, 4, 14, 45), utcAt(2026, 4, 5, 15, 15)},
		"half an hour is skipped":  {"02:15", "Australia/Lord_Howe", utcAt(2026, 10, 3, 0, 0), utcAt(2026, 10, 3, 15, 30), utcAt(2026, 10, 4, 15, 15)},
		"London, the hour is left": {"01:30", "Europe/London", utcAt(2026, 3, 28, 12, 0), utcAt(2026, 3, 29, 1, 0), utcAt(2026, 3, 30, 0, 30)},
		"London, the hour twice":   {"01:30", "Europe/London", utcAt(2026, 10, 24, 12, 0), utcAt(2026, 10, 25, 0, 30), utcAt(2026, 10, 26, 1, 30)},
		// Iran changed its clocks at midnight until 2022.
		"Tehran, midnight is left":    {"00:30", "Asia/Tehran", utcAt(2022, 3, 20, 22, 0), utcAt(2022, 3, 21, 20, 30), utcAt(2022, 3, 22, 20, 0)},
		"Tehran, the last hour twice": {"23:30", "Asia/Tehran", utcAt(2022, 9, 20, 22, 0), utcAt(2022, 9, 21, 19, 0), utcAt(2022, 9, 22, 20, 0)},
		// Samoa left 2011-12-30 out altogether: the day after the 29th is the 31st, and the day that does not exist has no run.
		"a day that does not exist": {"09:00", "Pacific/Apia", utcAt(2011, 12, 29, 20, 0), utcAt(2011, 12, 30, 19, 0), utcAt(2011, 12, 31, 19, 0)},
	} {
		d := mustDaily(t, c.at, c.zone)
		got := d.next(c.from)
		if !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
		if then := d.next(got); !then.Equal(c.then) {
			t.Errorf("%s, the run after: %v, want %v", name, then, c.then)
		}
	}
}

// Over two years in each zone, for the times of day that clock changes touch, there is one run on each local calendar day that
// exists, on that date, never two on a date and never one on another.
func TestADailyScheduleHasExactlyOneRunOnEachLocalDayThatExistsOverTwoYears(t *testing.T) {
	zones := map[string]time.Time{
		"America/Santiago": utcAt(2025, 1, 1, 0, 0), "Australia/Lord_Howe": utcAt(2025, 1, 1, 0, 0), "Europe/London": utcAt(2025, 1, 1, 0, 0),
		"America/Chicago": utcAt(2025, 1, 1, 0, 0), "Asia/Tehran": utcAt(2021, 1, 1, 0, 0), "Pacific/Apia": utcAt(2011, 1, 1, 0, 0),
		"Asia/Kolkata": utcAt(2025, 1, 1, 0, 0), "America/St_Johns": utcAt(2025, 1, 1, 0, 0),
	}
	for zone, from := range zones {
		for _, at := range []string{"00:00", "00:30", "01:30", "02:30", "12:00", "23:00", "23:59"} {
			d := mustDaily(t, at, zone)
			checkOneRunEachDay(t, d, zone+" "+at, from)
		}
	}
}

// checkOneRunEachDay walks the runs of two years and compares each with the calendar of the zone.
func checkOneRunEachDay(t *testing.T, d *dailyAt, name string, from time.Time) {
	t.Helper()
	end := from.AddDate(2, 0, 0)
	day := from.In(d.zone)
	y, m, dd := day.Date()
	expected := time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) // the calendar date the next run is expected on, counting days in UTC arithmetic
	at := from
	runs := 0
	for at.Before(end) {
		run := d.next(at)
		if !run.After(at) {
			t.Fatalf("%s: the run after %v is %v", name, at, run)
		}
		ly, lm, ld := run.In(d.zone).Date()
		got := time.Date(ly, lm, ld, 0, 0, 0, 0, time.UTC)
		// A date the zone leaves out (its noon is on another date) has no run: the expected date moves on.
		for !existsOn(d.zone, expected) {
			expected = expected.AddDate(0, 0, 1)
		}
		if !got.Equal(expected) && (runs > 0 || !got.After(expected)) {
			t.Fatalf("%s: the run after %v is %v on %s, want a run on %s", name, at, run, got.Format("2006-01-02"), expected.Format("2006-01-02"))
		}
		expected = got.AddDate(0, 0, 1)
		at = run
		runs++
	}
	if runs < 700 {
		t.Errorf("%s: %d runs in two years", name, runs)
	}
}

// existsOn says whether the zone has a local noon on the calendar date.
func existsOn(zone *time.Location, date time.Time) bool {
	return sameDate(time.Date(date.Year(), date.Month(), date.Day(), 12, 0, 0, 0, zone).In(zone), date.Year(), date.Month(), date.Day())
}
