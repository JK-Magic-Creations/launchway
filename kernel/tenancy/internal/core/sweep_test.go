package core

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// seedWidgets writes n widgets for the Organization in one transaction.
func seedWidgets(t *testing.T, o Organization, n int) {
	t.Helper()
	err := InOrg(t.Context(), OrgScope(o), Options{}, func(ctx context.Context, tx Tx) error {
		q := fixturedb.New(tx)
		for i := range n {
			if _, err := q.CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: o.ID(), ID: newID(t), Name: fmt.Sprintf("w-%05d", i)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// rowsLeft counts what an Organization holds, through the door the sweep uses (the one that serves it while it is deleted).
func rowsLeft(t *testing.T, w *world, o Organization) int64 {
	t.Helper()
	var n int64
	err := w.cell.inOrg(t.Context(), o.ID(), Options{ReadOnly: true}, modeSweep, func(ctx context.Context, tx Tx) (err error) {
		n, err = fixturedb.New(tx).CountVisibleWidgets(ctx)
		return err
	})
	if err != nil && !errors.Is(err, ErrInvalidState) {
		t.Fatal(err)
	}
	return n
}

func TestTheSweepDeletesAnOrganizationInBatchesAndItsRowLast(t *testing.T) {
	w := newWorld(t)
	seedWidgets(t, w.a, 2500)
	seedWidgets(t, w.b, 30)
	for o, n := range map[Organization]int64{w.a: 5, w.b: 6} {
		if err := w.cell.SetLimit(t.Context(), o, LimitRunningJobs, n); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{}); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("a sweep of an Organization that is not being deleted: %v", err)
	}
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	// Two batches of a thousand, then the call gives the worker back: the Organization is not done and still there.
	res, err := w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{BatchSize: 1000, MaxBatches: 2})
	if err != nil || res.Done || res.Removed != 2000 || res.Batches != 2 {
		t.Fatalf("first call: %+v, %v", res, err)
	}
	if got := rowsLeft(t, w, w.a); got != 500 {
		t.Fatalf("%d rows left after two batches, want 500", got)
	}
	if o, gerr := w.cell.GetByID(t.Context(), w.a.ID()); gerr != nil || o.State() != Deleting {
		t.Fatalf("the Organization's own row moved early: %v, %v", o.State(), gerr)
	}
	finishSweep(t, w)
	assertSweepLeftOthersAlone(t, w)
}

// finishSweep is the second call: it picks up where the rows are and finishes.
// A bound below the number of walled tables still ends the deletion: a call starts again at the first table, and a statement that
// finds a table empty does not use up the call's batches, so the calls get further each time instead of going round the first
// tables for ever.
func TestASweepBoundBelowTheNumberOfTablesStillFinishes(t *testing.T) {
	w := newWorld(t)
	seedWidgets(t, w.a, 3)
	if err := w.cell.SetLimit(t.Context(), w.a, LimitRunningJobs, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	plan, err := w.cell.sweptTables(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.app) < 3 {
		t.Fatalf("%d walled tables: the test needs more tables than the bound", len(plan.app))
	}
	var calls int
	for res := (SweepResult{}); !res.Done; calls++ {
		if calls == 10 {
			t.Fatalf("the sweep did not end in %d calls of one batch each, over %d tables", calls, len(plan.app))
		}
		if res, err = w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{BatchSize: 1000, MaxBatches: 1}); err != nil || res.Batches > 1 {
			t.Fatalf("call %d: %+v, %v", calls+1, res, err)
		}
	}
	if o, gerr := w.cell.GetByID(t.Context(), w.a.ID()); gerr != nil || o.State() != Deleted {
		t.Fatalf("the Organization is %s, %v", o.State(), gerr)
	}
}

func finishSweep(t *testing.T, w *world) {
	t.Helper()
	// The next call picks up where the rows are and finishes.
	res, err := w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{BatchSize: 1000})
	if err != nil || !res.Done || res.Removed != 501 {
		t.Fatalf("second call: %+v, %v (the 500 widgets and the limit)", res, err)
	}
	o, err := w.cell.GetByID(t.Context(), w.a.ID())
	if err != nil || o.State() != Deleted {
		t.Fatalf("the Organization is %s, %v", o.State(), err)
	}
}

// assertSweepLeftOthersAlone checks B is as it was after A's sweep, and that sweeping again or sweeping nobody behaves.
func assertSweepLeftOthersAlone(t *testing.T, w *world) {
	t.Helper()
	// B is as it was: its rows, its limit and its state.
	if got := visible(t, w.b, Options{ReadOnly: true}); got != 30 {
		t.Errorf("B holds %d widgets, want 30", got)
	}
	if got := limitOf(t, w.b, LimitRunningJobs); got != 6 {
		t.Errorf("B's limit is %d, want 6", got)
	}
	if b, gerr := w.cell.GetByID(t.Context(), w.b.ID()); gerr != nil || b.State() != Active {
		t.Errorf("B is %s, %v", b.State(), gerr)
	}
	// A sweep of what is already deleted does nothing and says so; of what does not exist, fails.
	if res, err := w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{}); err != nil || !res.Done || res.Batches != 0 {
		t.Errorf("a second sweep: %+v, %v", res, err)
	}
	if _, err := w.cell.Sweep(t.Context(), newID(t), SweepOptions{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a sweep of nobody: %v", err)
	}
}

func TestTheSweepFindsTheTablesFromTheCatalogue(t *testing.T) {
	w := newWorld(t)
	tables, err := w.cell.sweptTables(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var names, ledger []string
	for _, tb := range tables.app {
		names = append(names, tb.Schema+"."+tb.Name)
	}
	for _, tb := range tables.ledger {
		ledger = append(ledger, tb.Schema+"."+tb.Name)
	}
	want := []string{"fixture.widgets", "kernel.blob_candidates", "kernel.blob_growing", "kernel.blob_growing_parts", "kernel.blob_holds", "kernel.blob_objects", "kernel.blob_parts",
		"kernel.blob_placements", "kernel.blob_quota_changes", "kernel.blob_quota_slices", "kernel.blob_quota_totals", "kernel.blob_refs",
		"kernel.blob_sessions", "kernel.delegation_uses", "kernel.delegations", "kernel.external_identities", "kernel.graph_edges", "kernel.graph_evidence", "kernel.graph_nodes", "kernel.graph_scopes", "kernel.graph_subjects", "kernel.idempotency_keys", "kernel.identity_ceremonies", "kernel.identity_connections",
		"kernel.invitations", "kernel.jobs", "kernel.member_invitations", "kernel.member_names", "kernel.members", "kernel.module_settings", "kernel.org_keys",
		"kernel.organization_limits", "kernel.organization_profiles", "kernel.project_aliases", "kernel.project_hook_marks", "kernel.project_settings", "kernel.projects", "kernel.resource_days", "kernel.resource_reports", "kernel.resource_work", "kernel.resources",
		"kernel.service_accounts", "kernel.station_claim_assertions", "kernel.station_items", "kernel.station_join_codes",
		"kernel.station_objects", "kernel.station_pools", "kernel.station_seen", "kernel.stations", "kernel.token_use", "kernel.tokens", "kernel.variable_changes", "kernel.variables"}
	if fmt.Sprint(names) != fmt.Sprint(want) {
		t.Fatalf("the sweep would visit %v, want %v: the kernel's own walled tables (limits, settings of modules, jobs, keys, profiles, members, invitations, idempotency keys, blob storage, Projects, Stations, service accounts, API tokens and identity providers) and the module's, nothing else", names, want)
	}
	if want = []string{"kernel.record_entries", "kernel.record_private"}; fmt.Sprint(ledger) != fmt.Sprint(want) {
		t.Fatalf("the sweep would delete the ledger from %v on the owner login, want %v", ledger, want)
	}
}

// The query that asks whether an Organization still has a ledger names the tables the pinned list marks erased, all of them.
func TestTheQueryOfTheLedgerNamesEveryErasedTable(t *testing.T) {
	text, err := os.ReadFile(filepath.Join(testlib.Root(t), "kernel", "tenancy", "queries", "sweep.sql"))
	if err != nil {
		t.Fatal(err)
	}
	_, query, _ := strings.Cut(string(text), "-- name: LedgerHoldsRows")
	for _, tb := range data.AppendOnly() {
		if strings.Contains(query, "FROM "+tb.Name+" ") != tb.Erased {
			t.Errorf("the query and the pinned list disagree about %s (erased %v)", tb.Name, tb.Erased)
		}
	}
}

// noDelete is a source of migrations that takes the right to delete the module's widgets from the application login.
//
//go:embed testdata/nodelete/*.sql
var noDelete embed.FS

// A table of Organizations the application login may not delete from, that is not on the list of the tables that only grow, is
// an error a deletion stops at before it begins: the sweep could never empty the table, and must not finish a deletion that
// leaves rows there.
func TestATableTheSweepCannotEmptyStopsTheSweep(t *testing.T) {
	url := testlib.DatabaseURL(t, fixture.Source(), data.Source{Name: "nodelete", FS: noDelete, Dir: "testdata/nodelete"})
	pool, err := data.Open(t.Context(), data.Config{URL: url, LockTimeout: 400 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	c := cellOn(t, pool, "c1")
	o := mustCreate(t, c, "stuck")
	_, err = c.BeginDeletion(t.Context(), o.ID())
	got, gerr := c.GetByID(t.Context(), o.ID())
	if !errors.Is(err, ErrCannotSweep) || gerr != nil || got.State() != Active {
		t.Errorf("beginning a deletion with a table it cannot empty: %v; then %v, %v", err, got.State(), gerr)
	}
}

func TestTheSweepStatementDeletesOnlyTheBoundOrganizationsRows(t *testing.T) {
	w := newWorld(t)
	seedWidgets(t, w.a, 5)
	seedWidgets(t, w.b, 4)
	for _, o := range []Organization{w.a, w.b} {
		if _, err := w.cell.BeginDeletion(t.Context(), o.ID()); err != nil {
			t.Fatal(err)
		}
	}
	removed := func(o Organization, size int32) (int64, error) {
		var n int64
		err := w.cell.inOrg(t.Context(), o.ID(), Options{}, modeSweep, func(ctx context.Context, tx Tx) (err error) {
			n, err = tenancydb.New(tx).SweepBatch(ctx, tenancydb.SweepBatchParams{SchemaName: "fixture", TableName: "widgets", BatchSize: size})
			return err
		})
		return n, err
	}
	if n, err := removed(w.b, 3); err != nil || n != 3 {
		t.Fatalf("a batch of 3: %d, %v", n, err)
	}
	if got := rowsLeft(t, w, w.a); got != 5 {
		t.Errorf("A holds %d widgets after B's sweep, want 5", got)
	}
	if got := rowsLeft(t, w, w.b); got != 1 {
		t.Errorf("B holds %d widgets after a batch of 3 of 4", got)
	}
	if _, err := removed(w.b, 0); err == nil {
		t.Error("a batch of no rows was accepted")
	}
}

// The statement checks the state itself: bound to an Organization that is not being deleted, it deletes nothing and fails,
// whoever calls it and however the transaction was bound.
func TestTheSweepStatementRefusesAnOrganizationThatIsNotBeingDeleted(t *testing.T) {
	w := newWorld(t)
	seedWidgets(t, w.a, 3)
	for _, state := range []State{Active, Suspended} {
		if state == Suspended {
			if _, err := w.cell.Suspend(t.Context(), w.a.ID()); err != nil {
				t.Fatal(err)
			}
		}
		err := InOrg(t.Context(), OrgScope(w.a), Options{ReadOnly: state == Suspended}, func(ctx context.Context, tx Tx) error {
			_, e := tenancydb.New(tx).SweepBatch(ctx, tenancydb.SweepBatchParams{SchemaName: "fixture", TableName: "widgets", BatchSize: 10})
			return e
		})
		if err == nil {
			t.Errorf("the sweep statement ran on an %s Organization", state)
		}
		if got := visible(t, w.a, Options{ReadOnly: true}); got != 3 {
			t.Errorf("an %s Organization holds %d widgets after the refused sweep, want 3", state, got)
		}
	}
}

func TestTheSweepStatementRefusesWhatItShould(t *testing.T) {
	w := newWorld(t)
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	other := func(schema, table string) error {
		return w.cell.inOrg(t.Context(), w.a.ID(), Options{}, modeSweep, func(ctx context.Context, tx Tx) error {
			_, err := tenancydb.New(tx).SweepBatch(ctx, tenancydb.SweepBatchParams{SchemaName: schema, TableName: table, BatchSize: 10})
			return err
		})
	}
	if err := other("kernel", "schema_migrations"); err == nil {
		t.Error("a table with no org_id was swept")
	}
	if err := other("kernel", "organizations"); err == nil {
		t.Error("the table of Organizations was swept")
	}
	if err := other("nowhere", "nothing"); err == nil {
		t.Error("a table that is not there was swept")
	}
	unbound := Global(t.Context(), w.cell, "test.sweep", func(ctx context.Context, tx data.DBTX) error {
		_, err := tenancydb.New(tx).SweepBatch(ctx, tenancydb.SweepBatchParams{SchemaName: "fixture", TableName: "widgets", BatchSize: 10})
		return err
	})
	if unbound == nil {
		t.Error("the sweep ran bound to no Organization")
	}
}
