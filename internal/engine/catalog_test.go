package engine

import (
	"context"
	"flag"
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
		if err := os.WriteFile(file, []byte(strings.Join(live, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	missing, extra := compareCatalog(live, want)
	if len(missing) > 0 || len(extra) > 0 {
		t.Fatalf("a freshly migrated database differs from %s (run go test -run TestCatalogExpectedIsCurrent -update-catalog to write it, and review the diff):\n missing: %v\n extra: %v", file, missing, extra)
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
			if err != nil || info.Catalog == nil || info.Catalog.State != "drift" {
				t.Fatalf("the schema report: %+v %v", info.Catalog, err)
			}
			if c.wantMissing != "" && !anyHasPrefix(info.Catalog.Missing, c.wantMissing) {
				t.Errorf("missing %v, want a line starting %q", info.Catalog.Missing, c.wantMissing)
			}
			if c.wantExt != "" && !anyHasPrefix(info.Catalog.Extra, c.wantExt) {
				t.Errorf("extra %v, want a line starting %q", info.Catalog.Extra, c.wantExt)
			}
			if !strings.Contains(log.String(), "level=ERROR") || !strings.Contains(log.String(), "catalog differs") {
				t.Errorf("drift was not logged as an error:\n%s", log.String())
			}
			var stored string
			if err := cur.db.QueryRow(`SELECT catalog_sha256 FROM schema_state WHERE id = 1`).Scan(&stored); err != nil || stored != info.Catalog.SHA256 || stored == okSum {
				t.Errorf("the stored fingerprint %q (%v) is not that of the drifted catalog %q (clean: %q)", stored, err, info.Catalog.SHA256, okSum)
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
