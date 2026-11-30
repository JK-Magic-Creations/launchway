package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The migration ledger (ledger.go): one row per migration, a checksum of what was run, refused when a shipped migration is edited.

// ledgerOf reads the ledger of an open engine as number -> row, through plain SQL.
func ledgerOf(t *testing.T, e *Engine) map[int]LedgerRow {
	t.Helper()
	rows, err := e.db.Query(`SELECT number, kind, compat, sql_sha256, origin, build, applied_at, duration_ms, repaired_at FROM schema_migrations ORDER BY number`)
	if err != nil {
		t.Fatalf("reading the ledger: %v", err)
	}
	defer rows.Close()
	out := map[int]LedgerRow{}
	for rows.Next() {
		var r LedgerRow
		if err := rows.Scan(&r.Number, &r.Kind, &r.Compat, &r.SHA256, &r.Origin, &r.Build, &r.AppliedAt, &r.DurationMs, &r.RepairedAt); err != nil {
			t.Fatal(err)
		}
		out[r.Number] = r
	}
	return out
}

// sumOfRendered is what the ledger must hold for migration n: the SHA-256 of its statements as the database in use runs them.
func sumOfRendered(pg bool, n int) string {
	s := sha256.Sum256([]byte(render(pg, migrations[n-1].sql)))
	return hex.EncodeToString(s[:])
}

func TestLedgerHoldsOneRowPerMigrationWithAStableChecksum(t *testing.T) {
	var first map[int]LedgerRow
	for run := 0; run < 2; run++ {
		e := mustOpenAs(t, testdb.Empty(t), newClock(), 0, &syncBuffer{})
		got := ledgerOf(t, e)
		if len(got) != len(migrations) {
			t.Fatalf("%d rows for %d migrations", len(got), len(migrations))
		}
		for n := 1; n <= len(migrations); n++ {
			r := got[n]
			if want := sumOfRendered(e.db.pg, n); r.SHA256 != want {
				t.Errorf("migration %d: checksum %s, want %s", n, r.SHA256, want)
			}
			if r.Compat != migrations[n-1].compat.String() || r.Kind != "startup" || r.Build == "" || r.AppliedAt == 0 {
				t.Errorf("migration %d: %+v", n, r)
			}
			// The migrations before the ledger are written by the one that brings it; each after it by itself.
			if wantOrigin := map[bool]string{true: "applied", false: "backfilled"}[n >= schemaLedger]; r.Origin != wantOrigin {
				t.Errorf("migration %d: origin %s, want %s", n, r.Origin, wantOrigin)
			}
		}
		var version, minimum int
		var metaVersion, metaMin string
		if err := e.db.QueryRow(`SELECT schema_version, schema_min FROM schema_state WHERE id = 1`).Scan(&version, &minimum); err != nil {
			t.Fatalf("schema_state: %v", err)
		}
		_ = e.db.QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&metaVersion)
		_ = e.db.QueryRow(`SELECT value FROM meta WHERE key = 'schema_min'`).Scan(&metaMin)
		if fmt.Sprint(version) != metaVersion || fmt.Sprint(minimum) != metaMin || version != len(migrations) {
			t.Errorf("schema_state says %d/%d, meta says %s/%s", version, minimum, metaVersion, metaMin)
		}
		e.Close()
		if first == nil {
			first = got
			continue
		}
		for n, r := range got { // a second database migrated from nothing: the same checksums
			if first[n].SHA256 != r.SHA256 {
				t.Errorf("migration %d: checksum %s the first time, %s the second", n, first[n].SHA256, r.SHA256)
			}
		}
	}
}

