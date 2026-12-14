package data_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// The statements of the tests of the check at commit: the binding of a transaction as the tenancy part makes it (the Organization,
// whether the check is off, the bookkeeping of the unit), an entry of the ledger of a topic, and an Organization in a state.
const (
	bindChecked = "SELECT set_config($1, $2, true), set_config($3, $4, true), set_config($5, $6, true)"
	recordEntry = `INSERT INTO kernel.record_entries (org_id, id, happened_at, topic, outcome, actor_kind, via, target_topic, target_id, entry_sum)
VALUES ($1, gen_random_uuid(), now(), $2, 'succeeded', 'system', 'job', 'x', gen_random_uuid(), sha256('x'))`
	addNote       = "INSERT INTO probe.notes (org_id, id, body) VALUES ($1, $2, 'x')"
	deleteNote    = "DELETE FROM probe.notes WHERE id = $1"
	countNote     = "SELECT count(*) FROM probe.notes WHERE id = $1"
	makeOrgIn     = `INSERT INTO kernel.organizations (id, slug, home_cell) VALUES ($1::text::uuid, 'o' || replace($1::text, '-', ''), 'c1')`
	stepOrgTo     = `UPDATE kernel.organizations SET state = $2::text WHERE id = $1::text::uuid`
	clearWritten  = "SELECT set_config('launchway.unit_written', '', true)"
	unitOn        = "on"
	unitOff       = ""
	noBookkeeping = ""
)

// binding is how a test binds its transaction: as a unit's ("on", checked at commit) or as the kernel's own work, and the tables
// of the unit's bookkeeping.
type binding struct{ unit, kept string }

// commitIn runs fn in a transaction bound to org as b says, commits it, and returns the commit's error.
func commitIn(t *testing.T, pool *pgxpool.Pool, org uuid.UUID, b binding, fn func(tx pgx.Tx)) error {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(t, tx)
	must(t, tx, bindChecked, data.OrgSetting, org.String(), data.UnitSetting, b.unit, data.UnitKeptSetting, b.kept)
	fn(tx)
	return tx.Commit(t.Context())
}

