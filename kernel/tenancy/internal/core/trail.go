package core

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/canon"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// reasonTrailRead is the kind of the entry that records an operator's read of the installation's trail.
const reasonTrailRead = "trail.read"

// TrailScanSize is the most entries of the installation's trail one page looks at: no index leads with a filter of the trail, so
// a page of a rare filter may hold fewer entries than asked for, or none, and still have a next page.
const TrailScanSize = 2000

// TrailQuery asks for one page of the installation's trail, newest first.
type TrailQuery struct {
	// Kind, Organization and Operator filter the entries: an entry of the kind, about the Organization, done by the operator.
	// A zero value filters nothing.
	Kind         string
	Organization uuid.UUID
	Operator     uuid.UUID
	// From and Until bound the time the database says the writing transaction began; both are required, and they are what lets
	// the database leave out the months that cannot hold an answer.
	From, Until time.Time
	// Before is the Next of the page before; zero starts at the newest.
	Before uuid.UUID
	// Limit is the page size, from 1 to MaxPageSize.
	Limit int32
}

// TrailPage is one page of the installation's trail.
type TrailPage struct {
	Entries []TrailEntry
	// Next is the Before of the next page; zero when this page is the last.
	Next uuid.UUID
}

// TrailKind is a kind of entry of the installation's trail and what it records, in one sentence: the catalogue a reader renders
// an entry with.
type TrailKind struct {
	Kind    string
	Explain string
}

// TrailKinds are the kinds of entry the tenancy part writes to the installation's trail.
func TrailKinds() []TrailKind {
	return []TrailKind{
		{reasonCreate, "An Organization was made."},
		{reasonList, "An operator listed the Organizations of the cell."},
		{reasonSuspend, "An Organization was suspended: it can be read and not changed."},
		{reasonResume, "A suspended Organization was made active again."},
		{reasonBeginDeletion, "The deletion of an Organization began: it is no longer served."},
		{reasonEndDeletion, "The deletion of an Organization ended: none of its rows is left."},
		{reasonReserveSlugs, "Words were reserved that no Organization may take as its address."},
		{reasonSetLimit, "A limit of an Organization was set."},
		{reasonTrailRead, "An operator read the installation's trail."},
	}
}

// ReadTrail reads one page of the installation's trail for an operator, newest first. It is global work and is recorded: the read
// leaves an entry of the trail, in the same transaction, in the operator's name, so the trail shows who read it. Only an operator
// may read it (ErrNotOperator): the system has no reason to, and no other actor may. It reads at most TrailScanSize entries.
func (c *Cell) ReadTrail(ctx context.Context, q TrailQuery) (TrailPage, error) {
	if err := operatorOnly(ctx); err != nil {
		return TrailPage{}, err
	}
	if q.Limit < 1 || q.Limit > MaxPageSize || !q.Until.After(q.From) {
		return TrailPage{}, ErrInvalidTrailQuery
	}
	before := q.Before
	if before == uuid.Nil {
		before = uuid.Max
	}
	var edge tenancydb.ScanCellEdgeRow
	var rows []tenancydb.ListCellEntriesNewestRow
	err := c.global(ctx, reasonTrailRead, uuid.Nil, func(ctx context.Context, tx data.DBTX) (err error) {
		db := tenancydb.New(tx)
		edge, err = db.ScanCellEdge(ctx, tenancydb.ScanCellEdgeParams{BeforeID: before, FromAt: q.From, UntilAt: q.Until, ScanSize: TrailScanSize})
		if err != nil {
			return err
		}
		rows, err = db.ListCellEntriesNewest(ctx, tenancydb.ListCellEntriesNewestParams{
			BeforeID: before, EdgeID: edge.EdgeID, FromAt: q.From, UntilAt: q.Until, Topic: q.Kind,
			SubjectOrgID: optional(q.Organization), OperatorRef: optional(q.Operator), PageSize: q.Limit + 1,
		})
		return err
	})
	if err != nil {
		return TrailPage{}, err
	}
	var page TrailPage
	switch {
	case len(rows) > int(q.Limit):
		rows = rows[:q.Limit]
		page.Next = rows[len(rows)-1].ID
	case edge.Scanned >= TrailScanSize:
		page.Next = edge.EdgeID
	}
	for _, r := range rows {
		e, terr := trailEntryOf(tenancydb.ListCellEntriesRow(r))
		if terr != nil {
			return TrailPage{}, terr
		}
		page.Entries = append(page.Entries, e)
	}
	return page, nil
}

// TrailEntryByID reads one entry of the installation's trail for an operator, in the months from and until bound. It is recorded
// like ReadTrail. ErrNotFound when there is none there.
func (c *Cell) TrailEntryByID(ctx context.Context, id uuid.UUID, from, until time.Time) (TrailEntry, error) {
	if err := operatorOnly(ctx); err != nil {
		return TrailEntry{}, err
	}
	var row tenancydb.GetCellEntryRow
	err := c.global(ctx, reasonTrailRead, uuid.Nil, func(ctx context.Context, tx data.DBTX) (err error) {
		row, err = tenancydb.New(tx).GetCellEntry(ctx, tenancydb.GetCellEntryParams{ID: id, FromAt: from, UntilAt: until})
		return err
	})
	if IsNoRows(err) {
		return TrailEntry{}, ErrNotFound
	}
	if err != nil {
		return TrailEntry{}, err
	}
	return trailEntryOf(tenancydb.ListCellEntriesRow(row))
}

// operatorOnly refuses a context that does not carry an operator.
func operatorOnly(ctx context.Context) error {
	if c, ok := callerFrom(ctx); !ok || c.Kind != cellActorOperator || c.Ref == uuid.Nil {
		return ErrNotOperator
	}
	return nil
}

// trailEntryOf is a row of the trail as it is read back.
func trailEntryOf(r tenancydb.ListCellEntriesRow) (TrailEntry, error) {
	e := TrailEntry{ID: r.ID, TxnAt: r.TxnAt.UTC(), At: r.HappenedAt.UTC(), Cell: r.Cell, Kind: r.Topic, ActorKind: r.ActorKind, Sum: r.EntrySum}
	facts, err := canon.FromJSON([]byte(r.Facts))
	if err != nil {
		return TrailEntry{}, err
	}
	e.Facts = facts
	if r.OperatorRef != nil {
		e.OperatorRef = *r.OperatorRef
	}
	if r.SubjectOrgID != nil {
		e.SubjectOrg = *r.SubjectOrgID
	}
	return e, nil
}