// A database that an earlier build migrated has no ledger. The migration that brings it writes the rows before it, from this
// build's text of them, marked backfilled, and a repair an earlier start recorded in meta is kept as a repair time.
func TestLedgerBackfillOfAnInstallationThatHasNone(t *testing.T) {
	addr, clk := testdb.Empty(t), newClock()
	old := mustOpenAs(t, addr, clk, schemaLedger-1, &syncBuffer{})
	if hasTable(t, old, "schema_migrations") {
		t.Fatal("a build before the ledger made it")
	}
	if _, err := old.db.Exec(`INSERT INTO meta(key, value) VALUES(?, '57,61')`, schemaRepairedKey); err != nil {
		t.Fatal(err)
	}
	old.Close()

	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	got := ledgerOf(t, cur)
	if len(got) != len(migrations) {
		t.Fatalf("%d rows, want %d", len(got), len(migrations))
	}
	for n := 1; n <= len(migrations); n++ {
		r := got[n]
		if r.SHA256 != sumOfRendered(cur.db.pg, n) {
			t.Errorf("migration %d: checksum %s", n, r.SHA256)
		}
		switch {
		case n < schemaLedger && r.Origin != "backfilled", n == schemaLedger && r.Origin != "applied":
			t.Errorf("migration %d: origin %s", n, r.Origin)
		case (n == 57 || n == 61) != (r.RepairedAt > 0):
			t.Errorf("migration %d: repaired_at %d", n, r.RepairedAt)
		}
	}
	cur.Close()
	// The backfilled ledger verifies: the next start accepts it and writes nothing more.
	again := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if n := len(ledgerOf(t, again)); n != len(migrations) {
		t.Fatalf("%d rows after a second start", n)
	}
}

func TestEditedMigrationIsRefused(t *testing.T) {
	addr, clk := testdb.Empty(t), newClock()
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	// The database ran migration 57 with other statements than this build has: what an edited migration looks like to it.
	if _, err := e.db.Exec(`UPDATE schema_migrations SET sql_sha256 = ? WHERE number = 57`, strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	e.Close()
	_, err := openAs(t, addr, clk, 0, &syncBuffer{})
	if err == nil {
		t.Fatal("the server started with an edited migration in its history")
	}
	for _, want := range []string{"migration 57", "abababababab", "changed after the database recorded it", "never be edited", "add a new migration"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not say %q:\n%v", want, err)
		}
	}
	if strings.Contains(err.Error(), "migration 58") {
		t.Errorf("the refusal names a migration that was not edited:\n%v", err)
	}
	// A class that changed is refused the same way.
	other := testdb.Empty(t)
	e2 := mustOpenAs(t, other, clk, 0, &syncBuffer{})
	if _, err := e2.db.Exec(`UPDATE schema_migrations SET compat = 'breaking' WHERE number = 60`); err != nil {
		t.Fatal(err)
	}
	e2.Close()
	if _, err := openAs(t, other, clk, 0, &syncBuffer{}); err == nil || !strings.Contains(err.Error(), "migration 60 was applied as breaking") {
		t.Fatalf("a changed class: %v", err)
	}
}

// A ledger that has lost a row, or that disagrees with the version the database records, is refused too: both mean the history
// was changed by hand.
func TestLedgerThatDisagreesWithTheRecordedVersionIsRefused(t *testing.T) {
	for name, tamper := range map[string]struct{ sql, want string }{
		"a missing row":    {`DELETE FROM schema_migrations WHERE number = 40`, "no row for migration 40"},
		"a lowered number": {`UPDATE meta SET value = '90' WHERE key = 'schema_version'`, "newest migration is 94 but the database records schema 90"},
	} {
		t.Run(name, func(t *testing.T) {
			addr, clk := testdb.Empty(t), newClock()
			e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
			if _, err := e.db.Exec(tamper.sql); err != nil {
				t.Fatal(err)
			}
			e.Close()
			if _, err := openAs(t, addr, clk, 0, &syncBuffer{}); err == nil || !strings.Contains(err.Error(), tamper.want) {
				t.Fatalf("want a refusal containing %q, got %v", tamper.want, err)
			}
		})
	}
}

// A build older than the database knows nothing of the ledger: the compatibility rules decide, and a row it does not know
// (written by the newer build) is not its business, even one that would be refused by the newer build.
func TestAnOlderBuildAgainstANewerLedgerFollowsTheCompatibilityRules(t *testing.T) {
	addr, clk := testdb.Empty(t), newClock()
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	before := ledgerOf(t, e)
	if _, err := e.db.Exec(`UPDATE schema_migrations SET sql_sha256 = ? WHERE number = ?`, strings.Repeat("cd", 32), schemaLedger); err != nil {
		t.Fatal(err)
	}
	e.Close()

	var log syncBuffer
	older := mustOpenAs(t, addr, clk, schemaLedger-1, &log)
	info, err := older.Schema(context.Background())
	if err != nil || info.Database != schemaLedger || info.Code != schemaLedger-1 || !info.Compatible() {
		t.Fatalf("the build before the ledger: %+v %v", info, err)
	}
	if !strings.Contains(log.String(), "running against a database written by a newer version") {
		t.Fatalf("it did not say the database is newer:\n%s", log.String())
	}
	if older.CatalogDetails() == nil || older.CatalogDetails().State != "skipped" {
		t.Fatalf("the catalog of a database newer than the build is not compared: %+v", older.CatalogDetails())
	}
	after := ledgerOf(t, older)
	for n, r := range before {
		if n != schemaLedger && after[n] != r {
			t.Errorf("the older build changed the ledger row of migration %d", n)
		}
	}
	if len(after) != len(before) || after[schemaLedger].SHA256 != strings.Repeat("cd", 32) {
		t.Fatal("the older build wrote to the ledger")
	}
	older.Close()
	// The build that does know the migration refuses the row.
	if _, err := openAs(t, addr, clk, 0, &syncBuffer{}); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("migration %d", schemaLedger)) {
		t.Fatalf("the build that knows migration %d: %v", schemaLedger, err)
	}
}

