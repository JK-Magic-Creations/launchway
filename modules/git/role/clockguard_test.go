package role

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// removeOne makes a repository and removes it, so there is one entry under .removed.
func removeOne(t *testing.T, s *Storage) {
	t.Helper()
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(t.Context(), org, repo); err != nil {
		t.Fatal(err)
	}
}

// A clock that is behind the latest time the storage trusted, or behind the newest removal, erases nothing and says why.
func TestAClockBehindWhatTheStorageTrustedOrBehindTheNewestRemovalErasesNothingAndSaysSo(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	s := newStorageWith(t, WithRetention(clk, DefaultRetention))
	removeOne(t, s)
	elapse(t, s, clk, DefaultRetention+ClockGap+3*24*time.Hour) // everything is old enough, by this clock
	clk.Set(clk.Now().Add(-2 * time.Hour))
	if _, err := s.SweepRemoved(10); !errors.Is(err, ErrClock) {
		t.Fatalf("a clock set back past the slack: %v, want ErrClock", err)
	}
	if got := removedEntries(t, s); len(got) != 1 {
		t.Fatalf("a clock that is behind erased: %v left", got)
	}
	// The mark is where the clock should be; a newest removal dated after the clock is the other sign.
	clk.Set(clk.Now().Add(2 * time.Hour))
	if err := os.MkdirAll(filepath.Join(s.root, ".removed", "2099-01-01"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SweepRemoved(10); !errors.Is(err, ErrClock) {
		t.Fatalf("a removal dated after the clock: %v, want ErrClock", err)
	}
	if got := removedEntries(t, s); len(got) != 1 {
		t.Fatalf("a removal dated after the clock erased: %v left", got)
	}
}

// A clock far ahead of the last time the storage trusted it (it was off for days, or the clock jumped) erases nothing until the
// operator says the clock is right.
func TestAClockFarAheadOfWhatTheStorageTrustedErasesNothingUntilTheOperatorTrustsIt(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	root := storageRoot(t)
	s := openStorage(t, root, WithRetention(clk, DefaultRetention))
	removeOne(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	clk.Advance(400 * 24 * time.Hour)
	s = openStorage(t, root, WithRetention(clk, DefaultRetention))
	if err := s.Sweep(); !errors.Is(err, ErrClock) {
		t.Fatalf("a sweep after a jump of a year: %v, want ErrClock", err)
	}
	if got := removedEntries(t, s); len(got) != 1 {
		t.Fatalf("a jump erased: %v left", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openStorage(t, root, WithRetention(clk, DefaultRetention), WithTrustedClock(today(clk)))
	if err := s.Sweep(); err != nil {
		t.Fatal(err)
	}
	if got := removedEntries(t, s); len(got) != 0 {
		t.Fatalf("the operator trusted the clock and %v is left", got)
	}
}

// A day is erased only when the whole day, the retention and the clock gap are past: a clock wrong by less than the gap, which the
// check cannot see, erases nothing before the retention is over.
func TestADayIsErasedOnlyWhenItsWholeDayThePeriodAndTheGapHavePast(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 23, 0, 0, 0, time.UTC))
	s := newStorageWith(t, WithRetention(clk, DefaultRetention))
	removeOne(t, s)
	// The retention and the gap have run by the clock's own count, but the day is not over yet.
	elapse(t, s, clk, DefaultRetention+ClockGap-time.Minute)
	if _, err := s.SweepRemoved(10); err != nil || len(removedEntries(t, s)) != 1 {
		t.Fatalf("the period and the gap, the day not done: %v, %v", err, removedEntries(t, s))
	}
	elapse(t, s, clk, 2*time.Minute)
	if _, err := s.SweepRemoved(10); err != nil || len(removedEntries(t, s)) != 1 {
		t.Fatalf("a day dated to its end is not erased by the period and the gap alone: %v, %v", err, removedEntries(t, s))
	}
	elapse(t, s, clk, 25*time.Hour)
	if _, err := s.SweepRemoved(10); err != nil || len(removedEntries(t, s)) != 0 {
		t.Fatalf("after the day, the period and the gap: %v, %v", err, removedEntries(t, s))
	}
	if left, err := os.ReadDir(filepath.Join(s.root, ".removed")); err != nil || len(left) != 0 {
		t.Fatalf("the empty day was left: %v, %v", left, err)
	}
}

// A repository removed while the clock is set back is dated by the latest time the storage trusted, never earlier, so it is not
// erased early when the clock is put right.
func TestARepositoryRemovedWhileTheClockIsSetBackIsDatedByTheMark(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC))
	s := newStorageWith(t, WithRetention(clk, DefaultRetention))
	removeOne(t, s)
	clk.Set(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)) // nine days back
	removeOne(t, s)
	days, err := os.ReadDir(filepath.Join(s.root, ".removed"))
	if err != nil || len(days) != 1 || days[0].Name() != "2027-03-10" {
		t.Fatalf("the day directories after a removal with the clock set back: %v, %v, want only 2027-03-10", days, err)
	}
}

