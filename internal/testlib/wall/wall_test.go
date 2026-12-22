package wall

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdbcalls"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/leaky"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/leaky/leakydb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/leaky/leakydbcalls"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

func newV7(t testing.TB) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func exampleModule(t testing.TB) Module[notesdb.Queries] {
	return Module[notesdb.Queries]{
		Name:       example.Name,
		Migrations: example.Migrations(),
		New:        func(tx tenancy.Tx) *notesdb.Queries { return notesdb.New(tx) },
		Calls:      notesdbcalls.Calls(),
		Seed: func(ctx context.Context, q *notesdb.Queries, org uuid.UUID, tag string) error {
			for _, body := range []string{tag + " first note", tag + " second note"} {
				id := newV7(t)
				if _, err := q.AddNote(ctx, notesdb.AddNoteParams{OrgID: org, ID: id, Body: body}); err != nil {
					return err
				}
				if err := q.CountRead(ctx, notesdb.CountReadParams{OrgID: org, ID: id}); err != nil {
					return err
				}
				if _, err := q.AddTag(ctx, notesdb.AddTagParams{OrgID: org, ID: newV7(t), NoteID: id, Tag: tag}); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

func leakyModule(t testing.TB) Module[leakydb.Queries] {
	return Module[leakydb.Queries]{
		Name:       leaky.Name,
		Migrations: leaky.Migrations(),
		New:        func(tx tenancy.Tx) *leakydb.Queries { return leakydb.New(tx) },
		Calls:      leakydbcalls.Calls(),
		Seed: func(ctx context.Context, q *leakydb.Queries, org uuid.UUID, tag string) error {
			if _, err := q.AddScrap(ctx, leakydb.AddScrapParams{OrgID: org, ID: newV7(t), Body: tag + " scrap"}); err != nil {
				return err
			}
			if _, err := q.AddName(ctx, leakydb.AddNameParams{OrgID: org, ID: newV7(t), Name: "name " + tag}); err != nil {
				return err
			}
			if _, err := q.AddLooseRead(ctx, leakydb.AddLooseReadParams{OrgID: org, ID: newV7(t), Body: tag + " loose read"}); err != nil {
				return err
			}
			if _, err := q.AddLooseInsert(ctx, leakydb.AddLooseInsertParams{OrgID: org, ID: newV7(t), Body: tag + " loose insert"}); err != nil {
				return err
			}
			if _, err := q.AddLooseUpdate(ctx, leakydb.AddLooseUpdateParams{OrgID: org, ID: newV7(t), Body: tag + " loose update"}); err != nil {
				return err
			}
			_, err := q.AddHelperRow(ctx, leakydb.AddHelperRowParams{ID: newV7(t), OwnerTag: tag, Body: tag + " helper"})
			return err
		},
	}
}

func kinds(res Result) map[Kind][]Finding {
	out := map[Kind][]Finding{}
	for _, f := range res.Findings {
		out[f.Kind] = append(out[f.Kind], f)
	}
	return out
}

func TestTheSuitePassesTheExampleModuleAndSawEverythingInIt(t *testing.T) {
	res := Check(t, exampleModule(t))
	if len(res.Findings) != 0 {
		t.Fatalf("findings: %v", res.Findings)
	}
	if !slices.Equal(res.Tables, []string{"example.notes", "example.reads", "example.tags"}) || !slices.Equal(res.Queries, []string{"AddNote", "AddTag", "CountRead", "DeleteNote", "EraseNotes", "EraseReads", "GetNote", "ListNotes", "ReadsOf", "RenameNote", "TagsOf"}) {
		t.Fatalf("the suite saw tables %v and queries %v", res.Tables, res.Queries)
	}
	Run(t, exampleModule(t))
}

func TestTheSuiteFailsOnALeakyModule(t *testing.T) {
	res := Check(t, leakyModule(t))
	got := kinds(res)
	if len(got[NotWalled]) != 1 || got[NotWalled][0].Table != "leaky.scraps" {
		t.Errorf("the table that was never walled: %v", got[NotWalled])
	}
	if len(got[UnboundSeesRows]) != 1 {
		t.Errorf("a transaction bound to no Organization sees the rows: %v", got[UnboundSeesRows])
	}
	reads := map[string]bool{}
	for _, f := range got[ReadLeak] {
		reads[f.Query] = true
	}
	if !reads["ListScraps"] || !reads["RewriteScrap"] {
		t.Errorf("the queries that returned the other Organization's rows: %v", got[ReadLeak])
	}
	writes := map[string]bool{}
	for _, f := range got[WriteLeak] {
		writes[f.Query] = true
	}
	if !writes["RewriteScrap"] {
		t.Errorf("the query that changed the other Organization's row: %v", got[WriteLeak])
	}
}

// The owner login's checks each bite: a table that was never walled trips all of them, and each table loose in exactly one
// way trips exactly the check for that way, so deleting any one check fails here.
func TestTheOwnerChecksEachFindTheirOwnLooseness(t *testing.T) {
	details := map[string][]string{}
	for _, f := range kinds(Check(t, leakyModule(t)))[OwnerReachesWall] {
		details[f.Table] = append(details[f.Table], f.Detail)
	}
	has := func(table, want string) bool {
		return slices.ContainsFunc(details[table], func(d string) bool { return strings.HasPrefix(d, want) })
	}
	for _, want := range []string{DetailUnboundRead, DetailBoundRead, DetailUnboundDelete, DetailUnboundUpdate, DetailUnboundInsert, DetailInsertOther, DetailMoveOther} {
		if !has("leaky.scraps", want) {
			t.Errorf("the table that was never walled escaped the check %q: %v", want, details["leaky.scraps"])
		}
	}
	for table, want := range map[string]string{"leaky.loose_reads": DetailBoundRead, "leaky.loose_inserts": DetailInsertOther, "leaky.loose_updates": DetailMoveOther} {
		if len(details[table]) != 1 || !has(table, want) {
			t.Errorf("%s: want exactly %q, got %v", table, want, details[table])
		}
	}
	for _, table := range []string{"leaky.names"} {
		if len(details[table]) != 0 {
			t.Errorf("%s is walled and the owner reached it: %v", table, details[table])
		}
	}
}

// One leak of each class is caught: a parameter that names the Organization, a count of everyone's rows, a unique index
// across Organizations, and a helper table with no Organization column.
func TestTheSuiteCatchesEachClassOfLeak(t *testing.T) {
	got := kinds(Check(t, leakyModule(t)))
	hasQuery := func(k Kind, q string) bool {
		return slices.ContainsFunc(got[k], func(f Finding) bool { return f.Query == q })
	}
	if !hasQuery(ReadLeak, "ListScrapsFor") {
		t.Errorf("the query that takes the Organization as a parameter: %v", got[ReadLeak])
	}
	if !hasQuery(AggregateLeak, "CountScraps") {
		t.Errorf("the count of every Organization's rows: %v", got[AggregateLeak])
	}
	if len(got[UniqueOracle]) == 0 {
		t.Errorf("the unique index that spans Organizations: %v", got[UniqueOracle])
	}
	if !slices.ContainsFunc(got[NoScopeColumn], func(f Finding) bool { return f.Table == "leaky.helper_rows" }) {
		t.Errorf("the helper table with no Organization column: %v", got[NoScopeColumn])
	}
}

func TestAQueryWithAnArgumentOfATypeTheTableCannotMakeIsAFinding(t *testing.T) {
	tg := targetOf(exampleModule(t))
	for i := range tg.calls {
		if tg.calls[i].name == "GetNote" {
			tg.calls[i].unsupported = []string{"chan int"}
		}
	}
	got := kinds(run(t, tg))
	if len(got[CannotCall]) != 1 || got[CannotCall][0].Query != "GetNote" {
		t.Errorf("a query with an argument the table cannot make: %v", got[CannotCall])
	}
	tg.tune = func(string, any) {}
	if got := kinds(run(t, tg)); len(got[CannotCall]) != 0 {
		t.Errorf("a module with a Tune function takes the argument on: %v", got[CannotCall])
	}
}

func TestAModuleNeedsACallTable(t *testing.T) {
	m := exampleModule(t)
	if got := m.missing(); got != "" {
		t.Fatalf("a whole module lacks %q", got)
	}
	for name, mutate := range map[string]func(*Module[notesdb.Queries]){
		"name": func(m *Module[notesdb.Queries]) { m.Name = "" },
		"new":  func(m *Module[notesdb.Queries]) { m.New = nil },
		"seed": func(m *Module[notesdb.Queries]) { m.Seed = nil },
	} {
		whole := exampleModule(t)
		mutate(&whole)
		if whole.missing() == "" {
			t.Errorf("a module with no %s was accepted", name)
		}
	}
}

func TestTheSuiteRefusesATableSeedLeftEmpty(t *testing.T) {
	m := exampleModule(t)
	m.Seed = func(context.Context, *notesdb.Queries, uuid.UUID, string) error { return nil }
	got := kinds(Check(t, m))
	if len(got[EmptyTable]) != 6 { // each of the three tables, for each of the two Organizations
		t.Errorf("a table with no rows for either Organization: %v", got[EmptyTable])
	}
}

func TestTheSuiteSaysWhenItCannotCallAQueryAndTuneFixesIt(t *testing.T) {
	m := exampleModule(t)
	m.Tune = func(query string, params any) {
		if p, ok := params.(*notesdb.AddNoteParams); ok && query == "AddNote" {
			p.Body = ""
		}
	}
	got := kinds(Check(t, m))
	if len(got[CannotCall]) != 1 || got[CannotCall][0].Query != "AddNote" {
		t.Errorf("a query that cannot be called with the values the suite made: %v", got[CannotCall])
	}
	m.Tune = func(query string, params any) {
		if p, ok := params.(*notesdb.AddNoteParams); ok && query == "AddNote" {
			p.Body = "tuned " + p.Body
		}
	}
	if res := Check(t, m); len(res.Findings) != 0 {
		t.Errorf("a tuned module: %v", res.Findings)
	}
}

func TestAFindingReadsAsASentence(t *testing.T) {
	f := Finding{Kind: ReadLeak, Table: "x.y", Query: "Q", Detail: "d"}
	if got := f.String(); got != `read-leak: table x.y, query Q: d` {
		t.Errorf("got %q", got)
	}
}

func TestAKernelPartNamesItsTablesAndOnlyThoseAreLookedAt(t *testing.T) {
	m := exampleModule(t)
	m.Name = "kernel"
	m.Migrations = module.Migrations{}
	m.Tables = []string{"organizations", "no_such_table"}
	res := Check(t, m)
	if !slices.Equal(res.Tables, []string{"kernel.organizations"}) {
		t.Errorf("looked at %v, want only kernel.organizations", res.Tables)
	}
	var kinds []Kind
	for _, f := range res.Findings {
		if f.Kind == NoScopeColumn {
			kinds = append(kinds, f.Kind)
		}
	}
	if len(kinds) != 2 {
		t.Errorf("want a finding for the table without a scope column and one for the table that is not there; got %v", res.Findings)
	}
}

func TestABoundPlanSeesTheRowsOfItsOrganizationAndAnUnboundOneSeesNone(t *testing.T) {
	cell, url := NewCellAt(t, SourceOf(example.Name, example.Migrations()))
	o, err := cell.Create(t.Context(), admin.CreateParams{Slug: "plan-a"})
	if err != nil {
		t.Fatal(err)
	}
	err = tenancy.InOrg(t.Context(), admin.OrgScope(o), tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		for range 3 {
			if _, aerr := notesdb.New(tx).AddNote(ctx, notesdb.AddNoteParams{OrgID: o.ID(), ID: uuid.New(), Body: "x"}); aerr != nil {
				return aerr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := "internal/testlib/wall/example/notesdb"
	args := []string{"'" + o.ID().String() + "'::uuid", "'00000000-0000-0000-0000-000000000000'::uuid", "10"}
	if p := testlib.ExplainGeneric(t, url, dir, "listNotes", args...); p.Returned != 0 {
		t.Errorf("an unbound plan returned %d rows", p.Returned)
	}
	if p := testlib.ExplainGenericBound(t, url, o.ID().String(), dir, "listNotes", args...); p.Returned != 3 {
		t.Errorf("a bound plan returned %d rows, want 3", p.Returned)
	}
}

// DeleteOrganization deletes an Organization as an operator does and sweeps until the deletion ends, so the Organization is gone
// from the cell, and leaves another Organization of the cell as it was.
func TestDeleteOrganizationSweepsTheOrganizationAwayAndOnlyIt(t *testing.T) {
	cell, _ := NewCellAt(t, SourceOf(example.Name, example.Migrations()))
	gone, kept := NewOrganization(t, cell, "erase-a"), NewOrganization(t, cell, "erase-b")
	DeleteOrganization(t, cell, gone, 10)
	for _, c := range []struct {
		scope tenancy.Scope
		want  tenancy.State
	}{{gone, tenancy.Deleted}, {kept, tenancy.Active}} {
		o, err := cell.GetByID(t.Context(), c.scope.Organization().ID())
		if err != nil || o.State() != c.want {
			t.Errorf("%s: state %v, want %v (%v)", c.scope.Organization().ID(), o.State(), c.want, err)
		}
	}
}

// failing stands in for a test that a helper ends: it keeps what the helper said. The helper goes on after it, which a real test does not.
type failing struct {
	testing.TB
	said string
}

func (*failing) Helper() {}

func (f *failing) Fatalf(format string, args ...any) {
	f.said = fmt.Sprintf(format, args...)
}

// LocksHeld names the tables a transaction touched, a read as much as a write, only those of the schema whose names begin with the prefix, and
// the advisory locks; it fails the test when it cannot look.
func TestLocksHeldListsWhatTheTransactionTouchedAndNothingElse(t *testing.T) {
	cell, _ := NewCellAt(t, SourceOf(example.Name, example.Migrations()))
	scope := NewOrganization(t, cell, "locks")
	org := scope.Organization().ID()
	relations := func(held []string) []string {
		return slices.DeleteFunc(held, func(l string) bool { return l == "advisory" })
	}
	if err := InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		begun := LocksHeld(ctx, t, tx, "example", "")
		if !slices.Contains(begun, "advisory") {
			t.Errorf("a transaction that may write holds the lock of its Organization, and it is not listed: %q", begun)
		}
		if got := relations(begun); len(got) != 0 {
			t.Errorf("a transaction that has touched nothing holds %q", got)
		}
		if _, err := notesdb.New(tx).GetNote(ctx, notesdb.GetNoteParams{OrgID: org, ID: newV7(t)}); !tenancy.IsNoRows(err) {
			t.Errorf("a note that is not there: %v", err)
		}
		if got := LocksHeld(ctx, t, tx, "example", ""); !slices.Contains(got, "relation notes") || slices.Contains(got, "relation tags") {
			t.Errorf("after a read of the notes and of no tag it holds %q", got)
		}
		if got := relations(LocksHeld(ctx, t, tx, "example", "tag")); len(got) != 0 {
			t.Errorf("of the tables whose names begin with tag, which it did not touch, it holds %q", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	stub := &failing{TB: t}
	looked := errors.New("the unit of work ends here")
	if err := InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		if got := LocksHeld(ctx, stub, tx, "no_such_schema", ""); len(got) != 0 {
			t.Errorf("of a schema that is not there it lists %q", got)
		}
		return looked
	}); !errors.Is(err, looked) {
		t.Errorf("the unit of work ended with %v, want its own error", err)
	}
	if !strings.HasPrefix(stub.said, "wall: read the locks of the session: ") {
		t.Errorf("of a schema that is not there it said %q", stub.said)
	}
}

// StatementsThatWrote counts statements and not rows: rows written one by one count each, a statement that writes them all counts once, and what
// an earlier transaction wrote does not count.
func TestStatementsThatWroteCountsStatementsAndNotRows(t *testing.T) {
	cell, _ := NewCellAt(t, SourceOf(example.Name, example.Migrations()))
	scope := NewOrganization(t, cell, "statements")
	org := scope.Organization().ID()
	if err := InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		for range 3 {
			if _, err := notesdb.New(tx).AddNote(ctx, notesdb.AddNoteParams{OrgID: org, ID: newV7(t), Body: "x"}); err != nil {
				return err
			}
		}
		if got := StatementsThatWrote(ctx, t, tx, "example", "notes"); got != 3 {
			t.Errorf("three notes written one by one: %d statements", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if got := StatementsThatWrote(ctx, t, tx, "example", "notes"); got != 0 {
			t.Errorf("a transaction that wrote nothing: %d statements", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// ScopeOf finds an Organization that was made before, and says so when there is none; SweepBatches runs no more than it is given and says
// whether the Organization is gone.
func TestAnOrganizationIsFoundByItsIDAndSweptABatchAtATime(t *testing.T) {
	cell, _ := NewCellAt(t, SourceOf(example.Name, example.Migrations()))
	id := NewOrganization(t, cell, "found").Organization().ID()
	if scope, err := ScopeOf(t.Context(), cell, id); err != nil || scope.Organization().ID() != id {
		t.Errorf("found %v, %v", scope.Organization().ID(), err)
	}
	if _, err := ScopeOf(t.Context(), cell, uuid.New()); !errors.Is(err, tenancy.ErrNotFound) {
		t.Errorf("an Organization that is not there: %v, want ErrNotFound", err)
	}
	op := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	if _, err := cell.BeginDeletion(op, id); err != nil {
		t.Fatal(err)
	}
	for range 50 {
		done, err := SweepBatches(op, cell, id, 1)
		if err != nil {
			t.Fatal(err)
		}
		if done {
			return
		}
	}
	t.Error("the sweep did not end in 50 batches")
}
