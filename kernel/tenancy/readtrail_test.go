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
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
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
	from, until     time.Time
	ctx             context.Context
}

// monthsOf are the months of a window below a position (nil: from its end), as the trail module hands them to the tenancy part.
func monthsOf(from, until time.Time, after *tenancy.TrailPosition) []tenancy.TrailMonth {
	var at *records.Position
	if after != nil {
		at = &records.Position{At: after.At, ID: after.ID}
	}
	var out []tenancy.TrailMonth
	for _, m := range records.Months(from, until, at) {
		out = append(out, tenancy.TrailMonth{From: m.From, Until: m.Until, CursorAt: m.Cursor.At, CursorID: m.Cursor.ID})
	}
	return out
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
	it.from, it.until = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
	it.window = tenancy.TrailQuery{Months: monthsOf(it.from, it.until, nil), Limit: 50}
	it.ctx = actortest.Operator(t.Context(), it.operator, uuid.New())
	return it
}

// read reads one page as the operator and returns its ids and its next position.
func (it installationTrail) read(t *testing.T, q tenancy.TrailQuery) ([]uuid.UUID, *tenancy.TrailPosition) {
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
		if next == nil {
			break
		}
		if len(ids) != 2 {
			t.Fatalf("a page of %d before the last", len(ids))
		}
		q.Months = monthsOf(it.from, it.until, next)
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
		"none match":   {func(q *tenancy.TrailQuery) { q.Kind = "organization.resume" }, nil},
	} {
		q := it.window
		c.q(&q)
		if read, next := it.read(t, q); !slices.Equal(read, c.want) || next != nil {
			t.Errorf("%s: read %v, next %v, want %v", name, read, next, c.want)
		}
	}
	e, err := it.cell.TrailEntryByID(it.ctx, ids[4], it.window.Months)
	if err != nil || e.ID != ids[4] || e.OperatorRef != it.operator || e.SubjectOrg != it.org || e.Kind != "organization.suspend" || len(e.Sum) != 32 {
		t.Errorf("by id: %+v, %v", e, err)
	}
	if _, err = it.cell.TrailEntryByID(it.ctx, ids[4], monthsOf(it.until, it.until.AddDate(0, 1, 0), nil)); !errors.Is(err, tenancy.ErrNotFound) {
		t.Errorf("by id outside its window: %v", err)
	}
	if _, err = it.cell.ReadTrail(it.ctx, tenancy.TrailQuery{Kind: "organization.create", Operator: it.other, Months: it.window.Months, Limit: 1}); !errors.Is(err, tenancy.ErrInvalidTrailQuery) {
		t.Errorf("two filters: %v", err)
	}
	// Four filtered reads and the read by id that answered; the one that found nothing and the refused one are not recorded.
	if n := it.reads(t); n != 5 {
		t.Errorf("%d reads recorded, want 5", n)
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
		if _, rerr := it.cell.TrailEntryByID(c.ctx, it.ids[0], it.window.Months); !errors.Is(rerr, c.want) {
			t.Errorf("%s by id: %v", c.name, rerr)
		}
	}
	if after := it.trail(t); len(after) != len(before) {
		t.Errorf("a refused read left an entry: %d then %d", len(before), len(after))
	}
}

