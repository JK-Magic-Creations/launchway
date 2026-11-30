package engine

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// emptied runs the rest of the test with the migrations at the given numbers
// replaced by empty stand-ins, as the build deployed as candidate 5 (commit
// 8de9d372) held them for 28 and 57. The migrations are restored when the
// test ends. Tests that use it must not run in parallel.
func emptied(t *testing.T, numbers ...int) (restore func()) {
	t.Helper()
	saved := map[int]migration{}
	for _, n := range numbers {
		saved[n] = migrations[n-1]
		migrations[n-1] = migration{additive, ``}
	}
	restore = func() {
		for n, m := range saved {
			migrations[n-1] = m
		}
	}
	t.Cleanup(restore)
	return restore
}

// leftBy8de9d372 makes a database the way that build left it: migrations
// 1 to 62 with 28 and 57 empty, a connection and a Flight-less project row in it.
func leftBy8de9d372(t *testing.T, addr string) {
	t.Helper()
	t.Setenv(schemaCheckSkipEnv, "1") // that build had no marker for 57
	restore := emptied(t, 28, 57)
	e := mustOpenAs(t, addr, newClock(), 62, &syncBuffer{})
	if hasTable(t, e, "outside_flights") || hasColumn(t, e, "forge_connections", "auth_kind") {
		t.Fatal("the simulated candidate 5 has what its stand-in left out")
	}
	if _, err := e.db.Exec(`INSERT INTO forge_connections(id, name, kind) VALUES('fc1', 'work', 'github')`); err != nil {
		t.Fatal(err)
	}
	e.Close()
	restore()
	t.Setenv(schemaCheckSkipEnv, "")
}

func TestStandInRepair(t *testing.T) {
	// SQLite always; PostgreSQL too when LAUNCHWAY_TEST_POSTGRES is set (testdb.New picks).
	t.Run("a database candidate 5 left is repaired and passes the check", func(t *testing.T) {
		addr, clk := testdb.Empty(t), newClock()
		leftBy8de9d372(t, addr)

		var log syncBuffer
		cur := mustOpenAs(t, addr, clk, 0, &log)
		info, err := cur.Schema(context.Background())
		if err != nil || info.Database != len(migrations) || !info.Compatible() {
			t.Fatalf("%+v %v", info, err)
		}
		checkMarkers(t, cur, len(migrations))
		if !strings.Contains(log.String(), "repaired a migration") || !strings.Contains(log.String(), "schema=57 ") {
			t.Fatalf("the repair was not logged:\n%s", log.String())
		}
		// Data kept; the new columns have their defaults.
		var kind, auth string
		if err := cur.db.QueryRow(`SELECT kind, auth_kind FROM forge_connections WHERE id = 'fc1'`).Scan(&kind, &auth); err != nil || kind != "github" || auth != "token" {
			t.Fatalf("the connection: %q %q %v", kind, auth, err)
		}
		var rec string
		if err := cur.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, schemaRepairedKey).Scan(&rec); err != nil || rec != "57" {
			t.Fatalf("recorded repair %q %v", rec, err)
		}
		cur.Close()

		// A second start finds nothing to do.
		var again syncBuffer
		e2 := mustOpenAs(t, addr, clk, 0, &again)
		if strings.Contains(again.String(), "repaired a migration") {
			t.Fatalf("repaired twice:\n%s", again.String())
		}
		e2.Close()

		// The build of candidate 5 itself (schema 62) still runs on the repaired schema.
		old := mustOpenAs(t, addr, clk, 62, &syncBuffer{})
		if info, err := old.Schema(context.Background()); err != nil || info.Code != 62 || !info.Compatible() {
			t.Fatalf("the older build's view: %+v %v", info, err)
		}
	})

	t.Run("a database with the real objects is not touched", func(t *testing.T) {
		addr, clk := testdb.Empty(t), newClock()
		e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
		e.Close()
		var log syncBuffer
		e = mustOpenAs(t, addr, clk, 0, &log)
		defer e.Close()
		if strings.Contains(log.String(), "repaired a migration") {
			t.Fatalf("repaired a whole database:\n%s", log.String())
		}
		var n int
		if err := e.db.QueryRow(`SELECT count(*) FROM meta WHERE key = ?`, schemaRepairedKey).Scan(&n); err != nil || n != 0 {
			t.Fatalf("a repair was recorded: %d %v", n, err)
		}
	})

	t.Run("a stand-in whose objects have rows to backfill", func(t *testing.T) {
		// Migration 52 fills bases, memberships and accounts; a database
		// that recorded it empty gets them when the repair runs.
		addr, clk := testdb.Empty(t), newClock()
		t.Setenv(schemaCheckSkipEnv, "1")
		restore := emptied(t, 28, 52)
		e := mustOpenAs(t, addr, clk, 62, &syncBuffer{})
		e.Close()
		restore()
		t.Setenv(schemaCheckSkipEnv, "")
		var log syncBuffer
		cur := mustOpenAs(t, addr, clk, 0, &log)
		checkMarkers(t, cur, len(migrations))
		var n int
		if err := cur.db.QueryRow(`SELECT count(*) FROM bases WHERE id = 'bs_default'`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("the default base: %d %v\n%s", n, err, log.String())
		}
	})
}

