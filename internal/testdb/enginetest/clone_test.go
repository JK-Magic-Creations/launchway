package enginetest

import (
	"database/sql"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

func TestMain(m *testing.M) {
	done := Use()
	code := m.Run()
	done()
	os.Exit(code)
}

// TestACloneOfTheEngineTemplateHoldsTheSchemaAndCostsLittle makes databases from the template that holds the engine's real
// schema and logs how long each takes (the cost of a test's database in template mode). The limit is generous, as the
// machines differ; the figure to read is in the log (go test -v).
func TestACloneOfTheEngineTemplateHoldsTheSchemaAndCostsLittle(t *testing.T) {
	if !testdb.Template() {
		t.Skip("template mode: set " + testdb.ModeVar + "=template and " + testdb.EnvVar)
	}
	testdb.New(t) // the template is made once, on the first
	var took []time.Duration
	for i := 0; i < 20; i++ {
		start := time.Now()
		addr := testdb.New(t)
		took = append(took, time.Since(start))
		if !testdb.Pristine(addr) {
			t.Fatal("a clone nothing has written to is not pristine")
		}
	}
	sort.Slice(took, func(i, j int) bool { return took[i] < took[j] })
	t.Logf("20 clones: median %v, slowest %v", took[len(took)/2], took[len(took)-1])
	if took[len(took)/2] > time.Second {
		t.Errorf("a clone takes %v at the median", took[len(took)/2])
	}
}

// wallTablesInTheTemplate is how many tables of the migrated template have row-level security on. It is 0 today and the test
// pins it, so that the state of the wall in template mode cannot drift unseen: the migrations open the database for one
// Organization, and row-level security is only switched on when an engine opens it for several (store.ContractKeys, EnsureRLS),
// work that needs the owner. So in template mode the tests that run as lw_app are not yet bound by the wall, and the
// tests that open for several Organizations do it as lw_owner. This number must go UP as the wall lands (the migrations
// switch it on for every table of an Organization); when it does, raise it here, in the same change, and the docs with it
// (docs/development/quality-gates.md, "Databases in tests").
const wallTablesInTheTemplate = 0

func TestTheTemplateHasRowLevelSecurityOnTheTablesTheWallHasSoFar(t *testing.T) {
	if !testdb.Template() {
		t.Skip("template mode: set " + testdb.ModeVar + "=template and " + testdb.EnvVar)
	}
	db, err := sql.Open("pgx", testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var on, all int
	if err := db.QueryRow(`SELECT count(*) FILTER (WHERE relrowsecurity), count(*) FROM pg_class
		WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'p')`).Scan(&on, &all); err != nil {
		t.Fatal(err)
	}
	if all < 100 {
		t.Fatalf("the template holds %d tables: it is not the engine's schema", all)
	}
	if on != wallTablesInTheTemplate {
		t.Errorf("%d of %d tables of the template have row-level security, the test records %d: update the number and the docs together", on, all, wallTablesInTheTemplate)
	}
	t.Logf("row-level security on %d of %d tables", on, all)
}
