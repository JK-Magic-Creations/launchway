package testlib

import "testing"

func TestAGeneratedQueryIsFoundByItsConstantAndPlannedWithAGenericPlan(t *testing.T) {
	text := GeneratedQuery(t, "internal/testlib/fixture/fixturedb", "countVisibleWidgets")
	if text == "" {
		t.Fatal("the query has no text")
	}
	url := DatabaseURL(t)
	Analyze(t, url, "kernel.schema_migrations")
	plan := ExplainGeneric(t, url, "kernel/data/internal/dbq", "invalidIndexes", "'kernel'")
	if plan.Returned < 0 || plan.Discarded < 0 {
		t.Errorf("a plan with negative counts: %+v", plan)
	}
}

func TestAPlanNamesTheTablesReadFromBeginningToEnd(t *testing.T) {
	doc := []byte(`[{"Plan":{"Node Type":"Limit","Actual Rows":2,"Actual Loops":1,"Plans":[{"Node Type":"Seq Scan","Relation Name":"things","Actual Rows":2,"Actual Loops":1,"Rows Removed by Filter":40}]}}]`)
	p := readPlan(t, doc)
	if len(p.SeqScans) != 1 || p.SeqScans[0] != "things" || p.Returned != 2 || p.Discarded != 40 {
		t.Errorf("got %+v", p)
	}
}

func TestAnalyzeQuotesTheTableNameAndTakesNoStatement(t *testing.T) {
	url := DatabaseURL(t)
	for _, name := range []string{"kernel.schema_migrations; DROP TABLE kernel.schema_migrations", "a.b.c", "kernel.", `kernel."x`} {
		r := &recorder{TB: t}
		if !catch(func() { Analyze(r, url, name) }) || r.failed == "" {
			t.Errorf("%q was accepted", name)
		}
	}
	Analyze(t, url, "kernel.schema_migrations")
}

func TestExplainGenericTakesAQueryByNameOnly(t *testing.T) {
	r := &recorder{TB: t}
	if !catch(func() { ExplainGeneric(r, DatabaseURL(t), "kernel/data/internal/dbq", "SELECT 1") }) || r.failed == "" {
		t.Fatal("text that is not the name of a generated query was run")
	}
}
