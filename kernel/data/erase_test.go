package data_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	pgxdata "github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// eraseRights reads, for every table, view and sequence of the database outside the system's own schemas, what the erase login
// may do to it: the table rights, and whether it may select, insert or update any column of it.
const eraseRights = `
SELECT n.nspname || '.' || c.relname,
       has_table_privilege($1, c.oid, 'SELECT'), has_table_privilege($1, c.oid, 'INSERT'), has_table_privilege($1, c.oid, 'UPDATE'),
       has_table_privilege($1, c.oid, 'DELETE'), has_table_privilege($1, c.oid, 'TRUNCATE'),
       has_table_privilege($1, c.oid, 'REFERENCES'), has_table_privilege($1, c.oid, 'TRIGGER'),
       has_any_column_privilege($1, c.oid, 'SELECT'), has_any_column_privilege($1, c.oid, 'INSERT'),
       has_any_column_privilege($1, c.oid, 'UPDATE')
FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f') AND n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'`

// readableColumns are the columns of a relation ($2) a login ($1) may read.
const readableColumns = `
SELECT a.attname FROM pg_catalog.pg_attribute a
WHERE a.attrelid = $2::text::regclass AND a.attnum > 0 AND NOT a.attisdropped
  AND has_column_privilege($1, a.attrelid, a.attnum, 'SELECT') ORDER BY a.attname`

// relationRights is what the erase login may do to one relation.
type relationRights struct {
	name                                                          string
	sel, ins, upd, del, trunc, refs, trig, colSel, colIns, colUpd bool
}

// The erase login holds exactly its rights and no more, on every relation of a database that also has a module's tables: select
// and delete on each table of the ledger the pinned list marks erased and on each of its partitions; the columns of the table of
// Organizations that binding reads; and nothing at all on any other relation (the installation's trail, the module's tables, the
// sequences, the migration ledger). It may insert, update, truncate, reference or trigger nothing.
func TestTheEraseLoginHoldsOnlyTheRightsOnTheLedger(t *testing.T) {
	handle := testlib.AppHandle(t, testlib.DatabaseURL(t, fixture.Source()))
	ledger := 0
	for _, r := range eraseRightsOf(t, handle) {
		if erasedRelation(r.name) {
			ledger++
		}
		if problem := r.problem(); problem != "" {
			t.Errorf("the erase login %s %s: %+v", problem, r.name, r)
		}
	}
	if ledger < 50 {
		t.Errorf("the erase login may delete from %d relations of the ledger, want the two tables and two years of months of each", ledger)
	}
	if got := strings.Join(columnsOf(t, handle, testlib.EraseLogin, "kernel.organizations"), ","); got != "home_cell,id,state" {
		t.Errorf("the erase login reads the columns %s of the table of Organizations, want home_cell, id and state", got)
	}
	for _, r := range eraseRightsOf(t, handle) {
		if got := strings.Join(columnsOf(t, handle, testlib.EraseLogin, r.name), ","); erasedRelation(r.name) && got != "id,org_id,txn_at" {
			t.Errorf("the erase login reads the columns %s of %s, want only the Organization, the id and the month", got, r.name)
		}
	}
}

// problem says what is wrong with the erase login's rights on the relation, or nothing.
func (r relationRights) problem() string {
	switch {
	case r.writes():
		return "may write other than by deleting"
	case erasedRelation(r.name):
		if r.sel || !r.colSel || !r.del {
			return "may not delete, or may read more than the key of"
		}
	case r.name == "kernel.organizations":
		if r.sel || r.del || !r.colSel {
			return "holds the wrong rights on"
		}
	case r.sel || r.del || r.colSel:
		return "may read or delete"
	}
	return ""
}

// writes says whether the login may change the relation other than by deleting rows.
func (r relationRights) writes() bool {
	return r.ins || r.upd || r.trunc || r.refs || r.trig || r.colIns || r.colUpd
}