// Each schema from 29 up that created a table can be a stand-in. A database
// that recorded it empty is repaired before the migrations still to come, so a
// later migration that alters what the stand-in left out (43 alters what 33
// makes, 56 what 30 makes, and so on) no longer stops the upgrade: the build
// that held it empty is run as far as it gets (it stops at the first of those
// later migrations, with the stand-in and the migrations before that recorded)
// and the current build then repairs and finishes.
//
// It migrates two databases for each schema, minutes for all of them under the race detector, so the schemas are dealt out
// to six tests (each takes every sixth) that the sharded hosted jobs can run apart.
func TestStandInRepairEachSchemaPart1(t *testing.T) { standInRepairEachSchema(t, 0, 6) }
func TestStandInRepairEachSchemaPart2(t *testing.T) { standInRepairEachSchema(t, 1, 6) }
func TestStandInRepairEachSchemaPart3(t *testing.T) { standInRepairEachSchema(t, 2, 6) }
func TestStandInRepairEachSchemaPart4(t *testing.T) { standInRepairEachSchema(t, 3, 6) }
func TestStandInRepairEachSchemaPart5(t *testing.T) { standInRepairEachSchema(t, 4, 6) }
func TestStandInRepairEachSchemaPart6(t *testing.T) { standInRepairEachSchema(t, 5, 6) }

func standInRepairEachSchema(t *testing.T, part, parts int) {
	seen := map[int]bool{}
	for _, m := range schemaMarkers {
		if m.schema > schemaRepairFrom && len(m.tables) > 0 {
			seen[m.schema] = true
		}
	}
	schemas := make([]int, 0, len(seen))
	for n := range seen {
		schemas = append(schemas, n)
	}
	sort.Ints(schemas)
	for i, n := range schemas {
		if i%parts != part {
			continue
		}
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			addr, clk := testdb.Empty(t), newClock()
			t.Setenv(schemaCheckSkipEnv, "1")
			restore := emptied(t, n)
			e, err := openAs(t, addr, clk, 0, &syncBuffer{}) // may stop at a migration that needs what n makes
			if err == nil {
				e.Close()
			}
			restore()
			t.Setenv(schemaCheckSkipEnv, "")
			var log syncBuffer
			cur := mustOpenAs(t, addr, clk, 0, &log)
			info, err := cur.Schema(context.Background())
			if err != nil || info.Database != len(migrations) {
				t.Fatalf("%+v %v\n%s", info, err, log.String())
			}
			checkMarkers(t, cur, len(migrations))
			if !strings.Contains(log.String(), fmt.Sprintf("schema=%d ", n)) {
				t.Fatalf("not repaired:\n%s", log.String())
			}
		})
	}
}

