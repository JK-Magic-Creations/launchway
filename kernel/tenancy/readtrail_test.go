package tenancy_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

func TestOnlyAnOperatorReadsTheInstallationsTrailAndEveryReadIsInIt(t *testing.T) {
	cell, url := wall.NewCellAt(t)
	operator, other := uuid.New(), uuid.New()
	org := uuid.New()
	at := time.Date(2027, 3, 31, 23, 0, 0, 0, time.UTC)
	var written []ledgerfix.CellEntry
	for i := range uint32(9) {
		e := ledgerfix.CellEntry{N: i, TxnAt: at.Add(time.Duration(i) * 20 * time.Minute), Kind: "organization.create"} // runs into April
		switch i % 3 {
		case 1:
			e.Kind, e.Operator, e.Organization = "organization.suspend", operator, org
		case 2:
			e.Kind, e.Operator = "organization.list", other
		}
		written = append(written, e)
	}
	ids := ledgerfix.WriteCell(t, url, written)
	window := tenancy.TrailQuery{From: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Until: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)}
	ctx := actortest.Operator(t.Context(), operator, uuid.New())

	// All of it, two at a time, newest first.
	var got []uuid.UUID
	q := window
	q.Limit = 2
	for range 10 {
		page, err := cell.ReadTrail(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range page.Entries {
			got = append(got, e.ID)
		}
		if page.Next == uuid.Nil {
			break
		}
		q.Before = page.Next
	}
	want := slices.Clone(ids)
	slices.Reverse(want)
	if !slices.Equal(got, want) {
		t.Errorf("read %v, want %v", got, want)
	}
	// One filter at a time, and all of them together.
	for name, c := range map[string]struct {
		q    func(*tenancy.TrailQuery)
		want []uuid.UUID
	}{
		"kind":         {func(q *tenancy.TrailQuery) { q.Kind = "organization.create" }, []uuid.UUID{ids[6], ids[3], ids[0]}},
		"organization": {func(q *tenancy.TrailQuery) { q.Organization = org }, []uuid.UUID{ids[7], ids[4], ids[1]}},
		"operator":     {func(q *tenancy.TrailQuery) { q.Operator = other }, []uuid.UUID{ids[8], ids[5], ids[2]}},
		"all three": {func(q *tenancy.TrailQuery) {
			q.Kind, q.Organization, q.Operator = "organization.suspend", org, operator
		}, []uuid.UUID{ids[7], ids[4], ids[1]}},
		"none match": {func(q *tenancy.TrailQuery) { q.Kind, q.Operator = "organization.create", other }, nil},
	} {
		q := window
		q.Limit = 50
		c.q(&q)
		page, err := cell.ReadTrail(ctx, q)
		var read []uuid.UUID
		for _, e := range page.Entries {
			read = append(read, e.ID)
		}
		if err != nil || !slices.Equal(read, c.want) || page.Next != uuid.Nil {
			t.Errorf("%s: read %v, next %v, want %v (%v)", name, read, page.Next, c.want, err)
		}
	}
	e, err := cell.TrailEntryByID(ctx, ids[4], window.From, window.Until)
	if err != nil || e.ID != ids[4] || e.OperatorRef != operator || e.SubjectOrg != org || e.Kind != "organization.suspend" || len(e.Sum) != 32 {
		t.Errorf("by id: %+v, %v", e, err)
	}
	if _, err = cell.TrailEntryByID(ctx, ids[4], window.Until, window.Until.AddDate(0, 1, 0)); !errors.Is(err, tenancy.ErrNotFound) {
		t.Errorf("by id outside its window: %v", err)
	}

	// Every read that answered left an entry in the operator's name: five pages, five filtered reads and one by id.
	reads := 0
	trail, err := cell.Trail(t.Context(), uuid.Nil, admin.MaxPageSize)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range trail {
		if e.Kind == "trail.read" {
			reads++
			if e.ActorKind != "operator" || e.OperatorRef != operator || !strings.Contains(string(e.Facts), actortest.Operation) {
				t.Errorf("a read recorded as %+v", e)
			}
		}
	}
	if reads != 11 {
		t.Errorf("%d reads recorded, want 11", reads)
	}

	// No one else reads it, and a read with no window or a page out of bounds is refused before anything is read.
	one := window
	one.Limit = 1
	large := window
	large.Limit = admin.MaxPageSize + 1
	for _, c := range []struct {
		name string
		ctx  context.Context
		q    tenancy.TrailQuery
		want error
	}{
		{"the system", actortest.Job(t.Context(), "jobs.test", uuid.New()), one, tenancy.ErrNotOperator},
		{"a person", actortest.User(t.Context(), uuid.New(), uuid.New()), one, tenancy.ErrNotOperator},
		{"no caller", t.Context(), one, tenancy.ErrNotOperator},
		{"no window", ctx, tenancy.TrailQuery{Limit: 1}, tenancy.ErrInvalidTrailQuery},
		{"a large page", ctx, large, tenancy.ErrInvalidTrailQuery},
	} {
		if _, rerr := cell.ReadTrail(c.ctx, c.q); !errors.Is(rerr, c.want) {
			t.Errorf("%s: %v", c.name, rerr)
		}
		if c.want != tenancy.ErrNotOperator {
			continue
		}
		if _, rerr := cell.TrailEntryByID(c.ctx, ids[0], window.From, window.Until); !errors.Is(rerr, c.want) {
			t.Errorf("%s by id: %v", c.name, rerr)
		}
	}
	after, err := cell.Trail(t.Context(), uuid.Nil, admin.MaxPageSize)
	if err != nil || len(after) != len(trail) {
		t.Errorf("a refused read left an entry: %d then %d (%v)", len(trail), len(after), err)
	}
}