// eraseRightsOf reads the erase login's rights on every relation.
func eraseRightsOf(t *testing.T, handle pgxdata.DBTX) []relationRights {
	t.Helper()
	rows, err := handle.Query(t.Context(), eraseRights, testlib.EraseLogin)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var all []relationRights
	for rows.Next() {
		var r relationRights
		if err = rows.Scan(&r.name, &r.sel, &r.ins, &r.upd, &r.del, &r.trunc, &r.refs, &r.trig, &r.colSel, &r.colIns, &r.colUpd); err != nil {
			t.Fatal(err)
		}
		all = append(all, r)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	return all
}

// columnsOf reads the columns of a relation a login may read.
func columnsOf(t *testing.T, handle pgxdata.DBTX, login, relation string) []string {
	t.Helper()
	rows, err := handle.Query(t.Context(), readableColumns, login, relation)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var c string
		if err = rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		columns = append(columns, c)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	return columns
}

// erasedRelation says whether a relation, schema.name, is a table of the ledger the pinned list marks erased or a partition of one.
func erasedRelation(name string) bool {
	for _, t := range pgxdata.AppendOnly() {
		if t.Erased && strings.HasPrefix(name, t.Name) {
			return true
		}
	}
	return false
}

// The statements of the erase login's world, run as the application login: an Organization (named by its id, $1) in a state
// ($2), with two entries in its ledger and one sealed side row, written bound to it.
const (
	makeOrganization = `INSERT INTO kernel.organizations (id, slug, home_cell) VALUES ($1::text::uuid, 'o' || replace($1::text, '-', ''), 'c1')`
	stepOrganization = `UPDATE kernel.organizations SET state = $2::text WHERE id = $1::text::uuid`
	writeLedger      = `
WITH bound AS (SELECT set_config('launchway.org', $1::text, true))
INSERT INTO kernel.record_entries (org_id, id, happened_at, topic, outcome, actor_kind, via, target_topic, target_id, entry_sum)
SELECT $1::text::uuid, gen_random_uuid(), now(), 'a.b', 'succeeded', 'system', 'job', 'x', gen_random_uuid(), sha256('x')
FROM bound, generate_series(1, 2)`
	writePrivate = `
WITH bound AS (SELECT set_config('launchway.org', $1::text, true))
INSERT INTO kernel.record_private (org_id, id, fields_sealed) SELECT $1::text::uuid, gen_random_uuid(), decode('010100000001' || repeat('00', 56), 'hex') FROM bound`
	countLedger = `
WITH bound AS (SELECT set_config('launchway.org', $1::text, true))
SELECT (SELECT count(*) FROM kernel.record_entries) + (SELECT count(*) FROM kernel.record_private) FROM bound`
	bindTo = `SELECT set_config('launchway.org', $1::text, true)`
)

// eraseWorld is a database with Organizations in the states given, each with rows in its ledger, and a pool on the erase login.
type eraseWorld struct {
	app   *pgxpool.Pool
	erase *pgxpool.Pool
	orgs  map[string]string
}

// newEraseWorld makes one Organization for each name, stepped along the line of states to the state the name says.
func newEraseWorld(t *testing.T, names ...string) *eraseWorld {
	t.Helper()
	appURL := testlib.DatabaseURL(t, fixture.Source())
	w := &eraseWorld{app: pgPool(t, appURL), erase: pgPool(t, testlib.EraseURL(t, appURL)), orgs: map[string]string{}}
	steps := map[string][]string{"active": nil, "deleting": {"deleting"}, "deleted": {"deleting", "deleted"}, "suspended": {"suspended"}}
	for _, name := range names {
		id := uuid.Must(uuid.NewV7()).String()
		w.orgs[name] = id
		state, _, _ := strings.Cut(name, "-")
		for _, stmt := range []string{makeOrganization, writeLedger, writePrivate} {
			if _, err := w.app.Exec(t.Context(), stmt, id); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		for _, s := range steps[state] {
			if _, err := w.app.Exec(t.Context(), stepOrganization, id, s); err != nil {
				t.Fatalf("%s to %s: %v", name, s, err)
			}
		}
	}
	return w
}

// try runs a statement as the erase login in a transaction bound to the Organization named (none for ""), rolls it back and says
// how many rows it touched and how it ended.
func (w *eraseWorld) try(t *testing.T, bound, stmt string) (int64, error) {
	t.Helper()
	tx, err := w.erase.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if rerr := tx.Rollback(t.Context()); rerr != nil {
			t.Fatal(rerr)
		}
	}()
	if bound != "" {
		if _, err = tx.Exec(t.Context(), bindTo, w.orgs[bound]); err != nil {
			t.Fatal(err)
		}
	}
	tag, err := tx.Exec(t.Context(), stmt)
	return tag.RowsAffected(), err
}

// ledgerOf is how many rows of its ledger an Organization holds, read by the application bound to it.
func (w *eraseWorld) ledgerOf(t *testing.T, name string) int64 {
	t.Helper()
	var n int64
	if err := w.app.QueryRow(t.Context(), countLedger, w.orgs[name]).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The erase login cannot delete the ledger of an Organization that is not being deleted, even bound to it: the database refuses
// the delete for an active, a suspended and an already deleted Organization, on each table of the ledger, whether the delete is
// written by hand or is the sweep's own statement, and the rows stay.
func TestTheEraseLoginCannotEraseTheLedgerOfAnOrganizationThatIsNotBeingDeleted(t *testing.T) {
	w := newEraseWorld(t, "active", "suspended", "deleted")
	for name := range w.orgs {
		for _, stmt := range []string{"DELETE FROM kernel.record_entries", "DELETE FROM kernel.record_private"} {
			if _, err := w.try(t, name, stmt); !testlib.RefusedByPolicy(err) {
				t.Errorf("%s, bound to the Organization %s: %s", stmt, name, testlib.Describe(err))
			}
		}
		if _, err := w.try(t, name, "SELECT kernel.sweep_batch('kernel', 'record_entries', 100)"); err == nil {
			t.Errorf("the sweep's statement erased the ledger of the Organization %s", name)
		}
		if got := w.ledgerOf(t, name); got != 3 {
			t.Errorf("the Organization %s holds %d rows of its ledger, want 3", name, got)
		}
	}
}

// The erase login reaches the ledger of the Organization it is bound to, which is being deleted, and no other: another
// Organization being deleted too is neither seen nor deleted, by a delete that names it, and unbound the login sees nothing.
func TestTheEraseLoginErasesOnlyTheBoundOrganizationBeingDeleted(t *testing.T) {
	w := newEraseWorld(t, "deleting-mine", "deleting-other")
	other := w.orgs["deleting-other"]
	if n, err := w.try(t, "deleting-mine", "DELETE FROM kernel.record_entries"); err != nil || n != 2 {
		t.Errorf("the erase of the bound Organization's entries removed %d rows (%v), want 2", n, err)
	}
	if n, err := w.try(t, "deleting-mine", "DELETE FROM kernel.record_private"); err != nil || n != 1 {
		t.Errorf("the erase of the bound Organization's sealed side removed %d rows (%v), want 1", n, err)
	}
	for _, stmt := range []string{
		"DELETE FROM kernel.record_entries WHERE org_id = '" + other + "'",
		"DELETE FROM kernel.record_private WHERE org_id = '" + other + "'",
		"SELECT 1 FROM kernel.record_entries WHERE org_id = '" + other + "'",
		"SELECT 1 FROM kernel.record_private WHERE org_id = '" + other + "'",
	} {
		if n, err := w.try(t, "deleting-mine", stmt); err != nil || n != 0 {
			t.Errorf("%s, bound to another Organization: %d rows, %s", stmt, n, testlib.Describe(err))
		}
	}
	for _, stmt := range []string{"SELECT 1 FROM kernel.record_entries", "DELETE FROM kernel.record_entries"} {
		if n, err := w.try(t, "", stmt); err != nil || n != 0 {
			t.Errorf("%s, unbound: %d rows, %s", stmt, n, testlib.Describe(err))
		}
	}
	if got := w.ledgerOf(t, "deleting-other"); got != 3 {
		t.Errorf("the other Organization holds %d rows of its ledger, want 3", got)
	}
}

// Bound to an Organization being deleted, the erase login can do nothing but read and delete its ledger: it cannot insert, update
// or empty a table of the ledger, and it cannot read or write the installation's trail, a module's table, the migration ledger,
// the columns of the table of Organizations it has no need of, or run the door for writers.
func TestTheEraseLoginTouchesNothingButTheLedger(t *testing.T) {
	w := newEraseWorld(t, "deleting", "active")
	id := w.orgs["deleting"]
	for _, stmt := range []string{
		"INSERT INTO kernel.record_entries (org_id, id, happened_at, topic, outcome, actor_kind, via, target_topic, target_id, entry_sum) VALUES ('" + id + "', gen_random_uuid(), now(), 'a.b', 'succeeded', 'system', 'job', 'x', gen_random_uuid(), sha256('x'))",
		"INSERT INTO kernel.record_private (org_id, id, fields_sealed) VALUES ('" + id + "', gen_random_uuid(), decode('010100000001' || repeat('00', 56), 'hex'))",
		"UPDATE kernel.record_entries SET topic = topic",
		"UPDATE kernel.record_private SET fields_sealed = fields_sealed",
		"TRUNCATE kernel.record_entries",
		"TRUNCATE kernel.record_private",
		"SELECT 1 FROM kernel.cell_entries",
		"DELETE FROM kernel.cell_entries",
		"SELECT 1 FROM fixture.widgets",
		"DELETE FROM fixture.widgets",
		"SELECT slug FROM kernel.organizations",
		"UPDATE kernel.organizations SET state = state",
		"DELETE FROM kernel.organizations",
		"SELECT 1 FROM kernel.schema_migrations",
		"SELECT kernel.bind_for_write('launchway.org', '" + id + "')",
	} {
		if _, err := w.try(t, "deleting", stmt); !testlib.RefusedByPolicy(err) {
			t.Errorf("%s: %s", stmt, testlib.Describe(err))
		}
	}
}

// The erase login reads nothing of the ledger but the key of a row: bound to an Organization being deleted or to a live one, a read
// of any other column (the facts, the actor, the topic, the sum, the sealed fields), of every column, or of a column of a month's
// partition read directly, is refused.
func TestTheEraseLoginReadsNothingOfTheLedgerButItsKey(t *testing.T) {
	w := newEraseWorld(t, "deleting", "active")
	handle := testlib.AppHandle(t, testlib.DatabaseURL(t, fixture.Source()))
	var stmts []string
	for _, table := range []string{"kernel.record_entries", "kernel.record_private", "kernel.record_entries_2027_01"} {
		stmts = append(stmts, "SELECT * FROM "+table)
		for _, column := range columnsOf(t, handle, testlib.AppLogin, table) {
			if column != "org_id" && column != "id" && column != "txn_at" {
				stmts = append(stmts, "SELECT "+column+" FROM "+table)
			}
		}
	}
	if len(stmts) < 25 {
		t.Fatalf("only %d reads were tried", len(stmts))
	}
	for name := range w.orgs {
		for _, stmt := range stmts {
			if _, err := w.try(t, name, stmt); !testlib.RefusedByPolicy(err) {
				t.Errorf("%s, bound to the Organization %s: %s", stmt, name, testlib.Describe(err))
			}
		}
		if n, err := w.try(t, name, "SELECT org_id, id, txn_at FROM kernel.record_entries"); err != nil || n != 2 {
			t.Errorf("the key of the bound Organization's entries: %d rows, %s", n, testlib.Describe(err))
		}
	}
}
