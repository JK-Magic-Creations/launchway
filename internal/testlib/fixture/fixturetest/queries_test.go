package fixturetest_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
)

// bound returns queries on a transaction that is rolled back when the test ends, bound to one Organization.
func bound(t *testing.T, org uuid.UUID) *fixturedb.Queries {
	t.Helper()
	pool := testlib.Database(t, fixture.Source())
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tx.Rollback(context.WithoutCancel(t.Context())); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			t.Error(err)
		}
	})
	q := fixturedb.New(pool).WithTx(tx)
	if err := q.SetOrg(t.Context(), org.String()); err != nil {
		t.Fatal(err)
	}
	return q
}

// The generated queries run against the real schema, as the application login.
func TestWidgetQueriesRunAgainstTheMigratedSchema(t *testing.T) {
	org, id := uuid.New(), uuid.New()
	q := bound(t, org)
	ctx := t.Context()
	if _, err := q.CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: org, ID: id, Name: "a"}); err != nil {
		t.Fatal(err)
	}
	got, err := q.GetWidget(ctx, fixturedb.GetWidgetParams{OrgID: org, ID: id})
	if err != nil || got.Name != "a" {
		t.Fatalf("get: %+v, %v", got, err)
	}
	if _, err = q.RenameWidget(ctx, fixturedb.RenameWidgetParams{OrgID: org, ID: id, Name: "b"}); err != nil {
		t.Fatal(err)
	}
	list, err := q.ListWidgets(ctx, org)
	if err != nil || len(list) != 1 || list[0].Name != "b" {
		t.Fatalf("list: %+v, %v", list, err)
	}
	if n, err := q.CountVisibleWidgets(ctx); err != nil || n != 1 {
		t.Fatalf("count: %d, %v", n, err)
	}
}

func TestServerQueriesRun(t *testing.T) {
	q := bound(t, uuid.New())
	ctx := t.Context()
	if err := q.Sleep(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if ok, err := q.DatabaseExists(ctx, "no_such_database"); err != nil || ok {
		t.Fatalf("exists: %v, %v", ok, err)
	}
	if name, err := q.LoginName(ctx); err != nil || name != testlib.AppLogin {
		t.Fatalf("login: %q, %v", name, err)
	}
	if v, err := q.Setting(ctx, "statement_timeout"); err != nil || v == "" {
		t.Fatalf("setting: %q, %v", v, err)
	}
	if seconds, err := q.ServerTime(ctx); err != nil || seconds < 1_700_000_000 {
		t.Fatalf("server time: %d, %v", seconds, err)
	}
	if _, err := q.ListTestDatabases(ctx); err != nil {
		t.Fatal(err)
	}
	if err := q.LockServer(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if err := q.UnlockServer(ctx, 1); err != nil {
		t.Fatal(err)
	}
}

// seed makes widgets named a to e for the Organization, and returns the queries and their ids.
func seed(t *testing.T) (*fixturedb.Queries, uuid.UUID, []uuid.UUID) {
	t.Helper()
	org := uuid.New()
	q := bound(t, org)
	var ids []uuid.UUID
	var names []string
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		id, err := uuid.NewV7()
		if err != nil {
			t.Fatal(err)
		}
		ids, names = append(ids, id), append(names, n)
	}
	rows, err := q.CreateWidgets(t.Context(), fixturedb.CreateWidgetsParams{OrgID: org, Ids: ids, Names: names})
	if err != nil || len(rows) != 5 {
		t.Fatalf("bulk insert: %d rows, %v", len(rows), err)
	}
	return q, org, ids
}

func TestOptionalFiltersLeftOutMatchEverything(t *testing.T) {
	q, org, ids := seed(t)
	if _, err := q.RenameWidget(t.Context(), fixturedb.RenameWidgetParams{OrgID: org, ID: ids[0], Name: "zed"}); err != nil {
		t.Fatal(err)
	}
	all, err := q.SearchWidgets(t.Context(), fixturedb.SearchWidgetsParams{OrgID: org, PageSize: 10})
	if err != nil || len(all) != 5 {
		t.Fatalf("no filter: %d, %v", len(all), err)
	}
	prefix := "z"
	some, err := q.SearchWidgets(t.Context(), fixturedb.SearchWidgetsParams{OrgID: org, NamePrefix: &prefix, PageSize: 10})
	if err != nil || len(some) != 1 || some[0].Name != "zed" {
		t.Fatalf("prefix filter: %+v, %v", some, err)
	}
	state := "retired"
	none, err := q.SearchWidgets(t.Context(), fixturedb.SearchWidgetsParams{OrgID: org, State: &state, PageSize: 10})
	if err != nil || len(none) != 0 {
		t.Fatalf("state filter: %+v, %v", none, err)
	}
}

func TestAnInListIsOneArrayParameter(t *testing.T) {
	q, org, ids := seed(t)
	got, err := q.WidgetsByIDs(t.Context(), fixturedb.WidgetsByIDsParams{OrgID: org, Ids: ids[1:3]})
	if err != nil || len(got) != 2 || got[0].Name != "b" || got[1].Name != "c" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if empty, err := q.WidgetsByIDs(t.Context(), fixturedb.WidgetsByIDsParams{OrgID: org, Ids: nil}); err != nil || len(empty) != 0 {
		t.Fatalf("an empty list: %+v, %v", empty, err)
	}
}

func TestSortingIsByAClosedSetOfColumns(t *testing.T) {
	q, org, _ := seed(t)
	for _, sort := range []string{"created", "state", "name", "anything else"} {
		got, err := q.SortedWidgets(t.Context(), fixturedb.SortedWidgetsParams{OrgID: org, Sort: sort, PageSize: 10})
		if err != nil || len(got) != 5 {
			t.Fatalf("%s: %d rows, %v", sort, len(got), err)
		}
	}
}

func TestKeysetPagingWalksEveryRowOnce(t *testing.T) {
	q, org, _ := seed(t)
	var seen []string
	afterName, afterID := "", uuid.Nil
	for range 5 {
		page, err := q.WidgetsAfter(t.Context(), fixturedb.WidgetsAfterParams{OrgID: org, AfterName: afterName, AfterID: afterID, PageSize: 2})
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		for _, w := range page {
			seen = append(seen, w.Name)
		}
		last := page[len(page)-1]
		afterName, afterID = last.Name, last.ID
	}
	if got := len(seen); got != 5 || seen[0] != "a" || seen[4] != "e" {
		t.Fatalf("saw %v", seen)
	}
}
