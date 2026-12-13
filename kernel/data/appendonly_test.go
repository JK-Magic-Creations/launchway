package data_test

import (
	"context"
	"embed"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	pgxdata "github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data/internal/dbq"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data/setup"
)

//go:embed testdata/future_partition.sql
var futurePartition embed.FS

// growOnly are the tables that only grow, from the pinned list the setup is filled in with: the application and the owner may add
// rows and read them and nothing else, and the erase login may read and delete the rows of the ones that are erased.
func growOnly() []string {
	var out []string
	for _, t := range pgxdata.AppendOnly() {
		out = append(out, strings.TrimPrefix(t.Name, "kernel."))
	}
	return out
}

// erased says whether the erase login may delete from a table that only grows (or a partition of it, by its name): the list marks
// the ones whose rows of a deleted Organization the sweep removes on the erase login.
func erased(relation string) bool {
	for _, t := range pgxdata.AppendOnly() {
		if strings.HasPrefix(relation, strings.TrimPrefix(t.Name, "kernel.")) {
			return t.Erased
		}
	}
	return false
}

// rightsOf reads, for one login, what it may do to a table and to every partition of it.
func rightsOf(t *testing.T, url, login, table string) []dbq.TableRightsRow {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	rows, err := dbq.New(pool).TableRights(t.Context(), dbq.TableRightsParams{SchemaName: "kernel", TableName: table, Login: login})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// rightsProblems reads what a login may do to a table of the growing kind and to each partition of it, and says what is wrong: the
// application and the owner may select and insert and nothing else, the application naming every column but txn_at, the read
// login may select only, and the erase login may delete on the tables the list marks erased, reading only the key of a row, and
// has nothing at all on the others.
func rightsProblems(t *testing.T, url, table string) []string {
	t.Helper()
	var out []string
	for _, login := range []string{testlib.AppLogin, testlib.OwnerLogin, testlib.ReadLogin, testlib.EraseLogin} {
		for _, r := range rightsOf(t, url, login, table) {
			if !rightsAsTheyShouldBe(login, r) {
				out = append(out, login+" on "+r.TableName+": "+fmt.Sprintf("%+v", r))
			}
		}
	}
	return out
}

// growRights are the rights a login is held to on a relation of a table that only grows; nobody may update or truncate.
type growRights struct{ sel, insert, del bool }

// rightsAsTheyShouldBe says whether a login's rights on a relation of a table that only grows are the ones it should have: the
// application and the owner select and insert (the application never naming txn_at), the read login selects, and the erase login
// deletes on the erased tables (reading the key of a row only, which the tests of the erase login hold) and has nothing on the others.
func rightsAsTheyShouldBe(login string, r dbq.TableRightsRow) bool {
	want := map[string]growRights{
		testlib.AppLogin:   {sel: true, insert: true},
		testlib.OwnerLogin: {sel: true, insert: true},
		testlib.ReadLogin:  {sel: true},
		testlib.EraseLogin: {del: erased(r.TableName)},
	}[login]
	got := growRights{sel: r.CanSelect, insert: r.CanInsertRows, del: r.CanDelete}
	return got == want && !r.CanUpdate && !r.CanTruncate && (login != testlib.AppLogin || !r.CanInsertTxnAt)
}

// wallProblems lists the relations of the table's tree that are not behind the wall, when the table belongs to Organizations.
func wallProblems(t *testing.T, url, table string) []string {
	t.Helper()
	var out []string
	for _, r := range rightsOf(t, url, testlib.AppLogin, table) {
		if table != "cell_entries" && (!r.IsWalled || r.Policies != 1) {
			out = append(out, r.TableName+" is not behind the wall")
		}
	}
	return out
}

// A table that only grows is held so by the database: no login can change a row or empty the table, on the table or on any of its
// partitions, and only the erase login can remove rows, from the tables the list marks erased; the owner's attempts are made for
// real (it deletes from none of them), the rights of the others are read from the catalog. What the erase login can do with its
// rights is tried for real by the tests of the sweep.
func TestTheTablesThatOnlyGrowRefuseUpdateDeleteAndTruncateToEveryLoginOnEveryPartition(t *testing.T) {
	appURL := testlib.DatabaseURL(t)
	owner := testlib.OwnerAccessTo(t.Context(), t, appURL)
	for _, table := range growOnly() {
		rows := rightsOf(t, appURL, testlib.AppLogin, table)
		if len(rows) < 25 {
			t.Fatalf("%s: %d relations, want the table and two years of months", table, len(rows))
		}
		for _, problem := range append(rightsProblems(t, appURL, table), wallProblems(t, appURL, table)...) {
			t.Error(problem)
		}
		for _, r := range rows {
			for _, write := range []string{testlib.OwnerUpdateID, testlib.OwnerDeleteAll, testlib.OwnerTruncate} {
				if err := owner.Write(t.Context(), write, "", "kernel", r.TableName, ""); !testlib.RefusedByPolicy(err) {
					t.Errorf("the owner's %s on %s ended with: %s", write, r.TableName, testlib.Describe(err))
				}
			}
		}
	}
}

// A partition made by a later migration of the kernel gets the same grants: the kernel's setup runs after every one of its migrations.
// The migration is run as the owner inside a transaction that is rolled back, then the setup the runner adds after it, and the rights
// of every partition are read in the same transaction.
func TestAPartitionMadeLaterIsHeldTheSameWay(t *testing.T) {
	appURL := testlib.DatabaseURL(t)
	owner := testlib.OwnerAccessTo(t.Context(), t, appURL)
	text, err := futurePartition.ReadFile("testdata/future_partition.sql")
	if err != nil {
		t.Fatal(err)
	}
	grantsSQL, err := setup.Render(setup.Grants, testlib.Logins(), setup.Vars{Schema: pgxdata.KernelName})
	if err != nil {
		t.Fatal(err)
	}
	ledgerSQL, err := setup.Render(setup.Ledger, testlib.Logins(), setup.Vars{})
	if err != nil {
		t.Fatal(err)
	}
	err = owner.Try(t.Context(), func(ctx context.Context, tx pgxdata.DBTX) error {
		before, berr := relationsOf(ctx, tx, testlib.AppLogin)
		if berr != nil {
			return berr
		}
		for _, name := range []string{string(text), grantsSQL, ledgerSQL} {
			if _, xerr := tx.Exec(ctx, name, pgx.QueryExecModeSimpleProtocol); xerr != nil {
				return xerr
			}
		}
		for _, login := range []string{testlib.AppLogin, testlib.OwnerLogin, testlib.EraseLogin} {
			after, aerr := relationsOf(ctx, tx, login)
			if aerr != nil {
				return aerr
			}
			checkNewPartitions(t, login, before, after)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// relationsOf reads the rights of a login on every growing table and its partitions, by table name.
func relationsOf(ctx context.Context, tx pgxdata.DBTX, login string) (map[string]dbq.TableRightsRow, error) {
	out := map[string]dbq.TableRightsRow{}
	for _, table := range growOnly() {
		rows, err := dbq.New(tx).TableRights(ctx, dbq.TableRightsParams{SchemaName: "kernel", TableName: table, Login: login})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out[r.TableName] = r
		}
	}
	return out, nil
}

// checkNewPartitions holds each relation that was not there before to the rules each login's rights are held to on the tables that
// only grow (rightsAsTheyShouldBe), and to the wall for the tables of Organizations. Each of the three tables must have got one.
func checkNewPartitions(t *testing.T, login string, before, after map[string]dbq.TableRightsRow) {
	t.Helper()
	found := 0
	for name, r := range after {
		if _, old := before[name]; old {
			continue
		}
		found++
		if !rightsAsTheyShouldBe(login, r) {
			t.Errorf("%s on the new partition %s: %+v", login, name, r)
		}
		if !strings.HasPrefix(name, "cell_entries") && (!r.IsWalled || r.Policies != 1) {
			t.Errorf("%s is not behind the wall: %+v", name, r)
		}
	}
	if found != len(growOnly()) {
		t.Errorf("%s: %d new partitions, want one for each of %v", login, found, growOnly())
	}
}

// txn_at is the database's: the start of the writing transaction, which sealing will rely on. The application login cannot name it in
// an insert, on any table that only grows, and can insert a row that leaves it to the database.
func TestTheApplicationCannotSupplyTheTimeOfTheWritingTransaction(t *testing.T) {
	appURL := testlib.DatabaseURL(t)
	app := testlib.AppHandle(t, appURL)
	const (
		ledger  = "INSERT INTO kernel.record_entries (org_id, id, txn_at, happened_at, topic, outcome, actor_kind, via, target_topic, target_id, entry_sum) VALUES (gen_random_uuid(), gen_random_uuid(), '2027-03-01', now(), 'a.b', 'succeeded', 'system', 'job', 'x', gen_random_uuid(), sha256('x'))"
		private = "INSERT INTO kernel.record_private (org_id, id, txn_at, fields_sealed) VALUES (gen_random_uuid(), gen_random_uuid(), '2027-03-01', decode('010100000001' || repeat('00', 56), 'hex'))"
		trail   = "INSERT INTO kernel.cell_entries (id, txn_at, happened_at, cell, topic, actor_kind, entry_sum) VALUES (gen_random_uuid(), '2027-03-01', now(), 'c1', 'a.b', 'system', sha256('x'))"
		left    = "INSERT INTO kernel.cell_entries (id, happened_at, cell, topic, actor_kind, entry_sum) VALUES (gen_random_uuid(), now(), 'c1', 'a.b', 'system', sha256('x'))"
	)
	for name, stmt := range map[string]string{"the ledger": ledger, "the sealed side": private, "the installation's trail": trail} {
		_, err := app.Exec(t.Context(), stmt)
		if kind, _, ok := pgxdata.Violation(err); !ok || kind != pgxdata.PermissionDenied {
			t.Errorf("%s: an insert that names txn_at ended with: %s", name, testlib.Describe(err))
		}
	}
	if _, err := app.Exec(t.Context(), left); err != nil {
		t.Errorf("an insert that leaves txn_at to the database: %v", err)
	}
}

// The application login cannot delete an entry of an Organization's ledger, bound to that Organization, with its rows there: only the
// sweep of an Organization that is being deleted removes them, on the erase login.
func TestTheApplicationCannotDeleteTheLedgerOfAnOrganization(t *testing.T) {
	appURL := testlib.DatabaseURL(t)
	app := testlib.AppHandle(t, appURL)
	// One text, so the three run in one transaction on one connection: bound, an entry written, then the delete.
	const (
		bind   = "SELECT set_config('launchway.org', '0193b6a0-0000-7000-8000-000000000001', true);"
		insert = "INSERT INTO kernel.record_entries (org_id, id, happened_at, topic, outcome, actor_kind, via, target_topic, target_id, entry_sum) VALUES ('0193b6a0-0000-7000-8000-000000000001', gen_random_uuid(), now(), 'a.b', 'succeeded', 'system', 'job', 'x', gen_random_uuid(), sha256('x'));"
		remove = "DELETE FROM kernel.record_entries WHERE org_id = '0193b6a0-0000-7000-8000-000000000001';"
	)
	if _, err := app.Exec(t.Context(), bind+insert, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatalf("the entry to delete was not written: %s", testlib.Describe(err))
	}
	_, err := app.Exec(t.Context(), bind+insert+remove, pgx.QueryExecModeSimpleProtocol)
	if kind, _, ok := pgxdata.Violation(err); !ok || kind != pgxdata.PermissionDenied {
		t.Errorf("the application's delete of a ledger entry ended with: %s", testlib.Describe(err))
	}
}
