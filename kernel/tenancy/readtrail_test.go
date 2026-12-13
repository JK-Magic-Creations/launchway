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

// installationTrail is a cell whose trail holds nine entries from the end of March 2027 into April: by turns made by the
// system, by one operator about an Organization, and by another operator.
type installationTrail struct {
	cell            *admin.Cell
	ids             []uuid.UUID
	operator, other uuid.UUID
	org             uuid.UUID
	window          tenancy.TrailQuery
	ctx             context.Context
}

func newInstallationTrail(t *testing.T) installationTrail {
	t.Helper()
	cell, url := wall.NewCellAt(t)
	it := installationTrail{cell: cell, operator: uuid.New(), other: uuid.New(), org: uuid.New()}
	at := time.Date(2027, 3, 31, 23, 0, 0, 0, time.UTC)
	var written []ledgerfix.CellEntry
	for i := range uint32(9) {
		e := ledgerfix.CellEntry{N: i, TxnAt: at.Add(time.Duration(i) * 20 * time.Minute), Kind: "organization.create"} // runs into April
		switch i % 3 {
		case 1:
			e.Kind, e.Operator, e.Organization = "organization.suspend", it.operator, it.org
		case 2:
			e.Kind, e.Operator = "organization.list", it.other
		}
		written = append(written, e)
	}
	it.ids = ledgerfix.WriteCell(t, url, written)
	it.window = tenancy.TrailQuery{From: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Until: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), Limit: 50}
	it.ctx = actortest.Operator(t.Context(), it.operator, uuid.New())
	return it
}

// read reads one page as the operator and returns its ids and its next position.
func (it installationTrail) read(t *testing.T, q tenancy.TrailQuery) ([]uuid.UUID, uuid.UUID) {
	t.Helper()
	page, err := it.cell.ReadTrail(it.ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	var out []uuid.UUID
	for _, e := range page.Entries {
		out = append(out, e.ID)
	}
	return out, page.Next
}

// trail returns the whole trail, oldest first, without recording a read.
func (it installationTrail) trail(t *testing.T) []tenancy.TrailEntry {
	t.Helper()
	trail, err := it.cell.Trail(t.Context(), uuid.Nil, admin.MaxPageSize)
	if err != nil {
		t.Fatal(err)
	}
	return trail
}

// reads counts the entries that record a read, and checks that each names the operator and the call.
func (it installationTrail) reads(t *testing.T) int {
	t.Helper()
	n := 0
	for _, e := range it.trail(t) {
		if e.Kind != "trail.read" {
			continue
		}
		n++
		if e.ActorKind != "operator" || e.OperatorRef != it.operator || !strings.Contains(string(e.Facts), actortest.Operation) {
			t.Errorf("a read recorded as %+v", e)
		}
	}
	return n
}

func TestAnOperatorPagesTheInstallationsTrailNewestFirstAndEachPageIsInIt(t *testing.T) {
	it := newInstallationTrail(t)
	var got []uuid.UUID
	q := it.window
	q.Limit = 2
	for range 10 {
		ids, next := it.read(t, q)
		got = append(got, ids...)
		if next == uuid.Nil {
			break
		}
		q.Before = next
	}
	want := slices.Clone(it.ids)
	slices.Reverse(want)
	if !slices.Equal(got, want) {
		t.Errorf("read %v, want %v", got, want)
	}
	if n := it.reads(t); n != 5 {
		t.Errorf("five pages left %d entries", n)
	}
}

func TestTheInstallationsTrailIsFilteredAndEveryReadThatAnsweredIsInIt(t *testing.T) {
	it := newInstallationTrail(t)
	ids := it.ids
	for name, c := range map[string]struct {
		q    func(*tenancy.TrailQuery)
		want []uuid.UUID
	}{
		"kind":         {func(q *tenancy.TrailQuery) { q.Kind = "organization.create" }, []uuid.UUID{ids[6], ids[3], ids[0]}},
		"organization": {func(q *tenancy.TrailQuery) { q.Organization = it.org }, []uuid.UUID{ids[7], ids[4], ids[1]}},
		"operator":     {func(q *tenancy.TrailQuery) { q.Operator = it.other }, []uuid.UUID{ids[8], ids[5], ids[2]}},
		"all three": {func(q *tenancy.TrailQuery) {
			q.Kind, q.Organization, q.Operator = "organization.suspend", it.org, it.operator
		}, []uuid.UUID{ids[7], ids[4], ids[1]}},
		"none match": {func(q *tenancy.TrailQuery) { q.Kind, q.Operator = "organization.create", it.other }, nil},
	} {
		q := it.window
		c.q(&q)
		if read, next := it.read(t, q); !slices.Equal(read, c.want) || next != uuid.Nil {
			t.Errorf("%s: read %v, next %v, want %v", name, read, next, c.want)
		}
	}
	e, err := it.cell.TrailEntryByID(it.ctx, ids[4], it.window.From, it.window.Until)
	if err != nil || e.ID != ids[4] || e.OperatorRef != it.operator || e.SubjectOrg != it.org || e.Kind != "organization.suspend" || len(e.Sum) != 32 {
		t.Errorf("by id: %+v, %v", e, err)
	}
	if _, err = it.cell.TrailEntryByID(it.ctx, ids[4], it.window.Until, it.window.Until.AddDate(0, 1, 0)); !errors.Is(err, tenancy.ErrNotFound) {
		t.Errorf("by id outside its window: %v", err)
	}
	// Five filtered reads and the read by id that answered; the one that found nothing is not recorded.
	if n := it.reads(t); n != 6 {
		t.Errorf("%d reads recorded, want 6", n)
	}
}

func TestOnlyAnOperatorReadsTheInstallationsTrailAndARefusalLeavesNothing(t *testing.T) {
	it := newInstallationTrail(t)
	before := it.trail(t)
	large := it.window
	large.Limit = admin.MaxPageSize + 1
	for _, c := range []struct {
		name string
		ctx  context.Context
		q    tenancy.TrailQuery
		want error
	}{
		{"the system", actortest.Job(t.Context(), "jobs.test", uuid.New()), it.window, tenancy.ErrNotOperator},
		{"a person", actortest.User(t.Context(), uuid.New(), uuid.New()), it.window, tenancy.ErrNotOperator},
		{"no caller", t.Context(), it.window, tenancy.ErrNotOperator},
		{"no window", it.ctx, tenancy.TrailQuery{Limit: 1}, tenancy.ErrInvalidTrailQuery},
		{"a large page", it.ctx, large, tenancy.ErrInvalidTrailQuery},
	} {
		if _, rerr := it.cell.ReadTrail(c.ctx, c.q); !errors.Is(rerr, c.want) {
			t.Errorf("%s: %v", c.name, rerr)
		}
		if !errors.Is(c.want, tenancy.ErrNotOperator) {
			continue
		}
		if _, rerr := it.cell.TrailEntryByID(c.ctx, it.ids[0], it.window.From, it.window.Until); !errors.Is(rerr, c.want) {
			t.Errorf("%s by id: %v", c.name, rerr)
		}
	}
	if after := it.trail(t); len(after) != len(before) {
		t.Errorf("a refused read left an entry: %d then %d", len(before), len(after))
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
	checkCellPlans(t, url, at, ids)
}

// checkCellPlans requires each read of the installation's trail to read the key of August 2027 alone.
func checkCellPlans(t *testing.T, url string, at time.Time, ids []uuid.UUID) {
	t.Helper()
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
