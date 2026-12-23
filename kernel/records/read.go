package records

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/canon"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Page sizes of a read.
const (
	DefaultPageSize = 50
	MaxPageSize     = 200
)

// ErrBadQuery means a query that names more than one of target, actor, kind and request.
var ErrBadQuery = errors.New("records: a query names at most one of target, actor, kind and request")

// ErrNoEntry means there is no entry of the Organization with the id, in the months that can be searched.
var ErrNoEntry = errors.New("records: no such entry")

// MaxMonths is the most months one read walks: the searchable months and the month after (Window ends a day after now). A read
// of a wider window is ErrBadWindow.
const MaxMonths = SearchableMonths + 1

// lastID is the highest id: the cursor of a month the page starts above.
func lastID() uuid.UUID { return uuid.Max }

// Position is where an entry stands in the order of the trail: the time the database began the transaction that wrote it, then
// its id. A page starts below a position.
type Position struct {
	At time.Time
	ID uuid.UUID
}

// Query asks for one page of the trail of an Organization, newest first by the time the ledger recorded each entry (the start
// of its transaction, by the database's clock), then by id. With none of Target, Actor, Kind and Request it is the whole trail;
// with one it is that thing's history, that principal's actions, that kind, or what one request wrote. It names at most one.
type Query struct {
	Target uuid.UUID
	Actor  uuid.UUID
	Kind   entry.Kind
	// Request is the id of a request (or of a job), in the form it was recorded in.
	Request string
	// From and Until bound the recording time, from included, until left out: Window gives them. The read walks the months between,
	// newest first, at most MaxMonths (ErrBadWindow otherwise, and when either is zero).
	From, Until time.Time
	// After is the position of the last entry of the page before (the Next of that page); nil starts at the newest.
	After *Position
	// Limit is the page size; zero means DefaultPageSize, and MaxPageSize is the most.
	Limit int32
}

// Page is one page of the trail, newest first.
type Page struct {
	// Rows are the entries, each as the entry.Row that was written, with the facts in canonical form again.
	Rows []entry.Row
	// Next is the After of the next page; nil when this page is the last. A page is full unless it is the last.
	Next *Position
	// SettledBefore is the time before which the entries are settled (tenancy.HoldToIndexes): an entry stamped before it is final
	// in order and membership; at or after it, one of a transaction still open may yet appear.
	SettledBefore time.Time
}

// List reads one page of the trail of the scope's Organization, in the transaction of the caller, and returns its rows.
func List(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, q Query) ([]entry.Row, error) {
	p, err := Read(ctx, tx, scope, q)
	return p.Rows, err
}

// Read reads one page of the trail of the scope's Organization, in the transaction of the caller. It walks the months of the
// window newest first, one statement for each month (so each statement reads one partition), each a walk of the index that holds
// the filter and the order, from the cursor down, for the rows the page still needs and one more; it stops when it has them. So a
// page reads at most (Limit + 1) rows from each month it walks, and walks at most the months of the window.
func Read(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, q Query) (Page, error) {
	if err := entry.InTransaction(ctx, tx, scope); err != nil {
		return Page{}, err
	}
	if set(q.Target != uuid.Nil, q.Actor != uuid.Nil, q.Kind != "", q.Request != "") > 1 {
		return Page{}, ErrBadQuery
	}
	limit := int32(DefaultPageSize)
	if q.Limit > 0 {
		limit = min(q.Limit, MaxPageSize)
	}
	months := Months(q.From, q.Until, q.After)
	if q.From.IsZero() || q.Until.IsZero() || len(months) > MaxMonths {
		return Page{}, ErrBadWindow
	}
	settled, err := tenancy.HoldToIndexes(ctx, tx)
	if err != nil {
		return Page{}, err
	}
	month := monthReader(ctx, recordsdb.New(tx), scope.Organization().ID(), q)
	var rows []recordsdb.ListEntriesRow
	for need, i := limit+1, 0; need > 0 && i < len(months); i++ {
		got, merr := month(months[i], need)
		if merr != nil {
			return Page{}, merr
		}
		rows = append(rows, got...)
		for range got { // a month's statement returns at most need rows
			need--
		}
	}
	var next *Position
	if len(rows) > int(limit) {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		next = &Position{At: last.TxnAt.UTC(), ID: last.ID}
	}
	out, err := rowsOf(rows)
	return Page{Rows: out, Next: next, SettledBefore: settled}, err
}

// Month is the part of a window in one month of the ledger, and the cursor a read of it starts below.
type Month struct {
	From, Until time.Time
	Cursor      Position
}

// Months are the months of the window from..until, newest first, each cut to the window, starting at the month of the cursor
// when there is one. The cursor of the month it is in is the cursor itself; of every month below, the end of that month.
func Months(from, until time.Time, after *Position) []Month {
	var out []Month
	top := until
	if after != nil && after.At.Before(top) {
		top = after.At.Add(time.Microsecond) // the database keeps microseconds
	}
	for start := monthOf(top.Add(-time.Nanosecond)); top.After(from); start = start.AddDate(0, -1, 0) {
		m := Month{From: maxTime(start, from), Until: top, Cursor: Position{At: top, ID: lastID()}}
		if after != nil && !after.At.Before(m.From) && after.At.Before(m.Until) {
			m.Cursor = *after
		}
		out = append(out, m)
		top = start
	}
	return out
}

