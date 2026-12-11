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
