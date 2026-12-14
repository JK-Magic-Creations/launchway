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

// MaxTrailMonths is the most months one read of the installation's trail walks: the searchable months and the month after.
const MaxTrailMonths = 14

// TrailMonth is the part of a read's window in one month, and the position the read of it starts below: the recording time and the
// id of the last entry of the page before, or the end of the month.
type TrailMonth struct {
	From, Until time.Time
	CursorAt    time.Time
	CursorID    uuid.UUID
}

// TrailPosition is where an entry stands in the order of the trail: its recording time, then its id.
type TrailPosition struct {
	At time.Time
	ID uuid.UUID
}

// TrailQuery asks for one page of the installation's trail, newest first by the time the ledger recorded each entry, then by id.
type TrailQuery struct {
	// Kind, Organization and Operator filter the entries: an entry of the kind, about the Organization, done by the operator. A
	// zero value filters nothing, and a query names at most one (each has its own index).
	Kind         string
	Organization uuid.UUID
	Operator     uuid.UUID
	// Months are the months of the window, newest first, at most MaxTrailMonths, each read by one statement.
	Months []TrailMonth
	// Limit is the page size, from 1 to MaxPageSize.
	Limit int32
}

// TrailPage is one page of the installation's trail.
type TrailPage struct {
	Entries []TrailEntry
	// Next is the position the next page starts below; nil when this page is the last. A page is full unless it is the last.
	Next *TrailPosition
	// SettledBefore is the time before which the entries are settled (data.HoldToIndexes): an entry stamped before it is final in
	// order and membership; at or after it, one of a transaction still open may yet appear.
	SettledBefore time.Time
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
		{reasonSetModuleSetting, "An Organization was given its own value for a setting of a module."},
		{reasonClearModuleSetting, "An Organization's own value for a setting of a module was taken away."},
		{reasonTrailRead, "An operator read the installation's trail."},
	}
}

// ReadTrail reads one page of the installation's trail for an operator, newest first. It is global work and is recorded: the read
// leaves an entry of the trail, in the same transaction, in the operator's name, so the trail shows who read it. Only an operator
// may read it (ErrNotOperator): the system has no reason to, and no other actor may. It reads the months newest first, one statement
// each, each walking the index that holds the filter and the order for the rows the page still needs and one more, and stops when
// it has them: at most (Limit + 1) rows from each of at most MaxTrailMonths months.
func (c *Cell) ReadTrail(ctx context.Context, q TrailQuery) (TrailPage, error) {
	if err := operatorOnly(ctx); err != nil {
		return TrailPage{}, err
	}
	if !validTrailQuery(q) {
		return TrailPage{}, ErrInvalidTrailQuery
	}
	var rows []tenancydb.ListCellEntriesRow
	var settled time.Time
	err := c.global(ctx, reasonTrailRead, uuid.Nil, func(ctx context.Context, tx data.DBTX) error {
		var herr error
		if settled, herr = data.HoldToIndexes(ctx, tx); herr != nil {
			return herr
		}
		month := cellMonth(ctx, tenancydb.New(tx), q)
		for need, i := q.Limit+1, 0; need > 0 && i < len(q.Months); i++ {
			got, err := month(q.Months[i], need)
			if err != nil {
				return err
			}
			rows = append(rows, got...)
			for range got { // a month's statement returns at most need rows
				need--
			}
		}
		return nil
	})
	if err != nil {
		return TrailPage{}, err
	}
	page := TrailPage{SettledBefore: settled}
	if len(rows) > int(q.Limit) {
		rows = rows[:q.Limit]
		last := rows[len(rows)-1]
		page.Next = &TrailPosition{At: last.TxnAt.UTC(), ID: last.ID}
	}
	for _, r := range rows {
		e, terr := trailEntryOf(r)
		if terr != nil {
			return TrailPage{}, terr
		}
		page.Entries = append(page.Entries, e)
	}
	return page, nil
}

// validTrailQuery holds a query to a page size in bounds, at most one filter, and 1 to MaxTrailMonths months, newest first, none
// empty, none overlapping the next.
func validTrailQuery(q TrailQuery) bool {
	filters := 0
	for _, named := range []bool{q.Kind != "", q.Organization != uuid.Nil, q.Operator != uuid.Nil} {
		if named {
			filters++
		}
	}
	if q.Limit < 1 || q.Limit > MaxPageSize || filters > 1 || len(q.Months) == 0 || len(q.Months) > MaxTrailMonths {
		return false
	}
	for i, m := range q.Months {
		if !m.Until.After(m.From) || (i > 0 && m.Until.After(q.Months[i-1].From)) {
			return false
		}
	}
	return true
}

