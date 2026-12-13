package records

import (
	"bytes"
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

// ScanSize is the most entries of the index one page looks at: of the filter's own index for a kind, an actor or a thing, of the
// key for the whole trail and for a request (which no index leads with). A page may hold fewer entries than asked for, or none,
// and still have a next page, so the cost of a page never depends on how rare the filter is or how narrow the window.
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
	// The planner is held to the indexes for the two statements of the page, and for the rest of the read's transaction (see
	// tenancy.PlanByIndex).
	if err := tenancy.PlanByIndex(ctx, tx); err != nil {
		return Page{}, err
	}
	return readPage(ctx, db, b, q)
}

// readPage reads one page: the stretch of the filter's index (or of the key), and the page of it in the window.
func readPage(ctx context.Context, db *recordsdb.Queries, b window, q Query) (Page, error) {
	if q.Request != "" {
		return ofRequest(ctx, db, b, q.Request)
	}
	var st stretch
	var err error
	switch {
	case q.Target != uuid.Nil:
		st, err = ofID(ctx, db, b, q.Target, false)
	case q.Actor != uuid.Nil:
		st, err = ofID(ctx, db, b, q.Actor, true)
	case q.Kind != "":
		st, err = ofKind(ctx, db, b, q.Kind)
	default:
		st, err = ofAll(ctx, db, b)
	}
	if err != nil {
		return Page{}, err
	}
	return st.page(b.limit)
}

// stretch is what one page read: the rows of the window in the stretch of the index, one more than the page when there are, and
// how far the stretch went (its lowest id, and how many entries of the index it held).
type stretch struct {
	rows    []recordsdb.ListEntriesRow
	edge    uuid.UUID
	scanned int32
}

// page is the page a stretch makes: the rows up to the limit, and where the next page starts: after the last row when there are
// more rows than the page holds, below the stretch when the stretch was full (a page that may be short, or empty, and still have
// a next one), nowhere when the stretch reached the bottom of the window. Each next position is below the page's own start, so
// paging always ends.
func (st stretch) page(limit int32) (Page, error) {
	rows := st.rows
	var next uuid.UUID
	switch {
	case len(rows) > int(limit):
		rows = rows[:limit]
		next = rows[len(rows)-1].ID
	case st.scanned >= ScanSize:
		next = st.edge
	}
	out, err := rowsOf(rows)
	return Page{Rows: out, Next: next}, err
}

// ofRequest reads a page of what one request wrote: the stretch of the key, and in it the entries of the request.
func ofRequest(ctx context.Context, db *recordsdb.Queries, w window, request string) (Page, error) {
	edge, err := db.ScanEdge(ctx, recordsdb.ScanEdgeParams{OrgID: w.org, BeforeID: w.before, LowID: w.low, ScanSize: ScanSize})
	if err != nil {
		return Page{}, err
	}
	rows, err := db.ListEntriesOfRequest(ctx, recordsdb.ListEntriesOfRequestParams{
		OrgID: w.org, BeforeID: w.before, EdgeID: edge.EdgeID, FromAt: w.from, UntilAt: w.until, Request: request, PageSize: w.limit + 1,
	})
	if err != nil {
		return Page{}, err
	}
	st := stretch{rows: converted(rows, func(r recordsdb.ListEntriesOfRequestRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) }), edge: edge.EdgeID, scanned: edge.Scanned}
	return st.page(w.limit)
}

// window is the bounds of a page with their defaults filled in.
type window struct {
	org         uuid.UUID
	before, low uuid.UUID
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
	w.low, w.before = idBounds(w.from, w.until, w.before)
	return w
}

// idBounds are the bounds on the id of an entry that the window allows, so a stretch starts at the window instead of walking to
// it. The id of an entry is a UUIDv7 whose first 48 bits are the millisecond its writer made it at, and its transaction began at
// most skew (a day) after that (the rule a read by id relies on too): an entry of the window has an id from the window's start
// less a day. Above, an entry's id is made in its transaction, after it began: an entry of the window has an id before the window's
// end plus a day, unless its transaction ran longer than a day or its writer's clock was more than a day ahead, an entry this read
// does not find (a boundary the docs state). The upper bound only lowers the position a page starts at.
func idBounds(from, until time.Time, before uuid.UUID) (low, top uuid.UUID) {
	low = idAt(from.Add(-skew))
	top = idAt(until.Add(skew).Add(time.Millisecond))
	if bytes.Compare(before[:], top[:]) < 0 {
		top = before
	}
	return low, top
}