func monthOf(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// monthReader returns the statement for one month of the query's filter: the rows of the month below its cursor, at most n.
func monthReader(ctx context.Context, db *recordsdb.Queries, org uuid.UUID, q Query) func(Month, int32) ([]recordsdb.ListEntriesRow, error) {
	switch {
	case q.Target != uuid.Nil:
		return func(m Month, n int32) ([]recordsdb.ListEntriesRow, error) {
			rows, err := db.ListEntriesOfTarget(ctx, recordsdb.ListEntriesOfTargetParams{OrgID: org, TargetID: q.Target, FromAt: m.From, UntilAt: m.Until, CursorAt: m.Cursor.At, CursorID: m.Cursor.ID, PageSize: n})
			return converted(rows, func(r recordsdb.ListEntriesOfTargetRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) }), err
		}
	case q.Actor != uuid.Nil:
		return func(m Month, n int32) ([]recordsdb.ListEntriesRow, error) {
			rows, err := db.ListEntriesOfActor(ctx, recordsdb.ListEntriesOfActorParams{OrgID: org, ActorRef: q.Actor, FromAt: m.From, UntilAt: m.Until, CursorAt: m.Cursor.At, CursorID: m.Cursor.ID, PageSize: n})
			return converted(rows, func(r recordsdb.ListEntriesOfActorRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) }), err
		}
	case q.Kind != "":
		return func(m Month, n int32) ([]recordsdb.ListEntriesRow, error) {
			rows, err := db.ListEntriesOfKind(ctx, recordsdb.ListEntriesOfKindParams{OrgID: org, Topic: string(q.Kind), FromAt: m.From, UntilAt: m.Until, CursorAt: m.Cursor.At, CursorID: m.Cursor.ID, PageSize: n})
			return converted(rows, func(r recordsdb.ListEntriesOfKindRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) }), err
		}
	case q.Request != "":
		return func(m Month, n int32) ([]recordsdb.ListEntriesRow, error) {
			rows, err := db.ListEntriesOfRequest(ctx, recordsdb.ListEntriesOfRequestParams{OrgID: org, Request: q.Request, FromAt: m.From, UntilAt: m.Until, CursorAt: m.Cursor.At, CursorID: m.Cursor.ID, PageSize: n})
			return converted(rows, func(r recordsdb.ListEntriesOfRequestRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) }), err
		}
	}
	return func(m Month, n int32) ([]recordsdb.ListEntriesRow, error) {
		return db.ListEntries(ctx, recordsdb.ListEntriesParams{OrgID: org, FromAt: m.From, UntilAt: m.Until, CursorAt: m.Cursor.At, CursorID: m.Cursor.ID, PageSize: n})
	}
}

func converted[R any](rows []R, conv func(R) recordsdb.ListEntriesRow) []recordsdb.ListEntriesRow {
	out := make([]recordsdb.ListEntriesRow, len(rows))
	for i, r := range rows {
		out[i] = conv(r)
	}
	return out
}

func set(named ...bool) int {
	n := 0
	for _, b := range named {
		if b {
			n++
		}
	}
	return n
}

// Get reads one entry of the scope's Organization by its id, in the transaction of the caller, in the window from..until
// (SearchWindow gives it): one statement that probes the primary key of each month of the window. Nothing about the month is
// worked out from the id. ErrNoEntry when no month of the window holds it.
func Get(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, from, until time.Time) (entry.Row, error) {
	if err := entry.InTransaction(ctx, tx, scope); err != nil {
		return entry.Row{}, err
	}
	if from.IsZero() || !until.After(from) || len(Months(from, until, nil)) > MaxMonths {
		return entry.Row{}, ErrBadWindow
	}
	if _, err := tenancy.HoldToIndexes(ctx, tx); err != nil {
		return entry.Row{}, err
	}
	r, err := recordsdb.New(tx).GetEntry(ctx, recordsdb.GetEntryParams{OrgID: scope.Organization().ID(), ID: id, FromAt: from, UntilAt: until})
	if tenancy.IsNoRows(err) {
		return entry.Row{}, ErrNoEntry
	}
	if err != nil {
		return entry.Row{}, err
	}
	rows, err := rowsOf([]recordsdb.ListEntriesRow{recordsdb.ListEntriesRow(r)})
	if err != nil {
		return entry.Row{}, err
	}
	return rows[0], nil
}

// rowsOf turns what the database gave back into entries.
func rowsOf(rows []recordsdb.ListEntriesRow) ([]entry.Row, error) {
	out := make([]entry.Row, 0, len(rows))
	for _, r := range rows {
		facts, err := canon.FromJSON([]byte(r.Facts))
		if err != nil {
			return nil, err
		}
		row := entry.Row{
			OrgID: r.OrgID, ID: r.ID, TxnAt: r.TxnAt.UTC(), At: r.HappenedAt.UTC(), Kind: entry.Kind(r.Topic), Outcome: entry.Outcome(r.Outcome),
			Actor:  entry.Actor{Kind: entry.ActorKind(r.ActorKind), Via: r.Via},
			Target: entry.Ref{Kind: r.TargetTopic, ID: r.TargetID}, Facts: facts, PrivateCommit: r.PrivateCommit, Sum: r.EntrySum,
		}
		if r.ActorRef != nil {
			row.Actor.Ref = *r.ActorRef
		}
		if r.DelegationRef != nil {
			row.Actor.Delegation = *r.DelegationRef
		}
		if r.OnBehalfRef != nil {
			row.Actor.OnBehalfOf = *r.OnBehalfRef
		}
		if r.TokenRef != nil {
			row.Actor.TokenRef = *r.TokenRef
		}
		if r.Operation != nil {
			row.Operation = *r.Operation
		}
		if r.Request != nil {
			row.Request = *r.Request
		}
		out = append(out, row)
	}
	return out, nil
}

// DeclaredKind is the kind a reader names in text (a filter of a search), when a part declared it in the registry; a kind nobody
// declared names no entry, and is not one.
func DeclaredKind(reg *entry.Registry, text string) (entry.Kind, bool) {
	k := entry.Kind(text)
	if _, ok := reg.Lookup(k); !ok {
		return "", false
	}
	return k, true
}