// A migration that an earlier build recorded as empty (the stand-in) is refused while its objects are missing and the repair
// has not run, and accepted, with a repair time, once the repair has made them.
func TestStandInRecordedAsEmptyIsRefusedUntilRepaired(t *testing.T) {
	addr, clk := testdb.Empty(t), newClock()
	t.Setenv(schemaCheckSkipEnv, "1")
	restore := emptied(t, 57)
	left := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if hasTable(t, left, "outside_flights") || ledgerOf(t, left)[57].SHA256 != emptyChecksum {
		t.Fatal("the simulated build did not leave an empty stand-in in the ledger")
	}
	left.Close()
	restore()
	t.Setenv(schemaCheckSkipEnv, "")

	var log syncBuffer
	cur := mustOpenAs(t, addr, clk, 0, &log)
	row := ledgerOf(t, cur)[57]
	if row.SHA256 != sumOfRendered(cur.db.pg, 57) || row.RepairedAt == 0 {
		t.Fatalf("the repaired stand-in is not recorded as repaired: %+v\n%s", row, log.String())
	}
	if !hasTable(t, cur, "outside_flights") {
		t.Fatal("the repair did not run")
	}
	cur.Close()

	// A migration recorded as empty whose objects are all there is not one the repair can vouch for: it stays refused.
	other, clk2 := testdb.Empty(t), newClock()
	e := mustOpenAs(t, other, clk2, 0, &syncBuffer{})
	if _, err := e.db.Exec(`UPDATE schema_migrations SET sql_sha256 = ? WHERE number = 60`, emptyChecksum); err != nil {
		t.Fatal(err)
	}
	e.Close()
	if _, err := openAs(t, other, clk2, 0, &syncBuffer{}); err == nil || !strings.Contains(err.Error(), "migration 60 was recorded by backfill") {
		t.Fatalf("an empty record of a migration that was not repaired: %v", err)
	}
}

// Servers that start together migrate once: the ledger has one row per migration and every server comes up.
func TestConcurrentStartMigratesOnce(t *testing.T) {
	addr := testdb.Empty(t)
	const servers = 4
	var wg sync.WaitGroup
	engines := make([]*Engine, servers)
	errs := make([]error, servers)
	var logs [servers]syncBuffer
	for i := range engines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			engines[i], errs[i] = openAs(t, addr, newClock(), 0, &logs[i])
		}()
	}
	wg.Wait()
	applied := 0
	for i, e := range engines {
		if errs[i] != nil {
			t.Fatalf("server %d: %v", i, errs[i])
		}
		defer e.Close()
		applied += strings.Count(logs[i].String(), "applied a database migration")
	}
	if applied != len(migrations) {
		t.Errorf("%d migrations applied across %d servers, want %d (each once)", applied, servers, len(migrations))
	}
	if got := ledgerOf(t, engines[0]); len(got) != len(migrations) {
		t.Errorf("%d ledger rows, want %d", len(got), len(migrations))
	}
}

