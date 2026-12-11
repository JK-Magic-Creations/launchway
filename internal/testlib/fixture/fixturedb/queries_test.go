package fixturedb_test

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
	pool := testlib.Database(t, fixture.Migrations)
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
	if err := q.LockServer(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if err := q.UnlockServer(ctx, 1); err != nil {
		t.Fatal(err)
	}
}