// noted says whether the note was committed.
func noted(t *testing.T, pool *pgxpool.Pool, org, note uuid.UUID) bool {
	t.Helper()
	var n int64
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(t, tx)
	must(t, tx, bindChecked, data.OrgSetting, org.String(), data.UnitSetting, unitOff, data.UnitKeptSetting, noBookkeeping)
	if err = tx.QueryRow(t.Context(), countNote, note).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// A unit's transaction (bound with launchway.unit = 'on') that wrote a row behind the wall that needs an entry, and wrote no
// entry of the ledger, does not commit: the database refuses the COMMIT itself and names the tables, and the row is not there.
// An entry clears it (one that only ends a call does not), and so do the bookkeeping of its unit and a write rolled back to a
// save point; an entry rolled back to a save point does not. The kernel's own work, bound without the mark, is not checked.
func TestTheDatabaseRefusesTheCommitOfAnUnrecordedWrite(t *testing.T) {
	pool := testlib.Database(t, probe("mark"))
	org := uuid.New()
	checked := binding{unit: unitOn, kept: noBookkeeping}
	for _, c := range []struct {
		name   string
		b      binding
		write  func(tx pgx.Tx, note uuid.UUID)
		commit bool
	}{
		{"a write and nothing recorded", checked, func(tx pgx.Tx, note uuid.UUID) { must(t, tx, addNote, org, note) }, false},
		{"a write and an entry", checked, func(tx pgx.Tx, note uuid.UUID) {
			must(t, tx, addNote, org, note)
			must(t, tx, recordEntry, org, "probe.noted")
		}, true},
		{"an entry, then a write", checked, func(tx pgx.Tx, note uuid.UUID) {
			must(t, tx, recordEntry, org, "probe.noted")
			must(t, tx, addNote, org, note)
		}, true},
		{"a write and only the entry that ends a call", checked, func(tx pgx.Tx, note uuid.UUID) {
			must(t, tx, addNote, org, note)
			must(t, tx, recordEntry, org, "api.call")
		}, false},
		{"a write and only the entry of a read", checked, func(tx pgx.Tx, note uuid.UUID) {
			must(t, tx, addNote, org, note)
			must(t, tx, recordEntry, org, "api.read")
		}, false},
		{"a write, its mark cleared by hand, and the entry of a read", checked, func(tx pgx.Tx, note uuid.UUID) {
			must(t, tx, addNote, org, note)
			must(t, tx, clearWritten)
			must(t, tx, recordEntry, org, "api.read")
		}, false},
		{"the entry of a read and no write", checked, func(tx pgx.Tx, _ uuid.UUID) { must(t, tx, recordEntry, org, "api.read") }, true},
		{"no write and no entry", checked, func(pgx.Tx, uuid.UUID) {}, true},
		{"a write of the unit's bookkeeping", binding{unit: unitOn, kept: "probe.events,probe.notes"}, func(tx pgx.Tx, note uuid.UUID) { must(t, tx, addNote, org, note) }, true},
		{"a write of another table than the bookkeeping", binding{unit: unitOn, kept: "probe.events"}, func(tx pgx.Tx, note uuid.UUID) { must(t, tx, addNote, org, note) }, false},
		{"a write of the kernel's own unrecorded work", binding{unit: unitOff}, func(tx pgx.Tx, note uuid.UUID) { must(t, tx, addNote, org, note) }, true},
		{"a write rolled back to a save point", checked, func(tx pgx.Tx, _ uuid.UUID) {
			must(t, tx, "SAVEPOINT a")
			must(t, tx, addNote, org, uuid.New())
			must(t, tx, "ROLLBACK TO SAVEPOINT a")
		}, true},
		{"an entry rolled back to a save point", checked, func(tx pgx.Tx, note uuid.UUID) {
			must(t, tx, addNote, org, note)
			must(t, tx, "SAVEPOINT a")
			must(t, tx, recordEntry, org, "probe.noted")
			must(t, tx, "ROLLBACK TO SAVEPOINT a")
		}, false},
	} {
		note := uuid.New()
		err := commitIn(t, pool, org, c.b, func(tx pgx.Tx) { c.write(tx, note) })
		tables, refused := data.Unrecorded(err)
		switch {
		case c.commit && err != nil:
			t.Errorf("%s: the commit was refused: %v", c.name, err)
		case !c.commit && (!refused || !slices.Equal(tables, []string{"probe.notes"})):
			t.Errorf("%s: the commit was not refused for probe.notes: %v", c.name, err)
		case !c.commit && noted(t, pool, org, note):
			t.Errorf("%s: the refused write is there", c.name)
		}
	}
}

// A delete while the bound Organization is being deleted is its erasure, which records nothing: it commits. The same delete of an
// active Organization is refused.
func TestTheErasureOfAnOrganizationCommitsUnrecorded(t *testing.T) {
	pool := testlib.Database(t, probe("mark"))
	for _, state := range []string{"active", "deleting"} {
		org, note := uuid.New(), uuid.New()
		if err := commitIn(t, pool, org, binding{unit: unitOff}, func(tx pgx.Tx) {
			must(t, tx, makeOrgIn, org.String())
			must(t, tx, addNote, org, note)
			if state != "active" {
				must(t, tx, stepOrgTo, org.String(), "suspended")
				must(t, tx, stepOrgTo, org.String(), state)
			}
		}); err != nil {
			t.Fatal(err)
		}
		err := commitIn(t, pool, org, binding{unit: unitOn}, func(tx pgx.Tx) { must(t, tx, deleteNote, note) })
		if _, refused := data.Unrecorded(err); refused != (state == "active") {
			t.Errorf("a delete of an Organization that is %s: %v", state, err)
		}
	}
}

// BenchmarkTheCheckAtCommit measures what the check at commit costs a unit's transaction that writes and records: the same
// transaction (bind, one entry, write, COMMIT) on two tables behind the wall that differ only in the deferred trigger, one row in
// one statement, a thousand statements of one row, and ten thousand rows in one statement. The difference is the trigger's
// condition, evaluated for each row, and the one check queued for the transaction and run at its COMMIT.
func BenchmarkTheCheckAtCommit(b *testing.B) {
	url := testlib.DatabaseURL(b, probe("mark"))
	cfg, err := pgxpool.ParseConfig(testlib.OwnerURL(b, url))
	if err != nil {
		b.Fatal(err)
	}
	cfg.MaxConns = 1
	owner, err := pgxpool.NewWithConfig(b.Context(), cfg)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(owner.Close)
	for _, sql := range benchTables {
		if _, err := owner.Exec(b.Context(), sql); err != nil {
			b.Fatal(err)
		}
	}
	org := uuid.New()
	for _, k := range []struct {
		name string
		rows int
		fill string
	}{
		{"1-row", 1, "INSERT INTO %s (org_id, id, body) VALUES ($1, gen_random_uuid(), 'x')"},
		{"1000-statements", 1000, "DO $b$ BEGIN FOR i IN 1..1000 LOOP INSERT INTO %s (org_id, id, body) VALUES (current_setting('launchway.org')::uuid, gen_random_uuid(), 'x'); END LOOP; END $b$"},
		{"10000-rows", 10000, "INSERT INTO %s (org_id, id, body) SELECT $1, gen_random_uuid(), 'x' FROM generate_series(1, 10000)"},
	} {
		b.Run(k.name, func(b *testing.B) {
			var with, without time.Duration
			n := 0
			for b.Loop() {
				with += timeUnit(b, owner, org, k.fill, "probe.notes")
				without += timeUnit(b, owner, org, k.fill, "probe.unchecked")
				n++
			}
			per := func(d time.Duration) float64 { return float64(d.Nanoseconds()) / 1e3 / float64(n) }
			b.ReportMetric(per(with), "checked-us/tx")
			b.ReportMetric(per(without), "unchecked-us/tx")
			b.ReportMetric((per(with)-per(without))/float64(k.rows), "check-us/row")
		})
	}
}

// benchTables makes the table the benchmark compares with: probe.notes behind the wall without the deferred trigger.
var benchTables = []string{
	"CREATE TABLE probe.unchecked (LIKE probe.notes INCLUDING ALL)",
	"SELECT kernel.wall('probe.unchecked')",
	"DROP TRIGGER unit_commit ON probe.unchecked",
}

// timeUnit times one unit's transaction that records one entry and fills table, from its binding to its COMMIT. The entry comes
// first because a write to the table without the check, with none queued and nothing recorded, is refused at once; the check at
// commit reads the same marks either way.
func timeUnit(b *testing.B, pool *pgxpool.Pool, org uuid.UUID, fill, table string) time.Duration {
	b.Helper()
	start := time.Now()
	tx, err := pool.Begin(b.Context())
	if err != nil {
		b.Fatal(err)
	}
	defer rollback(b, tx)
	steps := []struct {
		sql  string
		args []any
	}{
		{bindChecked, []any{data.OrgSetting, org.String(), data.UnitSetting, unitOn, data.UnitKeptSetting, noBookkeeping}},
		{recordEntry, []any{org, "probe.noted"}},
		{fmt.Sprintf(fill, table), nil},
	}
	if !strings.HasPrefix(fill, "DO") {
		steps[2].args = []any{org}
	}
	for _, s := range steps {
		if _, err := tx.Exec(b.Context(), s.sql, s.args...); err != nil {
			b.Fatal(err)
		}
	}
	if err := tx.Commit(b.Context()); err != nil {
		b.Fatal(err)
	}
	return time.Since(start)
}

// BenchmarkTheCheckAtCommitOnTheServer measures the same cost on the server alone, with no round trip in it: a block of the
// server's own language runs a thousand units one after the other in one transaction of the owner that is rolled back, each
// clearing the marks of a unit, marking it recorded, writing one row and running its deferred check at once (SET CONSTRAINTS ...
// IMMEDIATE, what COMMIT does), on the table with the deferred trigger and on the one without, alternating; the unit is marked
// recorded before it writes because a write to the table without the check, with none queued and nothing recorded, is refused at
// once. Only the block is timed. The difference is what the check adds to a unit's transaction that writes one row.
func BenchmarkTheCheckAtCommitOnTheServer(b *testing.B) {
	url := testlib.DatabaseURL(b, probe("mark"))
	cfg, err := pgxpool.ParseConfig(testlib.OwnerURL(b, url))
	if err != nil {
		b.Fatal(err)
	}
	cfg.MaxConns = 1
	owner, err := pgxpool.NewWithConfig(b.Context(), cfg)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(owner.Close)
	for _, sql := range benchTables {
		if _, err := owner.Exec(b.Context(), sql); err != nil {
			b.Fatal(err)
		}
	}
	const units = 1000
	org := uuid.New()
	block := func(table string) string {
		return fmt.Sprintf(`DO $b$ BEGIN FOR i IN 1..%d LOOP
PERFORM set_config('launchway.unit_queued', '', true), set_config('launchway.unit_unrecorded', '', true),
    set_config('launchway.unit_recorded', '', true);
PERFORM set_config('launchway.unit_recorded', 'on', true);
INSERT INTO %s (org_id, id, body) VALUES ('%s', gen_random_uuid(), 'x');
SET CONSTRAINTS ALL IMMEDIATE;
SET CONSTRAINTS ALL DEFERRED;
END LOOP; END $b$`, units, table, org)
	}
	run := func(table string) time.Duration {
		tx, err := owner.Begin(b.Context())
		if err != nil {
			b.Fatal(err)
		}
		defer rollback(b, tx)
		if _, err := tx.Exec(b.Context(), bindChecked, data.OrgSetting, org.String(), data.UnitSetting, unitOn, data.UnitKeptSetting, noBookkeeping); err != nil {
			b.Fatal(err)
		}
		start := time.Now()
		if _, err := tx.Exec(b.Context(), block(table)); err != nil {
			b.Fatal(err)
		}
		return time.Since(start)
	}
	var with, without time.Duration
	n := 0
	for b.Loop() {
		with += run("probe.notes")
		without += run("probe.unchecked")
		n++
	}
	per := func(d time.Duration) float64 { return float64(d.Nanoseconds()) / 1e3 / float64(n*units) }
	b.ReportMetric(per(with), "checked-us/unit")
	b.ReportMetric(per(without), "unchecked-us/unit")
	b.ReportMetric(per(with-without), "check-us/unit")
}