// cellMonth returns the statement for one month of the query's filter: the rows of the month below its cursor, at most n.
func cellMonth(ctx context.Context, db *tenancydb.Queries, q TrailQuery) func(TrailMonth, int32) ([]tenancydb.ListCellEntriesRow, error) {
	switch {
	case q.Kind != "":
		return func(m TrailMonth, n int32) ([]tenancydb.ListCellEntriesRow, error) {
			rows, err := db.ListCellEntriesOfKind(ctx, tenancydb.ListCellEntriesOfKindParams{Topic: q.Kind, FromAt: m.From, UntilAt: m.Until, CursorAt: m.CursorAt, CursorID: m.CursorID, PageSize: n})
			return cellRows(rows, func(r tenancydb.ListCellEntriesOfKindRow) tenancydb.ListCellEntriesRow {
				return tenancydb.ListCellEntriesRow(r)
			}), err
		}
	case q.Operator != uuid.Nil:
		return func(m TrailMonth, n int32) ([]tenancydb.ListCellEntriesRow, error) {
			rows, err := db.ListCellEntriesOfOperator(ctx, tenancydb.ListCellEntriesOfOperatorParams{OperatorRef: q.Operator, FromAt: m.From, UntilAt: m.Until, CursorAt: m.CursorAt, CursorID: m.CursorID, PageSize: n})
			return cellRows(rows, func(r tenancydb.ListCellEntriesOfOperatorRow) tenancydb.ListCellEntriesRow {
				return tenancydb.ListCellEntriesRow(r)
			}), err
		}
	case q.Organization != uuid.Nil:
		return func(m TrailMonth, n int32) ([]tenancydb.ListCellEntriesRow, error) {
			rows, err := db.ListCellEntriesOfOrganization(ctx, tenancydb.ListCellEntriesOfOrganizationParams{SubjectOrgID: q.Organization, FromAt: m.From, UntilAt: m.Until, CursorAt: m.CursorAt, CursorID: m.CursorID, PageSize: n})
			return cellRows(rows, func(r tenancydb.ListCellEntriesOfOrganizationRow) tenancydb.ListCellEntriesRow {
				return tenancydb.ListCellEntriesRow(r)
			}), err
		}
	}
	return func(m TrailMonth, n int32) ([]tenancydb.ListCellEntriesRow, error) {
		rows, err := db.ListCellEntriesNewest(ctx, tenancydb.ListCellEntriesNewestParams{FromAt: m.From, UntilAt: m.Until, CursorAt: m.CursorAt, CursorID: m.CursorID, PageSize: n})
		return cellRows(rows, func(r tenancydb.ListCellEntriesNewestRow) tenancydb.ListCellEntriesRow {
			return tenancydb.ListCellEntriesRow(r)
		}), err
	}
}

func cellRows[R any](rows []R, conv func(R) tenancydb.ListCellEntriesRow) []tenancydb.ListCellEntriesRow {
	out := make([]tenancydb.ListCellEntriesRow, len(rows))
	for i, r := range rows {
		out[i] = conv(r)
	}
	return out
}

// TrailEntryByID reads one entry of the installation's trail for an operator: it probes the key of each of the months given (at most
// MaxTrailMonths), newest first, and stops at the first that holds it. It is recorded like ReadTrail. ErrNotFound when none does.
func (c *Cell) TrailEntryByID(ctx context.Context, id uuid.UUID, months []TrailMonth) (TrailEntry, error) {
	if err := operatorOnly(ctx); err != nil {
		return TrailEntry{}, err
	}
	if len(months) == 0 || len(months) > MaxTrailMonths {
		return TrailEntry{}, ErrInvalidTrailQuery
	}
	var row *tenancydb.GetCellEntryRow
	err := c.global(ctx, reasonTrailRead, uuid.Nil, func(ctx context.Context, tx data.DBTX) error {
		if _, err := data.HoldToIndexes(ctx, tx); err != nil {
			return err
		}
		db := tenancydb.New(tx)
		for _, m := range months {
			r, err := db.GetCellEntry(ctx, tenancydb.GetCellEntryParams{ID: id, FromAt: m.From, UntilAt: m.Until})
			if IsNoRows(err) {
				continue
			}
			if err != nil {
				return err
			}
			row = &r
			return nil
		}
		// Found in no month: the read did not answer, so its entry is rolled back with the transaction.
		return ErrNotFound
	})
	if err != nil {
		return TrailEntry{}, err
	}
	return trailEntryOf(tenancydb.ListCellEntriesRow(*row))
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