// The nine schemas that an old build could not be left out of a database
// that went on to later migrations: each has a later migration that alters
// what it makes, so the old build stops there, and only a repair that runs
// before the migrations lets the upgrade finish.
func TestStandInRepairBeforeTheMigrationsThatNeedIt(t *testing.T) {
	for _, n := range []int{30, 31, 32, 33, 35, 36, 42, 46, 54} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			addr, clk := testdb.Empty(t), newClock()
			t.Setenv(schemaCheckSkipEnv, "1")
			restore := emptied(t, n)
			if e, err := openAs(t, addr, clk, 0, &syncBuffer{}); err == nil {
				e.Close()
				t.Fatalf("holding %d empty did not stop a later migration: the test no longer shows what it should", n)
			}
			restore()
			t.Setenv(schemaCheckSkipEnv, "")
			// Stopped half way: the stand-in and the migrations after it up to the failing one are recorded, more are to come.
			e, err := openAs(t, addr, clk, 0, &syncBuffer{})
			if err != nil {
				t.Fatalf("the current build did not repair and finish: %v", err)
			}
			defer e.Close()
			checkMarkers(t, e, len(migrations))
		})
	}
}

// Migration 35 drops the old unique index of caches and makes one that covers
// the generation. A database that recorded 35 empty still has the old one:
// the repair drops it (an index holds no data), so a second generation of a
// key can be saved.
func TestStandInRepairOfCacheGenerations(t *testing.T) {
	addr, clk := testdb.Empty(t), newClock()
	t.Setenv(schemaCheckSkipEnv, "1")
	restore := emptied(t, schemaCacheTrust)
	// The build that recorded 35 empty is one before schema 90, which indexes the columns 35 brings (so the current
	// build, which holds 90, would stop here: TestStandInRepairBeforeTheMigrationsThatNeedIt shows that it repairs 35 first).
	e := mustOpenAs(t, addr, clk, schemaWallRestOfGit, &syncBuffer{})
	e.Close()
	restore()
	t.Setenv(schemaCheckSkipEnv, "")
	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	for gen := 1; gen <= 2; gen++ {
		if _, err := cur.db.Exec(`INSERT INTO caches(id, project, scope, name, key, platform, blob_key, status, generation)
			VALUES(?, 'p', 's', 'n', 'k', 'linux', 'b', 'kept', ?)`, fmt.Sprint("c", gen), gen); err != nil {
			t.Fatalf("saving generation %d after the repair: %v", gen, err)
		}
	}
	if _, err := cur.db.Exec(`INSERT INTO caches(id, project, scope, name, key, platform, blob_key, status, generation)
		VALUES('c3', 'p', 's', 'n', 'k', 'linux', 'b', 'kept', 2)`); err == nil {
		t.Fatal("the same generation was saved twice: the new unique index is missing")
	}
}

// Migration 62 only adds columns and then moves what an old development build
// wrote in the note into them. When none of its columns is there, the move is
// made; when some are, it is not (the rows may have been moved already).
func TestStandInRepairBackfillsColumnOnlyMigration(t *testing.T) {
	const note = "\x1fsizing=learned;runs=7;killed=1\x1fthe rest"
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprint("a column already there: ", partial), func(t *testing.T) {
			addr, clk := testdb.Empty(t), newClock()
			t.Setenv(schemaCheckSkipEnv, "1")
			restore := emptied(t, schemaSizing)
			e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
			if partial {
				if _, err := e.db.Exec(`ALTER TABLE step_usage ADD COLUMN sizing TEXT NOT NULL DEFAULT ''`); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := e.db.Exec(`INSERT INTO step_usage(run_id, step_id, attempt, note) VALUES('r', 's', 1, ?)`, note); err != nil {
				t.Fatal(err)
			}
			e.Close()
			restore()
			t.Setenv(schemaCheckSkipEnv, "")
			cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
			var sizing, got string
			var runs, killed int
			if err := cur.db.QueryRow(`SELECT sizing, sizing_runs, killed, note FROM step_usage WHERE run_id = 'r'`).Scan(&sizing, &runs, &killed, &got); err != nil {
				t.Fatal(err)
			}
			if partial {
				if sizing != "" || runs != 0 || killed != 0 || got != note {
					t.Fatalf("a partly present migration was backfilled: %q %d %d %q", sizing, runs, killed, got)
				}
			} else if sizing != "learned" || runs != 7 || killed != 1 || got != "the rest" {
				t.Fatalf("the note was not moved: %q %d %d %q", sizing, runs, killed, got)
			}
		})
	}
}

