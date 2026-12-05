package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
)

// launchway doctor migrations prints the ledger and says plainly what is wrong with it.
func TestDoctorMigrationsPrintsTheLedgerAndNamesAnEditedMigration(t *testing.T) {
	addr := filepath.Join(t.TempDir(), "launchway.db")
	if err := engine.Migrate(addr, nil); err != nil {
		t.Fatal(err)
	}
	report := func() engine.LedgerReport {
		db, err := engine.OpenInspected(addr, 0)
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
	rep := report()
	text := strings.Join(ledgerLines(rep, false), "\n")
	if !rep.Healthy() || !strings.Contains(text, "every stored checksum matches this build's text of the migration (none was accepted") ||
		!strings.Contains(text, "are what this build's migrations create") || strings.Contains(text, "PROBLEM") {
		t.Fatalf("a healthy database:\n%s", text)
	}
	if n := strings.Count(text, "\n  "); n < len(rep.Migrations) {
		t.Errorf("the full listing has %d indented lines for %d migrations", n, len(rep.Migrations))
	}
	if sum := strings.Join(ledgerLines(rep, true), "\n"); strings.Contains(sum, "backfilled  ") {
		t.Errorf("--summary lists migrations:\n%s", sum)
	}

	db, err := engine.OpenInspected(addr, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(context.Background(), `UPDATE schema_migrations SET sql_sha256 = 'beef' WHERE number = 40`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	rep = report()
	text = strings.Join(ledgerLines(rep, true), "\n")
	if rep.Healthy() || !strings.Contains(text, "PROBLEM") || !strings.Contains(text, "migration 40 was recorded by backfill") || !strings.Contains(text, "with checksum beef") ||
		!strings.Contains(text, "must never be edited") {
		t.Fatalf("an edited migration:\n%s", text)
	}
}

// --accept re-records a migration, says who and why in the listing, and refuses to do it for a migration that already matches.
func TestDoctorMigrationsAcceptShowsInTheListing(t *testing.T) {
	addr := filepath.Join(t.TempDir(), "launchway.db")
	if err := engine.Migrate(addr, nil); err != nil {
		t.Fatal(err)
	}
	db, err := engine.OpenInspected(addr, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(context.Background(), `UPDATE schema_migrations SET sql_sha256 = 'beef' WHERE number = 40`); err != nil {
		t.Fatal(err)
	}
	if err := acceptMigration(db, 41, "ada", "same text"); err == nil || !strings.Contains(err.Error(), "nothing to accept") {
		t.Fatalf("accepting a migration that matches: %v", err)
	}
	if err := acceptMigration(db, 40, "ada", ""); err == nil {
		t.Fatal("accepted without a reason")
	}
	if err := acceptMigration(db, 40, "ada", "only a comment changed"); err != nil {
		t.Fatal(err)
	}
	rep, err := db.Ledger(context.Background())
	if err != nil || !rep.Healthy() {
		t.Fatalf("%+v %v", rep.Problems, err)
	}
	text := strings.Join(ledgerLines(rep, false), "\n")
	if !strings.Contains(text, "accepted by ada") || !strings.Contains(text, "only a comment changed") || !strings.Contains(text, "(was beef)") {
		t.Fatalf("the listing does not show the accepted row:\n%s", text)
	}
}

// The summary says what is true: an accepted checksum is listed, and the doctor does not claim that nothing was accepted.
func TestDoctorSummaryListsAcceptedChecksums(t *testing.T) {
	addr := filepath.Join(t.TempDir(), "launchway.db")
	if err := engine.Migrate(addr, nil); err != nil {
		t.Fatal(err)
	}
	db, err := engine.OpenInspected(addr, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(context.Background(), `UPDATE schema_migrations SET sql_sha256 = 'beef' WHERE number = 40`); err != nil {
		t.Fatal(err)
	}
	if err := acceptMigration(db, 40, "ada", "only a comment changed"); err != nil {
		t.Fatal(err)
	}
	rep, err := db.Ledger(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(ledgerLines(rep, true), "\n")
	for _, want := range []string{"ACCEPTED  40", "by ada", "only a comment changed", "not yet written to the audit log", "an operator accepted it"} {
		if !strings.Contains(text, want) {
			t.Errorf("the summary does not say %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "none was accepted") {
		t.Errorf("the summary claims nothing was accepted:\n%s", text)
	}
}

func TestDoctorSaysWhatIsStillToRunOnline(t *testing.T) {
	rep := engine.LedgerReport{Online: "attention", Jobs: []engine.OnlineJob{
		{Migration: 96, Step: "fill", State: "done", RunsAs: "app"},
		{Migration: 96, Step: "index", State: "waiting", RunsAs: "owner", LastError: "does not own the table"},
		{Migration: 97, Step: "key", State: "running", RunsAs: "owner", Holder: "host/1/ab", LeaseUntil: 1_700_000_000_000, RowsDone: 5},
	}}
	text := strings.Join(onlineLines(rep), "\n")
	for _, want := range []string{"2 of 3 still to run", "NEED ATTENTION", "migration 96, step index (waiting", "does not own the table", "held by host/1/ab"} {
		if !strings.Contains(text, want) {
			t.Errorf("the report lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "step fill") {
		t.Errorf("a step that is done is listed:\n%s", text)
	}
	if got := onlineLines(engine.LedgerReport{Online: "complete", Jobs: make([]engine.OnlineJob, 3)}); len(got) != 1 || !strings.Contains(got[0], "all 3 are done") {
		t.Errorf("%v", got)
	}
	if onlineLines(engine.LedgerReport{}) != nil {
		t.Error("a database with no online migration prints a line")
	}
}