func TestAPageOfTheInstallationsTrailLooksAtABoundedStretch(t *testing.T) {
	cell, url := wall.NewCellAt(t)
	org := uuid.New()
	at := time.Date(2027, 8, 1, 0, 0, 0, 0, time.UTC)
	n := uint32(tenancy.TrailScanSize + 300)
	var written []ledgerfix.CellEntry
	for i := range n {
		e := ledgerfix.CellEntry{N: i, TxnAt: at.Add(time.Duration(i) * time.Minute), Kind: "organization.create"}
		if i == 5 || i == n-5 {
			e.Organization = org
		}
		written = append(written, e)
	}
	ids := ledgerfix.WriteCell(t, url, written)
	testlib.Analyze(t, url, "kernel.cell_entries")
	ctx := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	q := tenancy.TrailQuery{Organization: org, From: at, Until: at.AddDate(0, 1, 0), Limit: 50}
	first, err := cell.ReadTrail(ctx, q)
	if err != nil || len(first.Entries) != 1 || first.Entries[0].ID != ids[n-5] || first.Next == uuid.Nil {
		t.Fatalf("the first page: %+v (%v)", first, err)
	}
	q.Before = first.Next
	second, err := cell.ReadTrail(ctx, q)
	if err != nil || len(second.Entries) != 1 || second.Entries[0].ID != ids[5] || second.Next != uuid.Nil {
		t.Fatalf("the second page: %+v (%v)", second, err)
	}

	dir := "kernel/tenancy/internal/tenancydb"
	lit := func(s string) string { return "'" + s + "'" }
	ts := func(at time.Time) string { return lit(at.Format(time.RFC3339)) + "::timestamptz" }
	top := lit(uuid.Max.String()) + "::uuid"
	for name, c := range map[string]struct {
		query string
		args  []string
	}{
		"the stretch": {"scanCellEdge", []string{top, ts(at), ts(at.AddDate(0, 1, 0)), "2000"}},
		"the page":    {"listCellEntriesNewest", []string{top, lit(ids[0].String()) + "::uuid", ts(at), ts(at.AddDate(0, 1, 0)), "''", "NULL", "NULL", "51"}},
		"by id":       {"getCellEntry", []string{lit(ids[7].String()) + "::uuid", ts(at), ts(at.Add(24 * time.Hour))}},
	} {
		plan := testlib.ExplainGeneric(t, url, dir, c.query, c.args...)
		t.Logf("%-12s indexes %v, seq scans %v, rows %d, discarded %d", name, plan.Indexes, plan.SeqScans, plan.Returned, plan.Discarded)
		if len(plan.SeqScans) != 0 || len(plan.Indexes) == 0 {
			t.Errorf("%s: seq scans %v, indexes %v", name, plan.SeqScans, plan.Indexes)
		}
		for _, ix := range plan.Indexes {
			if ix != "cell_entries_2027_08_pkey" {
				t.Errorf("%s read %s: not the key of August 2027 alone", name, ix)
			}
		}
	}
}