// Every statement of a read of the installation's trail, for each filter and the whole trail, rare, absent and common values,
// with no statistics and fresh ones, planned for any value and for its values, held to indexes as the reads are, walks the index
// it is written for in its month's partition and reads only the rows it returns.
func TestEveryStatementOfAReadOfTheInstallationsTrailReadsOnlyWhatItReturns(t *testing.T) {
	_, url := wall.NewCellAt(t)
	org, operator := uuid.New(), uuid.New()
	at := time.Date(2027, 8, 1, 0, 0, 0, 0, time.UTC)
	var written []ledgerfix.CellEntry
	for i := range uint32(3000) {
		e := ledgerfix.CellEntry{N: i, TxnAt: at.Add(time.Duration(i) * time.Minute), Kind: "organization.list", Operator: operator, Organization: uuid.New()}
		if i == 5 {
			e.Kind, e.Organization, e.Operator = "organization.suspend", org, uuid.New()
		}
		written = append(written, e)
	}
	testlib.HoldAnalyze(t, url, "kernel.cell_entries")
	ids := ledgerfix.WriteCell(t, url, written)
	dir := "kernel/tenancy/internal/tenancydb"
	hold := testlib.GeneratedQuery(t, "kernel/data", "holdToIndexes")
	lit := func(s string) string { return "'" + s + "'" }
	ts := func(at time.Time) string { return lit(at.Format(time.RFC3339)) + "::timestamptz" }
	uid := func(id uuid.UUID) string { return lit(id.String()) + "::uuid" }
	window := func(from, until time.Time) []string {
		return []string{ts(from), ts(until), ts(until), uid(uuid.Max), "51"}
	}
	month := window(at, at.AddDate(0, 1, 0))
	hour := window(at.Add(1000*time.Minute), at.Add(1060*time.Minute))
	cases := []struct {
		name, query, value, index string
		want                      int64
	}{
		{"the whole trail", "listCellEntriesNewest", "", records.InstallationTimeIndex, 51},
		{"a common kind", "listCellEntriesOfKind", lit("organization.list"), records.InstallationKindIndex, 51},
		{"a rare kind", "listCellEntriesOfKind", lit("organization.suspend"), records.InstallationKindIndex, 1},
		{"an absent kind", "listCellEntriesOfKind", lit("organization.resume"), records.InstallationKindIndex, 0},
		{"a common operator", "listCellEntriesOfOperator", uid(operator), records.InstallationOperatorIndex, 51},
		{"an absent operator", "listCellEntriesOfOperator", uid(uuid.New()), records.InstallationOperatorIndex, 0},
		{"a rare Organization", "listCellEntriesOfOrganization", uid(org), records.InstallationOrganizationIndex, 1},
		{"an absent Organization", "listCellEntriesOfOrganization", uid(uuid.New()), records.InstallationOrganizationIndex, 0},
	}
	for _, stats := range []string{"none", "fresh"} {
		if stats == "fresh" {
			testlib.Analyze(t, url, "kernel.cell_entries")
		}
		for _, mode := range []testlib.PlanMode{testlib.Generic, testlib.Custom} {
			for _, c := range cases {
				for name, win := range map[string][]string{"a month": month, "an hour": hour} {
					args := win
					if c.value != "" {
						args = append([]string{c.value}, win...)
					}
					plan := testlib.ExplainBound(t, url, "", mode, hold, dir, c.query, args...)
					want := c.want
					if name == "an hour" && want == 1 {
						want = 0
					}
					if !walksOnly(plan, "cell_entries_2027_08", c.index, want) {
						t.Errorf("%s, %s, %s, %s: read %d, sorted %d, returned %d, want %d; touched %v, %d buffers", stats, mode, c.name, name, plan.Read, plan.Sorted, plan.Returned, want, plan.Touched, plan.Buffers)
					}
				}
			}
		}
	}
	plan := testlib.ExplainBound(t, url, "", testlib.Generic, hold, dir, "getCellEntry", uid(ids[7]), ts(at), ts(at.AddDate(0, 1, 0)))
	if plan.Read != 1 || len(plan.Indexes) != 1 || plan.Indexes[0] != "cell_entries_2027_08_pkey" {
		t.Errorf("by id: read %d by %v", plan.Read, plan.Indexes)
	}
}

// walksOnly is whether a plan walked only the given index of the given partition, read exactly the want rows it returned, sorted
// and discarded nothing, compiled nothing, and stayed within the buffers of a page of 51: 4 + 2 for each row.
func walksOnly(plan testlib.Plan, partition, index string, want int64) bool {
	switch {
	case plan.Returned != want || plan.Read != want || plan.Discarded != 0 || plan.Sorted != 0 || len(plan.SeqScans) != 0 || plan.JIT:
		return false
	case len(plan.Indexes) != 1 || plan.Indexes[0] != data.PartitionIndexName(partition, index):
		return false
	case len(plan.Touched) > 1 || len(plan.Touched) == 1 && plan.Touched[0] != partition:
		return false
	}
	return plan.Buffers <= 4+2*51
}