// Schemas already repaired stay in the record, and a second repair of another
// schema adds to it.
func TestStandInRepairMergesTheRecord(t *testing.T) {
	addr, clk := testdb.Empty(t), newClock()
	leftBy8de9d372(t, addr)
	t.Setenv(schemaCheckSkipEnv, "1")
	restore := emptied(t, 28, 57) // so that this open repairs nothing
	e := mustOpenAs(t, addr, clk, 62, &syncBuffer{})
	if _, err := e.db.Exec(`INSERT INTO meta(key, value) VALUES(?, '28,40')`, schemaRepairedKey); err != nil {
		t.Fatal(err)
	}
	e.Close()
	restore()
	t.Setenv(schemaCheckSkipEnv, "")
	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	var rec string
	if err := cur.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, schemaRepairedKey).Scan(&rec); err != nil || rec != "28,40,57" {
		t.Fatalf("record %q %v", rec, err)
	}
}

// An object that a later migration retired is not made again by the repair of
// the migration that made it.
func TestStandInRepairSkipsRetiredObjects(t *testing.T) {
	saved := schemaMarkers
	t.Cleanup(func() { schemaMarkers = saved })
	var changed []schemaMarker
	for _, m := range saved {
		if m.schema == schemaHosts {
			var keep []string
			for _, tb := range m.tables {
				if tb != "outside_comments" {
					keep = append(keep, tb)
				}
			}
			m.tables = keep
		}
		changed = append(changed, m)
	}
	schemaMarkers = append(changed, schemaMarker{schema: schemaHosts, feature: "a retired table", tables: []string{"outside_comments"}, retired: schemaHosts + 3})
	addr, clk := testdb.Empty(t), newClock()
	leftBy8de9d372(t, addr)
	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if !hasTable(t, cur, "outside_flights") || hasTable(t, cur, "outside_comments") {
		t.Fatalf("outside_flights %v, outside_comments %v", hasTable(t, cur, "outside_flights"), hasTable(t, cur, "outside_comments"))
	}
}

// Every migration from 29 up is covered by a marker, which is how the repair
// (and the startup check) can tell it was skipped. 28 is reserved empty.
func TestEveryMigrationFrom29HasAMarker(t *testing.T) {
	have := map[int]bool{}
	for _, m := range schemaMarkers {
		if len(m.tables)+len(m.columns) > 0 {
			have[m.schema] = true
		}
	}
	for n := 29; n <= len(migrations); n++ {
		if !have[n] {
			t.Errorf("migration %d has no schema marker: add one (schema_markers_*.go) so a database that skipped it is found and repaired", n)
		}
	}
}

// On PostgreSQL a repair that cannot get a table lock gives up after ten
// seconds with a message that says what to do, instead of waiting for ever
// behind another server's transaction; the schema check then refuses to start.
func TestStandInRepairLockTimeout(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("needs PostgreSQL: set " + testdb.EnvVar)
	}
	addr, clk := testdb.New(t), newClock()
	leftBy8de9d372(t, addr)
	db, err := sql.Open("pgx", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`LOCK TABLE forge_connections IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	var log syncBuffer
	start := time.Now()
	if _, err := openAs(t, addr, clk, 0, &log); err == nil {
		t.Fatal("started although the repair could not run")
	}
	if took := time.Since(start); took < 8*time.Second || took > 40*time.Second {
		t.Errorf("gave up after %v, want about 10 seconds", took)
	}
	if !strings.Contains(log.String(), "another connection holds a lock on a table this") {
		t.Fatalf("no clear message:\n%s", log.String())
	}
}
