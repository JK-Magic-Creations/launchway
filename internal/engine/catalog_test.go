package engine

import (
	"context"
	"flag"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

var updateCatalog = flag.Bool("update-catalog", false, "write catalog_expected_<database>.txt from a freshly migrated database")

// The expected listing is what an empty database migrated by this build holds. It is checked in, so that a change to any
// table, column, index or constraint shows in review; go test -run TestCatalogExpectedIsCurrent -update-catalog writes it
// (on SQLite, and with LAUNCHWAY_TEST_POSTGRES set on PostgreSQL).
func TestCatalogExpectedIsCurrent(t *testing.T) {
	e := mustOpenAs(t, testdb.Empty(t), newClock(), 0, &syncBuffer{})
	live, err := store.CatalogListing(dbxConn{e.db}, e.db.pg)
	if err != nil {
		t.Fatal(err)
	}
	file, want := "catalog_expected_sqlite.txt", expectedCatalog(false)
	if e.db.pg {
		file, want = "catalog_expected_postgres.txt", expectedCatalog(true)
	}
	if *updateCatalog {
		kind, err := store.ServerKind(dbxConn{e.db}, e.db.pg)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("# "+kind+"\n"+strings.Join(live, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	missing, extra := compareCatalog(live, want)
	if len(missing) > 0 || len(extra) > 0 {
		t.Fatalf("a freshly migrated database differs from %s (run go test -run TestCatalogExpectedIsCurrent -update-catalog to write it, and review the diff):\n missing: %v\n extra: %v", file, missing, extra)
	}
	if kind, _ := store.ServerKind(dbxConn{e.db}, e.db.pg); kind != expectedServer(e.db.pg) {
		t.Fatalf("this server is %s and the expected listing is for %s: run the test on the right server, or add a listing", kind, expectedServer(e.db.pg))
	}
	if len(live) != len(want) {
		t.Fatalf("%d lines live, %d expected (a duplicate line?)", len(live), len(want))
	}
	if e.db.catalog == nil || e.db.catalog.State != "ok" {
		t.Fatalf("the start-up comparison of a fresh database: %+v", e.db.catalog)
	}
}

// A database that was migrated in steps, with an older build in between, holds the same catalog as one migrated at once.
func TestCatalogOfAnUpgradedDatabaseEqualsAFreshOne(t *testing.T) {
	for _, from := range []int{62, 80} {
		addr := testdb.Empty(t)
		old := mustOpenAs(t, addr, newClock(), from, &syncBuffer{})
		old.Close()
		cur := mustOpenAs(t, addr, newClock(), 0, &syncBuffer{})
		live, err := store.CatalogListing(dbxConn{cur.db}, cur.db.pg)
		if err != nil {
			t.Fatal(err)
		}
		missing, extra := compareCatalog(live, expectedCatalog(cur.db.pg))
		if len(missing) > 0 || len(extra) > 0 {
			t.Errorf("from schema %d: missing %v, extra %v", from, missing, extra)
		}
		cur.Close()
	}
}

// Catalog drift is reported at start, loudly and with the objects named, and the server still starts: a missing index, a column
// dropped by hand, and an object that is not in the migrations. The fingerprint stored is that of what the database holds.
func TestCatalogDriftIsDetected(t *testing.T) {
	for name, c := range map[string]struct {
		sql                  string
		wantMissing, wantExt string
	}{
		"a missing index":      {`DROP INDEX events_run`, "I events.events_run ", ""},
		"a column dropped":     {`ALTER TABLE runs DROP COLUMN event`, "C runs.event ", ""},
		"an extra index":       {`CREATE INDEX events_by_hand ON events(at)`, "", "I events.events_by_hand "},
		"an extra table":       {`CREATE TABLE made_by_hand (x INTEGER)`, "", "T made_by_hand"},
		"an extra column":      {`ALTER TABLE runs ADD COLUMN by_hand INTEGER`, "", "C runs.by_hand "},
		"a changed default":    {`ALTER TABLE runs ALTER COLUMN cancel_requested SET DEFAULT 7`, "C runs.cancel_requested ", "C runs.cancel_requested "},
		"a dropped constraint": {`ALTER TABLE schema_state DROP CONSTRAINT schema_state_id_check`, "K schema_state.schema_state_id_check ", ""},
	} {
		t.Run(name, func(t *testing.T) {
			addr, clk := testdb.Empty(t), newClock()
			e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
			if !e.db.pg && (strings.Contains(c.sql, "ALTER COLUMN") || strings.Contains(c.sql, "DROP CONSTRAINT")) {
				t.Skip("PostgreSQL only")
			}
			if st := e.db.catalog; st == nil || st.State != "ok" || st.SHA256 == "" {
				t.Fatalf("a fresh database: %+v", st)
			}
			okSum := e.db.catalog.SHA256
			if _, err := e.db.Exec(c.sql); err != nil {
				t.Fatalf("%s: %v", c.sql, err)
			}
			e.Close()

			var log syncBuffer
			cur, err := openAs(t, addr, clk, 0, &log)
			if err != nil {
				t.Fatalf("a catalog that drifted must not stop the server: %v", err)
			}
			defer cur.Close()
			info, err := cur.Schema(context.Background())
			if err != nil || info.Catalog != "drift" || cur.CatalogDetails() == nil {
				t.Fatalf("the schema report: %+v %v", cur.CatalogDetails(), err)
			}
			if c.wantMissing != "" && !anyHasPrefix(cur.CatalogDetails().Missing, c.wantMissing) {
				t.Errorf("missing %v, want a line starting %q", cur.CatalogDetails().Missing, c.wantMissing)
			}
			if c.wantExt != "" && !anyHasPrefix(cur.CatalogDetails().Extra, c.wantExt) {
				t.Errorf("extra %v, want a line starting %q", cur.CatalogDetails().Extra, c.wantExt)
			}
			if !strings.Contains(log.String(), "level=ERROR") || !strings.Contains(log.String(), "catalog differs") {
				t.Errorf("drift was not logged as an error:\n%s", log.String())
			}
			var stored string
			if err := cur.db.QueryRow(`SELECT catalog_sha256 FROM schema_state WHERE id = 1`).Scan(&stored); err != nil || stored != cur.CatalogDetails().SHA256 || stored == okSum {
				t.Errorf("the stored fingerprint %q (%v) is not that of the drifted catalog %q (clean: %q)", stored, err, cur.CatalogDetails().SHA256, okSum)
			}
		})
	}
}

func anyHasPrefix(lines []string, prefix string) bool {
	for _, l := range lines {
		if strings.HasPrefix(l, prefix) {
			return true
		}
	}
	return false
}

// The comparison is made only where it means something: not for a database below this build's newest schema (it is about to be
// migrated), and not for one whose keys the wall contractions rebuilt (it holds more than a fresh database does, on purpose).
func TestCatalogIsNotComparedWhereItCannotMatch(t *testing.T) {
	addr, clk := testdb.Empty(t), newClock()
	older := mustOpenAs(t, addr, clk, schemaLedger-1, &syncBuffer{})
	if st := older.db.catalog; st == nil || st.State != "skipped" {
		t.Fatalf("a build below the newest schema: %+v", st)
	}
	older.Close()
	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if st := cur.db.catalog; st == nil || st.State != "ok" {
		t.Fatalf("after the upgrade: %+v", st)
	}
	if _, err := cur.db.Exec(`INSERT INTO meta(key, value) VALUES('wall_keys_s4_work', 'composite')`); err != nil {
		t.Fatal(err)
	}
	cur.Close()
	again := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if st := again.db.catalog; st == nil || st.State != "skipped" || !strings.Contains(st.Reason, "several Organizations") {
		t.Fatalf("a database whose keys were rebuilt: %+v", st)
	}
}

// A server of another major version than the one the expected listing was written on is not compared: the catalog's text of a
// default or a constraint differs between versions, and drift would be reported where there is none.
func TestCatalogOfAnotherServerVersionIsSkippedNotCalledDrift(t *testing.T) {
	e := mustOpenAs(t, testdb.Empty(t), newClock(), 0, &syncBuffer{})
	kind, err := store.ServerKind(dbxConn{e.db}, e.db.pg)
	if err != nil {
		t.Fatal(err)
	}
	was := expectedCatalogSQLite
	if e.db.pg {
		was = expectedCatalogPostgres
	}
	set := func(text string) {
		if e.db.pg {
			expectedCatalogPostgres = text
		} else {
			expectedCatalogSQLite = text
		}
	}
	defer set(was)
	set("# elsewhere 3\nT nothing_like_it\n")
	st, err := catalogStatus(e.db, SchemaInfo{Code: len(migrations), Database: len(migrations)})
	if err != nil || st.State != "skipped" || !strings.Contains(st.Reason, "catalog listing is for elsewhere 3") || !strings.Contains(st.Reason, kind) {
		t.Fatalf("a server of another version: %+v %v", st, err)
	}
	var recorded string
	if err := e.db.QueryRow(`SELECT catalog_server FROM schema_state WHERE id = 1`).Scan(&recorded); err != nil || recorded != kind {
		t.Fatalf("the server kind stored beside the fingerprint: %q %v", recorded, err)
	}
}

// A database brought up one migration at a time, by builds that each know one more, holds exactly the catalog of one migrated at
// once, from the first migration to the last.
func TestCatalogOfADatabaseSteppedThroughEveryMigrationEqualsAFreshOne(t *testing.T) {
	addr := testdb.Empty(t)
	for n := 1; n < len(migrations); n++ {
		// openDB is what Open starts with: it migrates to n and checks the markers. The engine itself cannot start below the
		// schema that brought the tables it reads at start (no such table: leases at 1), so the steps do not go through it.
		d, _, err := openDB(addr, 0, n, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatalf("migrating to %d: %v", n, err)
		}
		d.Close()
	}
	cur := mustOpenAs(t, addr, newClock(), 0, &syncBuffer{})
	live, err := store.CatalogListing(dbxConn{cur.db}, cur.db.pg)
	if err != nil {
		t.Fatal(err)
	}
	if rows := ledgerOf(t, cur); len(rows) != len(migrations) {
		t.Errorf("%d ledger rows", len(rows))
	}
	if kind, _ := store.ServerKind(dbxConn{cur.db}, cur.db.pg); kind != expectedServer(cur.db.pg) {
		t.Skipf("the catalog comparison was not made: this server is %s and the expected listing is for %s", kind, expectedServer(cur.db.pg))
	}
	missing, extra := compareCatalog(live, expectedCatalog(cur.db.pg))
	if len(missing) > 0 || len(extra) > 0 {
		t.Errorf("stepped through every migration: missing %v, extra %v", missing, extra)
	}
}
