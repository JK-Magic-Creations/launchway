package role

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What keeps a wrong clock from erasing a removed repository early.
//
// A removed repository is erased once the clock says it has been kept for the retention. A clock that jumps forward would make
// every entry look old at once, so the storage never trusts the clock alone:
//
//   - It keeps a high-water mark: the latest time it trusted, written to .highwater and flushed (the file, then the directory).
//     A repository is dated with the larger of the clock and the mark, so a clock set back never dates an entry as older.
//   - Inside one process the mark moves forward by no more than the time that has passed on the process's own count (the clock's
//     Since, which the machine's clock counts on a monotonic reading) plus ClockSlack, so a clock that is stepped forward again and
//     again cannot carry the mark with it. Only a restart can move it further, and a restart goes through the checks below.
//   - A sweep does nothing, and says ErrClock, when the clock is behind the mark (by more than ClockSlack) or behind the newest day
//     directory under .removed, when it is more than ClockGap ahead of the mark, and when the mark could not be trusted at open.
//   - The mark cannot be trusted at open when the file is missing and .removed holds a day directory (the root was restored or the
//     file lost: the mark is then the end of the newest day, and the operator says the clock is right), and when the file is not a
//     time. A root with an empty .removed has nothing to erase early, so a missing mark there is set from the clock.
//   - The operator says the clock is right with WithTrustedClock, which names today's date in UTC: it takes effect only on that day,
//     so a setting left in a manifest does not trust the clock for good. It moves the mark to the clock.
//   - A day is erased only when it is past by the retention plus ClockGap, so a clock that is wrong by less than ClockGap, which the
//     check cannot see, still erases nothing before its retention is over.
//
// Refusing to erase is always safe: the repositories stay under .removed.
const (
	// ClockGap is the longest the clock may be ahead of the high-water mark without the operator's say, and the margin added to the
	// retention before a day is erased.
	ClockGap = 24 * time.Hour
	// ClockSlack is how far behind the mark the clock may be: clocks are corrected by small steps. It is also the slack the mark may
	// move ahead of the process's own count.
	ClockSlack = 5 * time.Minute

	highWaterFile = ".highwater"
	// markEvery is the least the mark moves between two writes of it, so deleting many repositories does not flush the file each time.
	markEvery = time.Minute
)

const osCreate = os.O_WRONLY | os.O_CREATE | os.O_TRUNC

func isNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// ErrClock is a clock the storage does not trust to date the removed repositories: the sweep does nothing.
var ErrClock = errors.New("role: the clock cannot be trusted to age the removed repositories, so none is erased")

// WithTrustedClock says the operator has checked the clock, on the given UTC date (YYYY-MM-DD): when the storage opens on that day
// the mark is set to the clock, so a clock far ahead of the mark, a missing mark or a mark that is not a time are trusted again. On
// any other day it is ignored, and Warnings says so. It does not hide a clock behind the newest removed repository.
func WithTrustedClock(date string) StorageOption { return func(s *Storage) { s.trustDate = date } }

// Warnings are what the storage found when it opened that the operator should read: a trust date that is not today's.
func (s *Storage) Warnings() []string { return slices.Clone(s.warnings) }

// loadMark reads the high-water mark from the root and decides whether the clock may be trusted at open.
func (s *Storage) loadMark() error {
	if s.clk == nil {
		return nil
	}
	now := s.clk.Now()
	s.openedAt, s.openedMark = now, time.Time{}
	trust := false
	if s.trustDate != "" {
		if s.trustDate == now.UTC().Format(removedDay) {
			trust = true
		} else {
			s.warnings = append(s.warnings, fmt.Sprintf("the trusted-clock setting names %s, which is not today (%s in UTC), so it is ignored", s.trustDate, now.UTC().Format(removedDay)))
		}
	}
	mark, ok, rerr := s.readMark()
	newest, hasDays, err := s.newestDay()
	if err != nil {
		return err
	}
	switch {
	case trust:
		return s.openAt(now)
	case rerr == nil && ok:
		s.mark, s.marked, s.openedMark = mark, mark, mark
		return nil
	case rerr == nil && !hasDays:
		return s.openAt(now) // a root with nothing under .removed has nothing to erase early
	}
	// The mark is missing with removals under .removed, or not a time: it is the end of the newest day, and the sweep refuses.
	why := "the high-water mark is missing and repositories were removed before"
	if rerr != nil {
		why = "the high-water mark is not a time"
	}
	s.mark, s.marked, s.openedMark = newest, newest, newest
	s.untrusted = fmt.Errorf("%w: %s; once the clock is checked, start with the trusted-clock setting for today", ErrClock, why)
	return nil
}

// openAt sets the mark to mark at open (written), and trusts the clock.
func (s *Storage) openAt(mark time.Time) error {
	s.mark, s.openedMark = time.Time{}, mark
	if err := s.writeMark(mark); err != nil {
		return err
	}
	s.untrusted = nil
	return nil
}

