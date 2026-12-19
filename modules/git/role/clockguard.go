package role

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"
)

// What keeps a wrong clock from erasing a removed repository early.
//
// A removed repository is erased once the clock says it has been kept for the retention. A clock that jumps forward would make
// every entry look old at once, so the storage never trusts the clock alone:
//
//   - It keeps a high-water mark: the latest time it has trusted, written to .highwater and flushed (the file, then the directory).
//     A repository is dated with the larger of the clock and the mark, so a clock set back never dates an entry as older than the
//     entries before it.
//   - A sweep does nothing, and says ErrClock, when the clock is behind the mark (by more than ClockSlack) or behind the newest day
//     directory under .removed, and when it is more than ClockGap ahead of the mark. The server that has been off or idle for longer
//     than ClockGap has the operator say that the clock is right (WithTrustedClock, the flag -git-removed-trust-clock), which moves
//     the mark to the clock once.
//   - A day is erased only when it is past by the retention plus ClockGap. So a clock that is wrong by less than ClockGap, which the
//     check cannot see, still erases nothing before its retention is over; a wrong clock by more is seen and the sweep refuses.
//
// What this does not do: it cannot tell a true gap of more than ClockGap from a jump, so it refuses both until the operator says;
// and a clock that steps forward by less than ClockGap again and again, with a sweep between the steps, moves the mark with it.
// Refusing to erase is always safe: the repositories stay under .removed.
const (
	// ClockGap is the longest the clock may be ahead of the high-water mark without the operator's say, and the margin added to the
	// retention before a day is erased.
	ClockGap = 24 * time.Hour
	// ClockSlack is how far behind the mark the clock may be: clocks are corrected by small steps.
	ClockSlack = 5 * time.Minute

	highWaterFile = ".highwater"
	// markEvery is the least the mark moves between two writes of it, so deleting many repositories does not flush the file each time.
	markEvery = time.Minute
)

const osCreate = os.O_WRONLY | os.O_CREATE | os.O_TRUNC

func isNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// ErrClock is a clock the storage does not trust to date the removed repositories: the sweep does nothing.
var ErrClock = errors.New("role: the clock cannot be trusted to age the removed repositories, so none is erased")

// WithTrustedClock says the operator has checked the clock: the high-water mark is set to it when the storage opens, so a clock that
// is far ahead of the mark (a server that was off for days) is trusted again. It does not hide a clock behind the newest removed
// repository.
func WithTrustedClock() StorageOption { return func(s *Storage) { s.trust = true } }

// loadMark reads the high-water mark from the root, and with trust (or when there is none) sets it to the clock.
func (s *Storage) loadMark() error {
	if s.clk == nil {
		return nil
	}
	mark, ok, err := s.readMark()
	if err != nil {
		return err
	}
	now := s.clk.Now()
	s.mark, s.marked = mark, mark
	if !ok || s.trust {
		return s.writeMark(now)
	}
	return nil
}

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

// stamp is the time a repository moved aside is dated with: the clock, or the mark when the clock is behind it. The mark follows the
// clock, written at most once in markEvery.
func (s *Storage) stamp() (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clk.Now()
	if now.After(s.mark) {
		s.mark = now
	}
	if s.mark.Sub(s.marked) >= markEvery {
		if err := s.writeMarkLocked(); err != nil {
			return time.Time{}, err
		}
	}
	return s.mark, nil
}

func (s *Storage) writeMarkLocked() error { return s.writeMark(s.mark) }

// checkClock says whether the sweep may erase by the clock now: now is the clock, days the day directories under .removed.
func (s *Storage) checkClock(now time.Time, days []string) error {
	s.mu.Lock()
	mark, marked := s.mark, s.marked
	s.mu.Unlock()
	switch {
	case now.Before(mark.Add(-ClockSlack)):
		return fmt.Errorf("%w: the clock (%s) is behind the latest time it was trusted (%s)", ErrClock, now.UTC().Format(time.RFC3339), mark.UTC().Format(time.RFC3339))
	case now.Sub(mark) > ClockGap:
		return fmt.Errorf("%w: the clock (%s) is more than %s ahead of the latest time it was trusted (%s); if it is right, start with the trusted-clock setting",
			ErrClock, now.UTC().Format(time.RFC3339), ClockGap, mark.UTC().Format(time.RFC3339))
	}
	if len(days) > 0 {
		if newest, err := time.Parse(removedDay, days[len(days)-1]); err == nil && newest.After(now) {
			return fmt.Errorf("%w: a repository was removed on %s, which is after the clock (%s)", ErrClock, days[len(days)-1], now.UTC().Format(time.RFC3339))
		}
	}
	if now.Sub(marked) >= markEvery {
		s.mu.Lock()
		defer s.mu.Unlock()
		if now.After(s.mark) {
			s.mark = now
		}
		return s.writeMarkLocked()
	}
	return nil
}
