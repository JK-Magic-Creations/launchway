package role

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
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
	s = openStorage(t, root, WithRetention(clk, DefaultRetention), WithTrustedClock())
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

// A mark that is not a time is not guessed at: the storage says the clock cannot be trusted.
func TestAMarkThatIsNotATimeIsRefused(t *testing.T) {
	root := storageRoot(t)
	if err := os.WriteFile(filepath.Join(root, highWaterFile), []byte("tomorrow\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitPath := testlib.NeedTool(t, "git")
	_, err := NewStorage(t.Context(), root, gitPath, execRunner{binary: gitPath}, WithRetention(clock.NewFake(time.Now()), DefaultRetention))
	if !errors.Is(err, ErrClock) {
		t.Fatalf("a mark that is not a time: %v, want ErrClock", err)
	}
}
