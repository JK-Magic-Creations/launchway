package engine

import (
	"sort"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The registry, the migrations and the database agree on the set of tables: a table a migration creates and the registry does
// not list fails here (and in TestEveryTableIsInTheRegistry), a table the registry lists that no migration creates fails, and the
// database a fresh start builds has exactly them. It runs on SQLite, and on PostgreSQL when LAUNCHWAY_TEST_POSTGRES is set.
// The column each table's bound keys on exists in the live schema.
func TestRegistryMigrationsAndSchemaAgreeOnTheTables(t *testing.T) {
	fromMigrations := finalTables(registeredMigrations())
	// meta holds the schema version, so it exists before the first migration runs: the engine's start-up makes it.
	fromMigrations["meta"] = true
	inRegistry := map[string]bool{}
	for _, tb := range store.Tables {
		inRegistry[tb.Name] = true
	}
	for n := range fromMigrations {
		if !inRegistry[n] {
			t.Errorf("a migration creates table %s, which store.Tables does not list: add its line, with its Growth and Bound, in internal/store/tables.go", n)
		}
	}
	for n := range inRegistry {
		if !fromMigrations[n] {
			t.Errorf("store.Tables lists %s, which no migration creates", n)
		}
	}
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	live := tableNames(t, e)
	var extra []string
	for _, n := range live {
		if !fromMigrations[n] {
			extra = append(extra, n)
		}
	}
	sort.Strings(extra)
	for _, n := range extra {
		t.Errorf("the database has table %s, which no migration creates (a table made by Go code outside the migration list is not allowed)", n)
	}
	for _, tb := range store.Tables {
		if tb.BoundKey != "" && !hasColumn(t, e, tb.Name, tb.BoundKey) {
			t.Errorf("table %s: BoundKey %q is not a column of the table", tb.Name, tb.BoundKey)
		}
	}
}