// The doctor reads the ledger without a server: it names an edited migration and a drifted catalog, changes nothing, and is
// healthy on a database that is as it should be.
func TestLedgerReportOfTheDoctor(t *testing.T) {
	addr := testdb.Empty(t)
	if err := Migrate(addr, nil); err != nil {
		t.Fatal(err)
	}
	read := func() LedgerReport {
		db, err := OpenInspected(addr, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		rep, err := db.Ledger(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	rep := read()
	if !rep.Healthy() || !rep.HasLedger || len(rep.Migrations) != len(migrations) || rep.Recorded != len(migrations) || rep.Catalog.State != "ok" {
		t.Fatalf("a database as it should be: healthy %v, %d rows, catalog %+v, problems %v", rep.Healthy(), len(rep.Migrations), rep.Catalog, rep.Problems)
	}
	if rep.StoredCatalogSHA256 != rep.Catalog.SHA256 || rep.CheckedAt == 0 {
		t.Errorf("the fingerprint a server stored (%q at %d) is not the live one (%q)", rep.StoredCatalogSHA256, rep.CheckedAt, rep.Catalog.SHA256)
	}

	e := mustOpenAs(t, addr, newClock(), 0, &syncBuffer{})
	if _, err := e.db.Exec(`UPDATE schema_migrations SET sql_sha256 = ? WHERE number = 33`, strings.Repeat("ef", 32)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`CREATE TABLE made_by_hand (x INTEGER)`); err != nil {
		t.Fatal(err)
	}
	e.Close()
	rep = read()
	if rep.Healthy() || len(rep.Problems) != 1 || rep.Problems[0].Number != 33 || rep.Problems[0].Kind != "edited" ||
		rep.Catalog.State != "drift" || !anyHasPrefix(rep.Catalog.Extra, "T made_by_hand") {
		t.Fatalf("a tampered database: healthy %v problems %v catalog %+v", rep.Healthy(), rep.Problems, rep.Catalog)
	}
}

// In template mode the migration runs as the owner and the server as the weak application role, which has no right to create
// anything: opening a migrated database creates nothing (it used to create meta at every open), checks the ledger and the
// catalog, and records the fingerprint. The application role still cannot migrate: until the migration is a job of its own,
// a server opening an empty database as that role is refused by the database.
func TestMigrateAsTheOwnerAndRunAsTheApplicationRole(t *testing.T) {
	if !testdb.Template() {
		t.Skip("the roles exist in template mode (LAUNCHWAY_TEST_DB=template)")
	}
	asApp := func(addr string) string {
		u, err := url.Parse(addr)
		if err != nil {
			t.Fatal(err)
		}
		u.User = url.UserPassword(testdb.AppRole, testdb.AppRole)
		return u.String()
	}
	addr := testdb.Empty(t) // the owner's address
	if err := Migrate(addr, nil); err != nil {
		t.Fatalf("the owner cannot migrate: %v", err)
	}
	e := mustOpenAs(t, asApp(addr), newClock(), 0, &syncBuffer{})
	if len(ledgerOf(t, e)) != len(migrations) || e.db.catalog == nil || e.db.catalog.State != "ok" {
		t.Fatalf("the server as the application role: %d ledger rows, catalog %+v", len(ledgerOf(t, e)), e.db.catalog)
	}
	var checked int64
	if err := e.db.QueryRow(`SELECT catalog_checked_at FROM schema_state WHERE id = 1`).Scan(&checked); err != nil || checked == 0 {
		t.Fatalf("the application role did not record the fingerprint: %d %v", checked, err)
	}
	if _, err := e.db.Exec(`CREATE TABLE made_by_the_application_role (x INTEGER)`); err == nil {
		t.Fatal("the application role created a table")
	}
	if _, err := openAs(t, asApp(testdb.Empty(t)), newClock(), 0, &syncBuffer{}); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("an empty database opened as the application role: %v", err)
	}
}

// An operator may accept a migration whose texts are known to be equivalent: the ledger takes this build's checksum, says who
// and why, nothing in the schema changes, and a server that refused to start then starts. The refusal names the command and
// prints both checksums in full.
func TestAnOperatorCanAcceptAnEditedMigrationAndTheServerThenStarts(t *testing.T) {
	addr, clk := testdb.Empty(t), newClock()
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	wasSum := ledgerOf(t, e)[57].SHA256
	other := strings.Repeat("ab", 32)
	if _, err := e.db.Exec(`UPDATE schema_migrations SET sql_sha256 = ?, origin = 'applied' WHERE number = 57`, other); err != nil {
		t.Fatal(err)
	}
	e.Close()
	_, err := openAs(t, addr, clk, 0, &syncBuffer{})
	if err == nil {
		t.Fatal("started with an edited migration")
	}
	for _, want := range []string{other, wasSum, "launchway doctor migrations --accept N --reason"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not contain %q:\n%v", want, err)
		}
	}

	db, err := OpenInspected(addr, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.AcceptMigration(57, "ada", " "); err == nil {
		t.Error("accepted without a reason")
	}
	if _, err := db.AcceptMigration(56, "ada", "the same"); !errors.Is(err, ErrAlreadyMatches) {
		t.Errorf("accepting a migration whose checksum matches: %v", err)
	}
	if _, err := db.AcceptMigration(len(migrations)+1, "ada", "x"); err == nil {
		t.Error("accepted a migration this build does not know")
	}
	was, err := db.AcceptMigration(57, "ada", "only a comment changed")
	if err != nil || was.SHA256 != other {
		t.Fatalf("accept: %+v %v", was, err)
	}
	if _, err := db.AcceptMigration(57, "ada", "again"); !errors.Is(err, ErrAlreadyMatches) {
		t.Errorf("accepting twice: %v", err)
	}
	rep, err := db.Ledger(context.Background())
	db.Close()
	if err != nil || !rep.Healthy() {
		t.Fatalf("after accepting: %+v %v", rep.Problems, err)
	}
	row := rep.Migrations[56]
	if row.Number != 57 || row.Origin != "accepted" || row.AcceptedBy != "ada" || row.AcceptedFrom != other || row.AcceptedReason != "only a comment changed" ||
		row.AcceptedAt == 0 || row.SHA256 != wasSum {
		t.Fatalf("the accepted row: %+v", row)
	}
	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if n := len(ledgerOf(t, cur)); n != len(migrations) {
		t.Fatalf("%d rows after accepting", n)
	}
}

// A row written by backfill is verified, and the message says what the ledger knows: that the row was recorded by backfill from
// this build's text, not that the migration was applied with that checksum.
func TestAMismatchOnABackfilledRowIsNotCalledApplied(t *testing.T) {
	addr, clk := testdb.Empty(t), newClock()
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if _, err := e.db.Exec(`UPDATE schema_migrations SET sql_sha256 = ? WHERE number = 20`, strings.Repeat("cd", 32)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`UPDATE schema_migrations SET sql_sha256 = ? WHERE number = ?`, strings.Repeat("ef", 32), schemaLedger); err != nil {
		t.Fatal(err)
	}
	e.Close()
	_, err := openAs(t, addr, clk, 0, &syncBuffer{})
	if err == nil || !strings.Contains(err.Error(), "migration 20 was recorded by backfill") || !strings.Contains(err.Error(), "migration 94 was applied by build") {
		t.Fatalf("the refusal: %v", err)
	}
	if strings.Contains(err.Error(), "migration 20 was applied") {
		t.Errorf("a backfilled row is called applied:\n%v", err)
	}
}

// An accepted checksum leaves a trace: a warning at every start naming who, when and why, and one entry in the audit log, written
// once, for an acceptance that was made offline.
func TestAnAcceptedChecksumIsWarnedAtEveryStartAndAuditedOnce(t *testing.T) {
	addr, clk := testdb.Empty(t), newClock()
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if _, err := e.db.Exec(`UPDATE schema_migrations SET sql_sha256 = ? WHERE number = 60`, strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	e.Close()
	db, err := OpenInspected(addr, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.AcceptMigration(60, "reviewer", "a comment changed"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	for start := 1; start <= 2; start++ {
		var log syncBuffer
		cur := mustOpenAs(t, addr, clk, 0, &log)
		for _, want := range []string{"checksum was accepted by an operator", "migration=60", "accepted_by=reviewer", `reason="a comment changed"`, "accepted_at="} {
			if !strings.Contains(log.String(), want) {
				t.Errorf("start %d: the log does not say %q:\n%s", start, want, log.String())
			}
		}
		entries, err := cur.AuditLog(AuditFilter{Action: "migration.accept"})
		if err != nil || len(entries) != 1 || entries[0].User != "reviewer" || entries[0].Target != "migration/60" || !strings.Contains(entries[0].Detail, "a comment changed") {
			t.Fatalf("start %d: audit entries %+v %v", start, entries, err)
		}
		var audited int64
		if err := cur.db.QueryRow(`SELECT audited_at FROM schema_migrations WHERE number = 60`).Scan(&audited); err != nil || audited == 0 {
			t.Errorf("start %d: the row is not marked as audited: %d %v", start, audited, err)
		}
		cur.Close()
	}
}
