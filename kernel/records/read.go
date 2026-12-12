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

// Page sizes of List.
const (
	DefaultPageSize = 50
	MaxPageSize     = 200
)

// ErrBadQuery means a query that names more than one of target, actor and kind.
var ErrBadQuery = errors.New("records: a query names at most one of target, actor and kind")

// earliest, latest and lastID are the bounds a query has when it names none: wide enough to hold any entry.
func earliest() time.Time { return time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC) }
func latest() time.Time   { return time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC) }
func lastID() uuid.UUID   { return uuid.MustParse("ffffffff-ffff-ffff-ffff-ffffffffffff") }

// Query asks for one page of the trail of an Organization, newest first. With none of Target, Actor and Kind it is the whole
// trail; with one it is that thing's history, that principal's actions or that kind.
type Query struct {
	Target uuid.UUID
	Actor  uuid.UUID
	Kind   entry.Kind
	// From and Until bound the time the database says the writing transaction began (zero means no bound). They are what lets the
	// database leave out the months that cannot hold an answer.
	From, Until time.Time
	// Before is the id of the last entry of the page before; zero starts at the newest.
	Before uuid.UUID
	// Limit is the page size; zero means DefaultPageSize, and MaxPageSize is the most.
	Limit int32
}

// List reads one page of the trail of the scope's Organization, in the transaction of the caller. Each row comes back as the
// entry.Row that was written, with the facts in canonical form again.
func List(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, q Query) ([]entry.Row, error) {
	if err := entry.InTransaction(ctx, tx, scope); err != nil {
		return nil, err
	}
	if set(q.Target, q.Actor, q.Kind) > 1 {
		return nil, ErrBadQuery
	}
	b := bounds(q)
	b.org = scope.Organization().ID()
	db := recordsdb.New(tx)
	var rows []recordsdb.ListEntriesRow
	var err error
	switch {
	case q.Target != uuid.Nil:
		rows, err = ofTarget(ctx, db, b, q.Target)
	case q.Actor != uuid.Nil:
		rows, err = ofActor(ctx, db, b, q.Actor)
	case q.Kind != "":
		rows, err = ofKind(ctx, db, b, q.Kind)
	default:
		rows, err = db.ListEntries(ctx, recordsdb.ListEntriesParams{OrgID: b.org, BeforeID: b.before, FromAt: b.from, UntilAt: b.until, PageSize: b.limit})
	}
	if err != nil {
		return nil, err
	}
	return rowsOf(rows)
}

// window is the bounds of a page with their defaults filled in.
type window struct {
	org         uuid.UUID
	before      uuid.UUID
	from, until time.Time
	limit       int32
}

func bounds(q Query) window {
	w := window{before: lastID(), from: earliest(), until: latest(), limit: DefaultPageSize}
	if !q.From.IsZero() {
		w.from = q.From
	}
	if !q.Until.IsZero() {
		w.until = q.Until
	}
	if q.Before != uuid.Nil {
		w.before = q.Before
	}
	if q.Limit > 0 {
		w.limit = min(q.Limit, MaxPageSize)
	}
	return w
}

func ofTarget(ctx context.Context, db *recordsdb.Queries, w window, target uuid.UUID) ([]recordsdb.ListEntriesRow, error) {
	rows, err := db.ListEntriesOfTarget(ctx, recordsdb.ListEntriesOfTargetParams{OrgID: w.org, TargetID: target, BeforeID: w.before, FromAt: w.from, UntilAt: w.until, PageSize: w.limit})
	return converted(rows, err, func(r recordsdb.ListEntriesOfTargetRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) })
}

func ofActor(ctx context.Context, db *recordsdb.Queries, w window, actor uuid.UUID) ([]recordsdb.ListEntriesRow, error) {
	rows, err := db.ListEntriesOfActor(ctx, recordsdb.ListEntriesOfActorParams{OrgID: w.org, ActorRef: &actor, BeforeID: w.before, FromAt: w.from, UntilAt: w.until, PageSize: w.limit})
	return converted(rows, err, func(r recordsdb.ListEntriesOfActorRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) })
}

func ofKind(ctx context.Context, db *recordsdb.Queries, w window, kind entry.Kind) ([]recordsdb.ListEntriesRow, error) {
	rows, err := db.ListEntriesOfKind(ctx, recordsdb.ListEntriesOfKindParams{OrgID: w.org, Topic: string(kind), BeforeID: w.before, FromAt: w.from, UntilAt: w.until, PageSize: w.limit})
	return converted(rows, err, func(r recordsdb.ListEntriesOfKindRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) })
}

// converted gives rows of one query's own row type as the common one: the four queries read the same columns.
func converted[R any](rows []R, err error, conv func(R) recordsdb.ListEntriesRow) ([]recordsdb.ListEntriesRow, error) {
	out := make([]recordsdb.ListEntriesRow, len(rows))
	for i, r := range rows {
		out[i] = conv(r)
	}
	return out, err
}

func set(target, actor uuid.UUID, kind entry.Kind) int {
	n := 0
	for _, b := range []bool{target != uuid.Nil, actor != uuid.Nil, kind != ""} {
		if b {
			n++
		}
	}
	return n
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
			Target: entry.Ref{Kind: r.TargetTopic, ID: r.TargetID}, Facts: facts, Sum: r.EntrySum,
		}
		if r.ActorRef != nil {
			row.Actor.Ref = *r.ActorRef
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