// idAt is the lowest id a UUIDv7 made at the millisecond of at can have: every id made at that millisecond or later is not below it.
func idAt(at time.Time) uuid.UUID {
	ms := max(at.UnixMilli(), 0)
	var id uuid.UUID
	for i := 5; i >= 0; i-- {
		id[i] = byte(ms & 0xff)
		ms >>= 8
	}
	return id
}

// edgeOf is how far a stretch went: its lowest id and how many entries of the index it held.
type edgeOf struct {
	id      uuid.UUID
	scanned int32
}

// stretchOf reads one page as a stretch: first how far down the filter's index it may look (ScanSize entries of the value at
// most), then the page of that stretch in the window, one more than the page.
func stretchOf[R any](edge func() (edgeOf, error), list func(edge uuid.UUID) ([]R, error), conv func(R) recordsdb.ListEntriesRow) (stretch, error) {
	e, err := edge()
	if err != nil {
		return stretch{}, err
	}
	rows, err := list(e.id)
	if err != nil {
		return stretch{}, err
	}
	return stretch{rows: converted(rows, conv), edge: e.id, scanned: e.scanned}, nil
}

func ofAll(ctx context.Context, db *recordsdb.Queries, w window) (stretch, error) {
	return stretchOf(func() (edgeOf, error) {
		r, err := db.ScanEdge(ctx, recordsdb.ScanEdgeParams{OrgID: w.org, BeforeID: w.before, LowID: w.low, ScanSize: ScanSize})
		return edgeOf{r.EdgeID, r.Scanned}, err
	}, func(edge uuid.UUID) ([]recordsdb.ListEntriesRow, error) {
		return db.ListEntries(ctx, recordsdb.ListEntriesParams{OrgID: w.org, BeforeID: w.before, EdgeID: edge, FromAt: w.from, UntilAt: w.until, PageSize: w.limit + 1})
	}, func(r recordsdb.ListEntriesRow) recordsdb.ListEntriesRow { return r })
}

// ofID reads a page of one thing's entries (by its id as the target) or one principal's (as the actor).
func ofID(ctx context.Context, db *recordsdb.Queries, w window, id uuid.UUID, asActor bool) (stretch, error) {
	edge := func() (edgeOf, error) {
		if asActor {
			r, err := db.ScanEdgeOfActor(ctx, recordsdb.ScanEdgeOfActorParams{OrgID: w.org, ActorRef: id, BeforeID: w.before, LowID: w.low, ScanSize: ScanSize})
			return edgeOf{r.EdgeID, r.Scanned}, err
		}
		r, err := db.ScanEdgeOfTarget(ctx, recordsdb.ScanEdgeOfTargetParams{OrgID: w.org, TargetID: id, BeforeID: w.before, LowID: w.low, ScanSize: ScanSize})
		return edgeOf{r.EdgeID, r.Scanned}, err
	}
	list := func(edge uuid.UUID) ([]recordsdb.ListEntriesRow, error) {
		if asActor {
			rows, err := db.ListEntriesOfActor(ctx, recordsdb.ListEntriesOfActorParams{OrgID: w.org, ActorRef: id, BeforeID: w.before, EdgeID: edge, FromAt: w.from, UntilAt: w.until, PageSize: w.limit + 1})
			return converted(rows, func(r recordsdb.ListEntriesOfActorRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) }), err
		}
		rows, err := db.ListEntriesOfTarget(ctx, recordsdb.ListEntriesOfTargetParams{OrgID: w.org, TargetID: id, BeforeID: w.before, EdgeID: edge, FromAt: w.from, UntilAt: w.until, PageSize: w.limit + 1})
		return converted(rows, func(r recordsdb.ListEntriesOfTargetRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) }), err
	}
	return stretchOf(edge, list, func(r recordsdb.ListEntriesRow) recordsdb.ListEntriesRow { return r })
}

func ofKind(ctx context.Context, db *recordsdb.Queries, w window, kind entry.Kind) (stretch, error) {
	return stretchOf(func() (edgeOf, error) {
		r, err := db.ScanEdgeOfKind(ctx, recordsdb.ScanEdgeOfKindParams{OrgID: w.org, Topic: string(kind), BeforeID: w.before, LowID: w.low, ScanSize: ScanSize})
		return edgeOf{r.EdgeID, r.Scanned}, err
	}, func(edge uuid.UUID) ([]recordsdb.ListEntriesOfKindRow, error) {
		return db.ListEntriesOfKind(ctx, recordsdb.ListEntriesOfKindParams{OrgID: w.org, Topic: string(kind), BeforeID: w.before, EdgeID: edge, FromAt: w.from, UntilAt: w.until, PageSize: w.limit + 1})
	}, func(r recordsdb.ListEntriesOfKindRow) recordsdb.ListEntriesRow { return recordsdb.ListEntriesRow(r) })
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
