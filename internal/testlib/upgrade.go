package testlib

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/walldb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// DatabaseURLAt is DatabaseURL for a database an earlier build left: each source named in last is migrated up to the migration of
// that number and no further, and the others fully. Upgrade then brings it to this build.
func DatabaseURLAt(t testing.TB, last map[string]int32, sources ...data.Source) string {
	t.Helper()
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		t.Fatalf("load the migrations: %v", err)
	}
	files = slices.DeleteFunc(files, func(m data.Migration) bool {
		most, named := last[m.Source]
		return named && m.Version > most
	})
	admin := NeedPostgres(t)
	tmpl, err := ensureFilesTemplate(t.Context(), admin, files, false)
	if err != nil {
		t.Fatalf("template database: %v", err)
	}
	return cloneTemplate(t, admin, tmpl, AppLogin)
}

// Upgrade applies every migration of the build that the database of appURL lacks, as a rollout does.
func Upgrade(t testing.TB, appURL string, sources ...data.Source) {
	t.Helper()
	cfg := data.MigrateConfig{URL: OwnerURL(t, appURL), Logins: Logins(), Clock: clock.NewFake(time.Unix(0, 0))}
	if _, err := data.Migrate(t.Context(), cfg, sources...); err != nil {
		t.Fatalf("upgrade the database: %v", err)
	}
}

// Seed runs the statements of a script on the database of appURL as the owner login, bound to the Organization org, so that a test
// can put rows there as an earlier build left them.
func Seed(t testing.TB, appURL string, org uuid.UUID, script string) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), OwnerURL(t, appURL))
	if err != nil {
		t.Fatalf("connect as the owner: %v", err)
	}
	defer func() {
		if cerr := conn.Close(t.Context()); cerr != nil {
			t.Errorf("close: %v", cerr)
		}
	}()
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err = walldb.New(tx).BindOrganization(t.Context(), org.String()); err == nil {
		_, err = tx.Exec(t.Context(), script, pgx.QueryExecModeSimpleProtocol)
	}
	if err == nil {
		err = tx.Commit(t.Context())
	}
	if err != nil {
		if rerr := tx.Rollback(context.WithoutCancel(t.Context())); rerr != nil {
			t.Errorf("seed: roll back: %v", rerr)
		}
		t.Fatalf("seed: %v", err)
	}
}
