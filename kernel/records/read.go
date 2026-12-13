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

// ScanSize is the most entries one page of a filter that no index leads with (the request) looks at: a page of such a filter may
// hold fewer entries than asked for, or none, and still have a next page, so the cost of a page never depends on how rare the
// filter is.
const ScanSize = 2000

// ErrBadQuery means a query that names more than one of target, actor, kind and request.
var ErrBadQuery = errors.New("records: a query names at most one of target, actor, kind and request")

// ErrNoEntry means there is no entry of the Organization with the id, in the months that can be searched.
var ErrNoEntry = errors.New("records: no such entry")

// earliest, latest and lastID are the bounds a query has when it names none: wide enough to hold any entry.
func earliest() time.Time { return time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC) }
func latest() time.Time   { return time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC) }
func lastID() uuid.UUID   { return uuid.MustParse("ffffffff-ffff-ffff-ffff-ffffffffffff") }

// Query asks for one page of the trail of an Organization, newest first. With none of Target, Actor, Kind and Request it is the
// whole trail; with one it is that thing's history, that principal's actions, that kind, or what one request wrote.
type Query struct {
	Target uuid.UUID
	Actor  uuid.UUID
	Kind   entry.Kind
	// Request is the id of a request (or of a job); no index leads with it, so a page of it looks at no more than ScanSize entries.
	Request string
	// From and Until bound the time the database says the writing transaction began (zero means no bound). They are what lets the
	// database leave out the months that cannot hold an answer; Window gives the bounds of the months that can be searched.
	From, Until time.Time
	// Before is the id of the last entry of the page before (or the Next of that page); zero starts at the newest.
	Before uuid.UUID
	// Limit is the page size; zero means DefaultPageSize, and MaxPageSize is the most.
	Limit int32
}

// Page is one page of the trail, newest first.
type Page struct {
	// Rows are the entries, each as the entry.Row that was written, with the facts in canonical form again.
	Rows []entry.Row
	// Next is the Before of the next page; zero when this page is the last.
	Next uuid.UUID
}

// List reads one page of the trail of the scope's Organization, in the transaction of the caller, and returns its rows.
func List(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, q Query) ([]entry.Row, error) {
	p, err := Read(ctx, tx, scope, q)
	return p.Rows, err
}

// Read reads one page of the trail of the scope's Organization, in the transaction of the caller. Every statement names the
// Organization and the window of time, and reads at most the page and one more row (an indexed filter), or at most ScanSize
// entries (the request).
func Read(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, q Query) (Page, error) {
	if err := entry.InTransaction(ctx, tx, scope); err != nil {
		return Page{}, err
	}
	if set(q.Target != uuid.Nil, q.Actor != uuid.Nil, q.Kind != "", q.Request != "") > 1 {
		return Page{}, ErrBadQuery
	}
	b := bounds(q)
	b.org = scope.Organization().ID()
	db := recordsdb.New(tx)
	if q.Request != "" {
		return ofRequest(ctx, db, b, q.Request)
	}
	fetch := b
	fetch.limit++ // one more than the page, to know whether there is a next one without counting
	var rows []recordsdb.ListEntriesRow
	var err error
	switch {
	case q.Target != uuid.Nil:
		rows, err = ofTarget(ctx, db, fetch, q.Target)
	case q.Actor != uuid.Nil:
		rows, err = ofActor(ctx, db, fetch, q.Actor)
	case q.Kind != "":
		rows, err = ofKind(ctx, db, fetch, q.Kind)
	default:
		rows, err = db.ListEntries(ctx, recordsdb.ListEntriesParams{OrgID: b.org, BeforeID: b.before, FromAt: b.from, UntilAt: b.until, PageSize: fetch.limit})
	}
	if err != nil {
		return Page{}, err
	}
	var next uuid.UUID
	if len(rows) > int(b.limit) {
		rows = rows[:b.limit]
		next = rows[len(rows)-1].ID
	}
	out, err := rowsOf(rows)
	return Page{Rows: out, Next: next}, err
}

// ofRequest reads a page of what one request wrote: first how far down the trail the page may look (ScanSize entries at most, on
// the key), then the request's entries in that stretch. When the page is not full and the stretch was, the next page starts below
// it.
func ofRequest(ctx context.Context, db *recordsdb.Queries, w window, request string) (Page, error) {
	edge, err := db.ScanEdge(ctx, recordsdb.ScanEdgeParams{OrgID: w.org, BeforeID: w.before, FromAt: w.from, UntilAt: w.until, ScanSize: ScanSize})
	if err != nil {
		return Page{}, err
	}
	rows, err := db.ListEntriesOfRequest(ctx, recordsdb.ListEntriesOfRequestParams{
		OrgID: w.org, BeforeID: w.before, EdgeID: edge.EdgeID, FromAt: w.from, UntilAt: w.until, Request: request, PageSize: w.limit + 1,
	})
	if err != nil {
		return Page{}, err
	}
	var next uuid.UUID
	switch {
	case len(rows) > int(w.limit):
		rows = rows[:w.limit]
		next = rows[len(rows)-1].ID
	case edge.Scanned >= ScanSize:
		next = edge.EdgeID
	}
	out, err := rowsOf(converted(rows, func(r recordsdb.ListEntriesOfRequestRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) }))
	return Page{Rows: out, Next: next}, err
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
	return converted(rows, func(r recordsdb.ListEntriesOfTargetRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) }), err
}

func ofActor(ctx context.Context, db *recordsdb.Queries, w window, actor uuid.UUID) ([]recordsdb.ListEntriesRow, error) {
	rows, err := db.ListEntriesOfActor(ctx, recordsdb.ListEntriesOfActorParams{OrgID: w.org, ActorRef: &actor, BeforeID: w.before, FromAt: w.from, UntilAt: w.until, PageSize: w.limit})
	return converted(rows, func(r recordsdb.ListEntriesOfActorRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) }), err
}

func ofKind(ctx context.Context, db *recordsdb.Queries, w window, kind entry.Kind) ([]recordsdb.ListEntriesRow, error) {
	rows, err := db.ListEntriesOfKind(ctx, recordsdb.ListEntriesOfKindParams{OrgID: w.org, Topic: string(kind), BeforeID: w.before, FromAt: w.from, UntilAt: w.until, PageSize: w.limit})
	return converted(rows, func(r recordsdb.ListEntriesOfKindRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) }), err
}

// converted gives rows of one query's own row type as the common one: the reads all read the same columns.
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

// Get reads one entry of the scope's Organization by its id, in the transaction of the caller, in the months from and until bound
// (EntryWindow gives them for an id). ErrNoEntry when there is none there.
func Get(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, from, until time.Time) (entry.Row, error) {
	if err := entry.InTransaction(ctx, tx, scope); err != nil {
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

// idTime is the time a UUIDv7 was made, to the millisecond, and whether the id is one.
func idTime(id uuid.UUID) (time.Time, bool) {
	if id.Version() != 7 || id.Variant() != uuid.RFC4122 {
		return time.Time{}, false
	}
	var ms int64
	for _, b := range id[:6] {
		ms = ms<<8 | int64(b)
	}
	return time.UnixMilli(ms).UTC(), true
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