// newestDay is the end of the newest day directory under .removed among the first removedScan names, and whether .removed holds
// anything at all: one name of any kind is enough, so many entries that are no day cannot hide the days behind them.
func (s *Storage) newestDay() (end time.Time, found bool, err error) {
	names, err := s.readDir(".removed", removedScan)
	if err != nil && !isNotExist(err) {
		return time.Time{}, false, err
	}
	end = time.Unix(0, 0)
	for _, n := range names {
		if d, perr := time.Parse(removedDay, n); perr == nil && d.AddDate(0, 0, 1).After(end) {
			end = d.AddDate(0, 0, 1)
		}
	}
	return end, len(names) > 0, nil
}

// readMark reads the mark: its time, whether the file was there, and an error when it is not a time.
func (s *Storage) readMark() (time.Time, bool, error) {
	f, err := s.dirs.Open(highWaterFile)
	if err != nil {
		if isNotExist(err) {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, fmt.Errorf("role: read the high-water mark: %w", err)
	}
	b, rerr := io.ReadAll(io.LimitReader(f, 64))
	if cerr := f.Close(); rerr == nil {
		rerr = cerr
	}
	if rerr != nil {
		return time.Time{}, false, fmt.Errorf("role: read the high-water mark: %w", rerr)
	}
	secs, perr := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if perr != nil || secs < 0 {
		return time.Time{}, false, fmt.Errorf("%w: the high-water mark is not a time", ErrClock)
	}
	return time.Unix(secs, 0), true, nil
}

// writeMark sets the mark to t (never backward) and flushes it: the file is written whole beside the old one, flushed, renamed over
// it, and the directory flushed.
func (s *Storage) writeMark(t time.Time) error {
	if t.Before(s.mark) {
		t = s.mark
	}
	tmp := highWaterFile + ".tmp"
	f, err := s.dirs.OpenFile(tmp, osCreate, 0o600)
	if err != nil {
		return fmt.Errorf("role: write the high-water mark: %w", err)
	}
	_, werr := io.WriteString(f, strconv.FormatInt(t.Unix(), 10)+"\n")
	if err = errors.Join(werr, s.syncFile(f, tmp), f.Close()); err != nil {
		return fmt.Errorf("role: write the high-water mark: %w", err)
	}
	if err = s.dirs.Rename(tmp, highWaterFile); err != nil {
		return fmt.Errorf("role: write the high-water mark: %w", err)
	}
	if err = s.syncPath("."); err != nil {
		return err
	}
	s.mark, s.marked = t, t
	return nil
}

// syncFile flushes a file just written, through the same seam as every other flush.
func (s *Storage) syncFile(f *os.File, rel string) error {
	if s.syncer != nil {
		return s.syncer(rel)
	}
	return f.Sync()
}

// advance moves the mark toward now, by no more than the time the process has counted since it opened, plus the slack, from the mark
// it opened with. s.mu is held.
func (s *Storage) advance(now time.Time) {
	limit := s.openedMark.Add(s.clk.Since(s.openedAt) + ClockSlack)
	if now.After(limit) {
		now = limit
	}
	if now.After(s.mark) {
		s.mark = now
	}
}

// stamp is the time a repository moved aside is dated with: the clock, or the mark when the clock is behind it. The mark follows the
// clock, written at most once in markEvery.
func (s *Storage) stamp() (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clk.Now()
	s.advance(now)
	if s.mark.Sub(s.marked) >= markEvery {
		if err := s.writeMark(s.mark); err != nil {
			return time.Time{}, err
		}
	}
	if now.After(s.mark) {
		return now, nil
	}
	return s.mark, nil
}

// checkClock says whether the sweep may erase by the clock now: now is the clock, days the day directories under .removed.
func (s *Storage) checkClock(now time.Time, days []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.untrusted != nil {
		return s.untrusted
	}
	switch {
	case now.Before(s.mark.Add(-ClockSlack)):
		return fmt.Errorf("%w: the clock (%s) is behind the latest time it was trusted (%s)", ErrClock, now.UTC().Format(time.RFC3339), s.mark.UTC().Format(time.RFC3339))
	case now.Sub(s.mark) > ClockGap:
		return fmt.Errorf("%w: the clock (%s) is more than %s ahead of the latest time it was trusted (%s); if it is right, start with the trusted-clock setting for today",
			ErrClock, now.UTC().Format(time.RFC3339), ClockGap, s.mark.UTC().Format(time.RFC3339))
	}
	if len(days) > 0 {
		if newest, err := time.Parse(removedDay, days[len(days)-1]); err == nil && newest.After(now) {
			return fmt.Errorf("%w: a repository was removed on %s, which is after the clock (%s)", ErrClock, days[len(days)-1], now.UTC().Format(time.RFC3339))
		}
	}
	s.advance(now)
	if s.mark.Sub(s.marked) >= markEvery {
		return s.writeMark(s.mark)
	}
	return nil
}
