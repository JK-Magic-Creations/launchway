package enginetest

import (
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
