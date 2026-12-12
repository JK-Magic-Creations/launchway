package expression

import (
	"context"
	"testing"
)

// typicalCondition is what a step condition usually looks like: a comparison of text, a number, and a test on a list.
const typicalCondition = "branch.startsWith('release/') && count >= 2 && tags.exists(t, t == 'a')"

// The budgets are in allocations, not time, so that a loaded machine cannot make them fail. They are
// about twice what is measured on the day they were set; a change that goes past them is a real cost.
// Check (parse, type-check, cost estimate, program) and a run of the typical condition:
const (
	checkAllocBudget = 3200
	evalAllocBudget  = 200
)

func BenchmarkCheck(b *testing.B) {
	s := newSurface(b, ResultBool, Limits{})
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, ps := Check(s, typicalCondition); len(ps) > 0 {
			b.Fatal(ps)
		}
	}
}

func BenchmarkEval(b *testing.B) {
	s := newSurface(b, ResultBool, Limits{})
	c := mustCheck(b, s, typicalCondition)
	values := testValues()
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := c.Eval(ctx, values); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTemplate(b *testing.B) {
	s := newSurface(b, ResultString, Limits{})
	tmpl, ps := Template(s, "release ${{ branch }} attempt ${{ build.attempt }} of ${{ count }}")
	if len(ps) > 0 {
		b.Fatal(ps)
	}
	values := testValues()
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := tmpl.Eval(ctx, values); err != nil {
			b.Fatal(err)
		}
	}
}

func TestAllocationBudgets(t *testing.T) {
	s := newSurface(t, ResultBool, Limits{})
	c := mustCheck(t, s, typicalCondition)
	values := testValues()
	ctx := context.Background()
	check := testing.AllocsPerRun(20, func() {
		if _, ps := Check(s, typicalCondition); len(ps) > 0 {
			t.Fatal(ps)
		}
	})
	eval := testing.AllocsPerRun(200, func() {
		if _, err := c.Eval(ctx, values); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("allocations per run: Check %.0f (budget %d), Eval %.0f (budget %d)", check, checkAllocBudget, eval, evalAllocBudget)
	if check > checkAllocBudget {
		t.Errorf("Check of a typical condition made %.0f allocations, the budget is %d", check, checkAllocBudget)
	}
	if eval > evalAllocBudget {
		t.Errorf("Eval of a typical condition made %.0f allocations, the budget is %d", eval, evalAllocBudget)
	}
}
