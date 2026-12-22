package testlib

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
)

func scriptText(t *testing.T, name string) string {
	t.Helper()
	body, err := fs.ReadFile(scripts, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// The backup login, made as the administrator and given backup.sql, can read and nothing else: it bypasses row-level security, is a
// member of pg_read_all_data alone, has no other attribute, and is refused every write and every definition.
func TestTheBackupLoginReadsEverythingAndWritesNothing(t *testing.T) {
	pool := BackupLogin(t, Database(t, fixture.Source()))
	var super, bypass, other bool
	if err := pool.QueryRow(t.Context(), scriptText(t, "testdata/backup_attributes.sql")).Scan(&super, &bypass, &other); err != nil {
		t.Fatal(err)
	}
	if super || !bypass || other {
		t.Errorf("superuser %v, bypasses the wall %v, may create roles or databases or replicate %v", super, bypass, other)
	}
	rows, err := pool.Query(t.Context(), scriptText(t, "testdata/backup_memberships.sql"))
	if err != nil {
		t.Fatal(err)
	}
	member, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || !slices.Equal(member, []string{"pg_read_all_data"}) {
		t.Errorf("the backup login is a member of %v (%v), and of pg_read_all_data alone", member, err)
	}
	var n int
	if err = pool.QueryRow(t.Context(), scriptText(t, "testdata/backup_reads.sql")).Scan(&n); err != nil || n == 0 {
		t.Errorf("the backup login reads the ledger of migrations: %d, %v", n, err)
	}
	files, err := fs.Glob(scripts, "testdata/backup_refused_*.sql")
	if err != nil || len(files) < 4 {
		t.Fatalf("scripts: %v %v", files, err)
	}
	for _, name := range files {
		if _, err = pool.Exec(t.Context(), scriptText(t, name), pgx.QueryExecModeSimpleProtocol); sqlState(err) != "42501" {
			t.Errorf("%s: the backup login ran it or failed another way: %v", name, err)
		}
	}
}
