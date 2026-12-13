package records

import (
	"errors"
	"time"
)

// SearchableMonths is how many months of the trail can be searched: the month the clock is in and the twelve before it. Older
// months are archived (records policy: thirteen months searchable, the rest kept in the archive) and are read by an export, never
// by a search; the archive and the export are not built yet.
const SearchableMonths = 13

// skew is how far the database's clock, which gives each entry its recording time, may be ahead of the server's: a window ends
// at most this long after the server's now, so it holds at most the months of the searchable window and the month after.
const skew = 24 * time.Hour

// The refusals of a window.
var (
	// ErrArchived means a window that starts before the first month that can be searched, or an entry older than that.
	ErrArchived = errors.New("records: the months asked for are archived and are not searched")
	// ErrBadWindow means a window that ends where it starts or before.
	ErrBadWindow = errors.New("records: the window ends before it starts")
)

// SearchableFrom is the first moment of the first month that can be searched at now: the first day, in UTC, of the month twelve
// months before the month of now.
func SearchableFrom(now time.Time) time.Time {
	now = now.UTC()
	return time.Date(now.Year(), now.Month()-(SearchableMonths-1), 1, 0, 0, 0, 0, time.UTC)
}

// Window is the window of a search at now: from and until as asked, or, where one is zero, the first searchable moment and a day
// after now; an until later than a day after now is cut to it (nothing is recorded later), so a read walks at most
// SearchableMonths + 1 months. A from before the first searchable moment is ErrArchived, whatever until says: the answer would leave out what is
// archived, and a reader must not take that for a month in which nothing happened.
func Window(now, from, until time.Time) (time.Time, time.Time, error) {
	start := SearchableFrom(now)
	if from.IsZero() {
		from = start
	}
	if until.IsZero() {
		until = now.UTC().Add(skew)
	}
	if limit := now.UTC().Add(skew); until.After(limit) {
		until = limit
	}
	switch {
	case from.Before(start):
		return time.Time{}, time.Time{}, ErrArchived
	case !until.After(from):
		return time.Time{}, time.Time{}, ErrBadWindow
	}
	return from.UTC(), until.UTC(), nil
}

// SearchWindow is the whole window that can be searched at now: from the first searchable moment to a day after now. A read of
// one entry by its id probes each month of it.
func SearchWindow(now time.Time) (time.Time, time.Time) {
	return SearchableFrom(now), now.UTC().Add(skew)
}
