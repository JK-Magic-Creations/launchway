package testlib

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// A database an earlier build left has the migrations up to the one named and no later one, takes rows put there for an
// Organization, and is brought to this build with those rows kept.
func TestADatabaseOfAnEarlierBuildIsSeededAndUpgraded(t *testing.T) {
	url := DatabaseURLAt(t, map[string]int32{data.KernelName: 116})
	conn, err := pgx.Connect(t.Context(), OwnerURL(t, url))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := conn.Close(t.Context()); cerr != nil {
			t.Error(cerr)
		}
	}()
	has := func(table string) (there bool) {
		t.Helper()
		if err := conn.QueryRow(t.Context(), scriptText(t, "testdata/upgrade_has_table.sql"), table).Scan(&there); err != nil {
			t.Fatal(err)
		}
		return there
	}
	if !has("kernel.organizations") || has("kernel.variables") {
		t.Fatal("the database stopped at migration 116 should have the Organizations and not yet the variables")
	}
	org := uuid.New()
	Seed(t, url, org, scriptText(t, "testdata/upgrade_seed.sql"))
	Upgrade(t, url)
	if !has("kernel.variables") {
		t.Error("the upgrade did not add what the later migration makes")
	}
	var slug string
	if err := conn.QueryRow(t.Context(), scriptText(t, "testdata/upgrade_seeded.sql"), org).Scan(&slug); err != nil || slug != "seeded" {
		t.Errorf("the seeded Organization: %q, %v", slug, err)
	}
}

// The rows asked for are written for Organizations of their own, and the wall holds the tables' owner again afterwards.
func TestTheQuotaTablesAreFilledAndTheWallPutBack(t *testing.T) {
	url := DatabaseURL(t)
	FillQuotaTables(t, url, 5, 3)
	admin := databaseURL(NeedPostgres(t), databaseName(t, url))
	conn, err := pgx.Connect(t.Context(), admin)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := conn.Close(t.Context()); cerr != nil {
			t.Error(cerr)
		}
	}()
	var slices, totals, placements, held int
	if err := conn.QueryRow(t.Context(), scriptText(t, "testdata/fill_counts.sql")).Scan(&slices, &totals, &placements, &held); err != nil {
		t.Fatal(err)
	}
	if slices != 15 || totals != 5 || placements != 5 || held != 3 {
		t.Errorf("%d slices, %d totals, %d placements, %d tables that hold their owner; want 15, 5, 5 and 3", slices, totals, placements, held)
	}
}

// databaseName is the name of the database of an address.
func databaseName(t *testing.T, address string) string {
	t.Helper()
	cfg, err := pgx.ParseConfig(address)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Database
}
