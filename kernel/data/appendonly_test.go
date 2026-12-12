package data_test

import (
	"context"
	"embed"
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

// A table that only grows is held so by the database: neither login can change or remove a row, or empty the table, on the table or on
// any of its partitions; the owner's attempts are made for real, the application's are read from the catalogue (it has no way to run
// a statement of its own in a test of the data layer).
func TestTheTablesThatOnlyGrowRefuseUpdateDeleteAndTruncateToEveryLoginOnEveryPartition(t *testing.T) {
	appURL := testlib.DatabaseURL(t)
	owner := testlib.OwnerAccessTo(t.Context(), t, appURL)
	for _, table := range growOnly {
		rows := rightsOf(t, appURL, testlib.AppLogin, table)
		if len(rows) < 25 {
			t.Fatalf("%s: %d relations, want the table and two years of months", table, len(rows))
		}
		for _, r := range rows {
			if !r.CanSelect || !r.CanInsert || r.CanUpdate || r.CanDelete || r.CanTruncate {
				t.Errorf("the application on %s: %+v", r.TableName, r)
			}
			if !strings.HasPrefix(r.TableName, "cell_entries") && (!r.IsWalled || r.Policies != 1) {
				t.Errorf("%s is not behind the wall: %+v", r.TableName, r)
			}
			for _, write := range []string{testlib.OwnerUpdateID, testlib.OwnerDeleteAll, testlib.OwnerTruncate} {
				if err := owner.Write(t.Context(), write, "", "kernel", r.TableName, ""); !testlib.RefusedByPolicy(err) {
					t.Errorf("the owner's %s on %s ended with: %s", write, r.TableName, testlib.Describe(err))
				}
			}
		}
		for _, r := range rightsOf(t, appURL, testlib.OwnerLogin, table) {
			if r.CanUpdate || r.CanDelete || r.CanTruncate {
				t.Errorf("the owner on %s: %+v", r.TableName, r)
			}
		}
		for _, r := range rightsOf(t, appURL, testlib.ReadLogin, table) {
			if !r.CanSelect || r.CanInsert || r.CanUpdate || r.CanDelete || r.CanTruncate {
				t.Errorf("the read login on %s: %+v", r.TableName, r)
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
		before := map[string]bool{}
		for _, table := range growOnly {
			rows, rerr := dbq.New(tx).TableRights(ctx, dbq.TableRightsParams{SchemaName: "kernel", TableName: table, Login: testlib.AppLogin})
			if rerr != nil {
				return rerr
			}
			for _, r := range rows {
				before[r.TableName] = true
			}
		}
		for _, name := range []string{string(text), grantsSQL, ledgerSQL} {
			if _, xerr := tx.Exec(ctx, name, pgx.QueryExecModeSimpleProtocol); xerr != nil {
				return xerr
			}
		}
		for _, table := range growOnly {
			found := false
			for _, login := range []string{testlib.AppLogin, testlib.OwnerLogin} {
				rows, rerr := dbq.New(tx).TableRights(ctx, dbq.TableRightsParams{SchemaName: "kernel", TableName: table, Login: login})
				if rerr != nil {
					return rerr
				}
				for _, r := range rows {
					if before[r.TableName] {
						continue
					}
					found = true
					if r.CanUpdate || r.CanDelete || r.CanTruncate || (login == testlib.AppLogin && !(r.CanSelect && r.CanInsert)) {
						t.Errorf("%s on the new partition %s: %+v", login, r.TableName, r)
					}
					if table != "cell_entries" && (!r.IsWalled || r.Policies != 1) {
						t.Errorf("%s is not behind the wall: %+v", r.TableName, r)
					}
				}
			}
			if !found {
				t.Errorf("the new partition of %s is not in its tree", table)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
