package engine

import (
	"database/sql"
	"strings"
	"testing"
)

// The wall gave the roster its base_id with schema 82 and the caches theirs with schema 90. The engine's own statements name
// the column, as they must: a release is never run against a database older than its own schema (it migrates first). The
// tests that limit the schema of the build (Options.schema, to be an older release against a newer database, or the database
// an older release left) are run on the current code, so every opener of theirs gives such a database the columns after it
// (the first failed roster write: rosterErrorHook) and takes them off again before the database is opened at a schema that brings them (beforeOpen), when
// the migrations add them. Nothing in a test passes silently with a roster that cannot be written: rosterErrorHook below fails
// the test that meets such an error.

type wallColumn struct {
	table, index, indexName string
	since                   int
}

var wallColumns = []wallColumn{
	{"runners", "CREATE UNIQUE INDEX IF NOT EXISTS runners_base_id ON runners(base_id, id)", "runners_base_id", schemaWallGit},
	{"runner_identities", "", "", schemaWallGit},
	{"caches", "CREATE UNIQUE INDEX IF NOT EXISTS caches_base_id ON caches(base_id, id)", "caches_base_id", schemaWallRunnersCaches},
	{"cache_usage", "CREATE UNIQUE INDEX IF NOT EXISTS cache_usage_base_project ON cache_usage(base_id, project)", "cache_usage_base_project", schemaWallRunnersCaches},
	{"cache_policy", "CREATE UNIQUE INDEX IF NOT EXISTS cache_policy_base_project ON cache_policy(base_id, project)", "cache_policy_base_project", schemaWallRunnersCaches},
}

func init() {
	// A roster write that fails because a column is missing means a test that leases on a database limited to an old schema:
	// the first such write gives the database the columns (once) and is tried again, so only the tests that really lease get
	// them (the marker checks of the others still see the schema as it was). Any other roster error is left as it is.
	rosterErrorHook = func(e *Engine, err error) bool {
		m := err.Error()
		if !strings.Contains(m, "base_id") || !(strings.Contains(m, "no such column") || strings.Contains(m, "no column named") || strings.Contains(m, "does not exist")) {
			return false
		}
		if e.schema >= schemaWallRunnersCaches {
			panic("the roster could not be written on a database of the current schema: " + m)
		}
		retrofitWallColumns(e)
		return true
	}
}

// retrofitWallColumns adds the columns a database limited to an old schema lacks.
func retrofitWallColumns(e *Engine) {
	for _, c := range wallColumns {
		if e.schema >= c.since {
			continue
		}
		if _, err := e.db.Exec(`SELECT 1 FROM ` + c.table + ` LIMIT 0`); err != nil {
			continue // the table does not exist at this schema
		}
		if _, err := e.db.Exec(`SELECT base_id FROM ` + c.table + ` LIMIT 0`); err == nil {
			continue
		}
		if _, err := e.db.Exec(`ALTER TABLE ` + c.table + ` ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default'`); err != nil {
			panic(err)
		}
		if c.index != "" {
			if _, err := e.db.Exec(c.index); err != nil {
				panic(err)
			}
		}
	}
}

// beforeOpen takes the columns afterOpen added off a database that is about to be opened at a schema (0: the newest) whose
// migrations add them.
func beforeOpen(t *testing.T, addr string, schema int) {
	t.Helper()
	driver, dsn := "pgx", addr
	if !isPostgres(addr) {
		driver, dsn = "sqlite", "file:"+addr+"?_pragma=busy_timeout(10000)"
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&v); err != nil {
		return // a new database
	}
	have := 0
	for _, r := range v {
		have = have*10 + int(r-'0')
	}
	target := schema
	if target == 0 {
		target = len(migrations)
	}
	for _, c := range wallColumns {
		if have >= c.since || target < c.since {
			continue // the column is rightly there, or the open will not bring it
		}
		if _, err := db.Exec(`SELECT base_id FROM ` + c.table + ` LIMIT 0`); err != nil {
			continue
		}
		if c.indexName != "" {
			if _, err := db.Exec(`DROP INDEX IF EXISTS ` + c.indexName); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(`ALTER TABLE ` + c.table + ` DROP COLUMN base_id`); err != nil {
			t.Fatal(err)
		}
	}
}
