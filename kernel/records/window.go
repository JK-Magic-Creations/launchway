package records

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// SearchableMonths is how many months of the trail can be searched: the month the clock is in and the twelve before it. Older
// months are archived (records policy: thirteen months searchable, the rest kept in the archive) and are read by an export, never
// by a search; the archive and the export are not built yet.
const SearchableMonths = 13

// skew is how far the time of an entry's id (the writer's clock) may be ahead of the start of its transaction (the database's
// clock): the bound a read by id puts on the months it looks in.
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
// after now. A from before the first searchable moment is ErrArchived, whatever until says: the answer would leave out what is
// archived, and a reader must not take that for a month in which nothing happened.
func Window(now, from, until time.Time) (time.Time, time.Time, error) {
	start := SearchableFrom(now)
	if from.IsZero() {
		from = start
	}
	if until.IsZero() {
		until = now.UTC().Add(skew)
	}
	switch {
	case from.Before(start):
		return time.Time{}, time.Time{}, ErrArchived
	case !until.After(from):
		return time.Time{}, time.Time{}, ErrBadWindow
	}
	return from.UTC(), until.UTC(), nil
}

// EntryWindow is the window in which the entry with the id can be, at now: from the first searchable moment to a day after the
// time of the id (no transaction that wrote an entry began after the entry's id was made, give or take the clocks). An id that is
// not a UUIDv7 names no entry (ErrNoEntry); one made before the first searchable moment names an archived entry (ErrArchived).
func EntryWindow(now time.Time, id uuid.UUID) (time.Time, time.Time, error) {
	made, ok := idTime(id)
	if !ok {
		return time.Time{}, time.Time{}, ErrNoEntry
	}
	start := SearchableFrom(now)
	until := made.Add(skew)
	if !until.After(start) {
		return time.Time{}, time.Time{}, ErrArchived
	}
	return start, until, nil
}
