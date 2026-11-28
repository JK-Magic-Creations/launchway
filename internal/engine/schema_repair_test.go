package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"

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
		addr, clk := testdb.New(t), newClock()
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
		addr, clk := testdb.New(t), newClock()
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
		addr, clk := testdb.New(t), newClock()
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

// Each schema from 29 up that created a table can be a stand-in: a database
// that recorded it empty (and has everything else) is rebuilt, so the repair
// covers any number an earlier build held empty, not only 28 and 57. A number
// whose objects a later migration builds on cannot be left out and still
// reach the newest schema, so those are skipped: they could not have been a
// stand-in in a database that went on.
func TestStandInRepairEachSchema(t *testing.T) {
	seen := map[int]bool{}
	for _, m := range schemaMarkers {
		if m.schema > schemaRepairFrom && len(m.tables) > 0 {
			seen[m.schema] = true
		}
	}
	for n := range seen {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			addr, clk := testdb.New(t), newClock()
			t.Setenv(schemaCheckSkipEnv, "1")
			restore := emptied(t, n)
			e, err := openAs(t, addr, clk, 0, &syncBuffer{})
			restore()
			if err != nil {
				t.Skipf("a later migration needs what %d makes: %v", n, err)
			}
			e.Close()
			t.Setenv(schemaCheckSkipEnv, "")
			var log syncBuffer
			cur := mustOpenAs(t, addr, clk, 0, &log)
			checkMarkers(t, cur, len(migrations))
			if !strings.Contains(log.String(), fmt.Sprintf("schema=%d ", n)) {
				t.Fatalf("not repaired:\n%s", log.String())
			}
		})
	}
}
