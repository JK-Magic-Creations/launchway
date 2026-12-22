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
	if len(p.Indexes) != 0 {
		t.Errorf("indexes %v", p.Indexes)
	}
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

func TestAPlanCountsItsJoins(t *testing.T) {
	doc := []byte(`[{"Plan":{"Node Type":"Hash Join","Plans":[{"Node Type":"Nested Loop","Plans":[{"Node Type":"Function Scan"},{"Node Type":"Function Scan"}]},{"Node Type":"Hash","Plans":[{"Node Type":"Merge Join"}]}]}}]`)
	if p := readPlan(t, doc); p.Joins != 3 {
		t.Errorf("%d joins, want 3", p.Joins)
	}
}

func TestAPlanNamesTheIndexesItReadsOnce(t *testing.T) {
	doc := []byte(`[{"Plan":{"Node Type":"Nested Loop","Actual Rows":1,"Actual Loops":1,"Plans":[{"Node Type":"Index Scan","Index Name":"a_idx","Relation Name":"a","Actual Rows":1,"Actual Loops":1},{"Node Type":"Index Only Scan","Index Name":"b_idx","Relation Name":"b","Actual Rows":1,"Actual Loops":3},{"Node Type":"Index Scan","Index Name":"a_idx","Relation Name":"a","Actual Rows":1,"Actual Loops":1}]}}]`)
	p := readPlan(t, doc)
	if len(p.Indexes) != 2 || p.Indexes[0] != "a_idx" || p.Indexes[1] != "b_idx" || len(p.SeqScans) != 0 {
		t.Errorf("got %+v", p)
	}
}
