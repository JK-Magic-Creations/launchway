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

// growOnly are the tables that only grow: the application and the owner may add rows and read them and nothing else.
var growOnly = []string{"record_entries", "record_private", "cell_entries"}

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
// application and the owner may select and insert and nothing else, and the read login may select only.
func rightsProblems(t *testing.T, url, table string) []string {
	t.Helper()
	var out []string
	for _, login := range []string{testlib.AppLogin, testlib.OwnerLogin, testlib.ReadLogin} {
		for _, r := range rightsOf(t, url, login, table) {
			may := r.CanInsert
			if login == testlib.ReadLogin {
				may = !r.CanInsert
			}
			if !r.CanSelect || !may || r.CanUpdate || r.CanDelete || r.CanTruncate {
				out = append(out, login+" on "+r.TableName+": "+fmt.Sprintf("%+v", r))
			}
		}
	}
	return out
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

// A table that only grows is held so by the database: neither login can change or remove a row, or empty the table, on the table or on
// any of its partitions; the owner's attempts are made for real, the rights of the others are read from the catalog (they have no
// way to run a statement of their own in a test of the data layer).
func TestTheTablesThatOnlyGrowRefuseUpdateDeleteAndTruncateToEveryLoginOnEveryPartition(t *testing.T) {
	appURL := testlib.DatabaseURL(t)
	owner := testlib.OwnerAccessTo(t.Context(), t, appURL)
	for _, table := range growOnly {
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
		for _, login := range []string{testlib.AppLogin, testlib.OwnerLogin} {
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
	for _, table := range growOnly {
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

// checkNewPartitions holds each relation that was not there before to the rules: no update, delete or truncate, select and insert for
// the application, and the wall for the tables of Organizations. Each of the three tables must have got one.
func checkNewPartitions(t *testing.T, login string, before, after map[string]dbq.TableRightsRow) {
	t.Helper()
	found := 0
	for name, r := range after {
		if _, old := before[name]; old {
			continue
		}
		found++
		wantSelectInsert := login != testlib.AppLogin || (r.CanSelect && r.CanInsert)
		if r.CanUpdate || r.CanDelete || r.CanTruncate || !wantSelectInsert {
			t.Errorf("%s on the new partition %s: %+v", login, name, r)
		}
		if !strings.HasPrefix(name, "cell_entries") && (!r.IsWalled || r.Policies != 1) {
			t.Errorf("%s is not behind the wall: %+v", name, r)
		}
	}
	if found != len(growOnly) {
		t.Errorf("%s: %d new partitions, want one for each of %v", login, found, growOnly)
	}
}