// The mark is written whole and flushed (the file, then the directory it is in), and is kept across a restart: a clock found behind
// it is not trusted.
func TestTheMarkIsFlushedAndKeptAcrossARestart(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	root := storageRoot(t)
	f := &flushes{}
	s := openStorage(t, root, WithRetention(clk, DefaultRetention), func(s *Storage) { s.syncer = f.sync })
	f.reset()
	clk.Advance(time.Hour)
	removeOne(t, s)
	flushed := f.reset()
	for _, want := range []string{highWaterFile + ".tmp", "."} {
		if !slices.Contains(flushed, want) {
			t.Fatalf("the mark was written without flushing %s: %v", want, flushed)
		}
	}
	if b, err := os.ReadFile(filepath.Clean(filepath.Join(root, highWaterFile))); err != nil || string(b) != strconv.FormatInt(clk.Now().Unix(), 10)+"\n" {
		t.Fatalf("the mark on disk is %q, %v, want the clock", b, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	clk.Set(clk.Now().Add(-3 * time.Hour))
	s = openStorage(t, root, WithRetention(clk, DefaultRetention))
	if _, err := s.SweepRemoved(10); !errors.Is(err, ErrClock) {
		t.Fatalf("a restart with the clock behind the mark kept in the root: %v, want ErrClock", err)
	}
	// The mark that was kept is what the clock is measured against: a little past it is trusted, which a mark lost would not allow.
	clk.Set(clk.Now().Add(4 * time.Hour))
	if _, err := s.SweepRemoved(10); err != nil {
		t.Fatalf("a clock an hour past the mark kept in the root: %v", err)
	}
}

// today is the date the operator names to trust the clock: today's, in UTC.
func today(clk clock.Clock) string { return clk.Now().UTC().Format(time.DateOnly) }

// reopen closes the storage and opens the same root again, as a restart does.
func reopen(t *testing.T, s *Storage, opts ...StorageOption) *Storage {
	t.Helper()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return openStorage(t, s.root, opts...)
}

// A mark that is not a time does not stop the server and is not guessed at: it opens, the sweep refuses, and the operator's trust
// for today writes the mark again.
func TestAMarkThatIsNotATimeOpensTheStorageButNoSweepErases(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	s := newStorageWith(t, WithRetention(clk, DefaultRetention))
	removeOne(t, s)
	if err := os.WriteFile(filepath.Join(s.root, highWaterFile), []byte("tomorrow\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s = reopen(t, s, WithRetention(clk, DefaultRetention))
	elapse(t, s, clk, DefaultRetention+ClockGap+3*24*time.Hour)
	if _, err := s.SweepRemoved(10); !errors.Is(err, ErrClock) || len(removedEntries(t, s)) != 1 {
		t.Fatalf("a sweep on a mark that is not a time: %v, %v", err, removedEntries(t, s))
	}
	s = reopen(t, s, WithRetention(clk, DefaultRetention), WithTrustedClock(today(clk)))
	if b, err := os.ReadFile(filepath.Clean(filepath.Join(s.root, highWaterFile))); err != nil || string(b) != strconv.FormatInt(clk.Now().Unix(), 10)+"\n" {
		t.Fatalf("the trust did not rewrite the mark: %q, %v", b, err)
	}
	if _, err := s.SweepRemoved(10); err != nil || len(removedEntries(t, s)) != 0 {
		t.Fatalf("a sweep after the operator's trust: %v, %v", err, removedEntries(t, s))
	}
}

// A mark that is missing from a root that has removed repositories is not trusted: the clock could be anything. A root with nothing
// removed has nothing to erase early, so there the clock sets the mark.
func TestAMissingMarkOnARootWithRemovalsIsNotTrustedButOnAnEmptyOneIs(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	empty := newStorageWith(t, WithRetention(clk, DefaultRetention))
	if err := os.Remove(filepath.Join(empty.root, highWaterFile)); err != nil {
		t.Fatal(err)
	}
	empty = reopen(t, empty, WithRetention(clk, DefaultRetention))
	if _, err := empty.SweepRemoved(10); err != nil {
		t.Fatalf("a missing mark on a root with nothing removed: %v", err)
	}
	s := newStorageWith(t, WithRetention(clk, DefaultRetention))
	removeOne(t, s)
	if err := os.Remove(filepath.Join(s.root, highWaterFile)); err != nil {
		t.Fatal(err)
	}
	clk.Advance(30 * 24 * time.Hour) // the root was restored a month on: the clock cannot be checked against anything
	s = reopen(t, s, WithRetention(clk, DefaultRetention))
	if _, err := s.SweepRemoved(10); !errors.Is(err, ErrClock) || len(removedEntries(t, s)) != 1 {
		t.Fatalf("a sweep with the mark lost: %v, %v", err, removedEntries(t, s))
	}
}

// The operator's trust names a date, and holds only on that day: left in a manifest it does nothing, and says so.
func TestTheTrustOfTheClockHoldsOnlyOnTheDateItNames(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	s := newStorageWith(t, WithRetention(clk, DefaultRetention))
	removeOne(t, s)
	clk.Advance(30 * 24 * time.Hour)
	s = reopen(t, s, WithRetention(clk, DefaultRetention), WithTrustedClock("2027-03-01"))
	if w := s.Warnings(); len(w) != 1 {
		t.Fatalf("warnings %v, want one that says the date is not today", w)
	}
	if _, err := s.SweepRemoved(10); !errors.Is(err, ErrClock) || len(removedEntries(t, s)) != 1 {
		t.Fatalf("a trust of another day: %v, %v", err, removedEntries(t, s))
	}
	s = reopen(t, s, WithRetention(clk, DefaultRetention), WithTrustedClock(today(clk)))
	if w := s.Warnings(); len(w) != 0 {
		t.Fatalf("warnings %v for today's date", w)
	}
	if _, err := s.SweepRemoved(10); err != nil || len(removedEntries(t, s)) != 0 {
		t.Fatalf("a trust of today: %v, %v", err, removedEntries(t, s))
	}
}

// stepClock reads a wall clock that is stepped forward at will and counts elapsed time on its own, as a machine's clock does with
// its monotonic reading.
type stepClock struct {
	*clock.Fake
	elapsed time.Duration
}

func (c *stepClock) Since(time.Time) time.Duration { return c.elapsed }

// A clock stepped forward by less than the gap, again and again, does not carry the mark with it: the mark moves only as far as the
// process's own count, so the steps add up to a clock too far ahead.
func TestAClockSteppedForwardAgainAndAgainDoesNotCarryTheMark(t *testing.T) {
	c := &stepClock{Fake: clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))}
	s := newStorageWith(t, WithRetention(c, DefaultRetention))
	removeOne(t, s)
	for range 3 {
		c.Advance(20 * time.Hour) // a step of the wall clock; the process counted a minute
		c.elapsed += time.Minute
		if _, err := s.stamp(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SweepRemoved(10); !errors.Is(err, ErrClock) || len(removedEntries(t, s)) != 1 {
		t.Fatalf("a sweep after three steps of 20 hours: %v, %v", err, removedEntries(t, s))
	}
}

// With the mark missing, anything under .removed makes the clock untrusted, not only a name that parses as a day: more than the scan
// bound of other entries cannot hide the days behind them.
func TestAMissingMarkIsNotTrustedWhenManyEntriesHideTheDays(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	s := newStorageWith(t, WithRetention(clk, DefaultRetention))
	for i := range removedScan + 1 {
		if err := os.Mkdir(filepath.Join(s.root, ".removed", fmt.Sprintf("a-%05d", i)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(s.root, highWaterFile)); err != nil {
		t.Fatal(err)
	}
	s = reopen(t, s, WithRetention(clk, DefaultRetention))
	if _, err := s.SweepRemoved(10); !errors.Is(err, ErrClock) {
		t.Fatalf("a sweep with the mark lost and entries under .removed: %v, want ErrClock", err)
	}
}
