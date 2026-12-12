package expression

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// TestAPayloadMayHoldALongTextAndManyEntries: how many entries a list or map may have and how long a text may be are
// declared apart, so a payload of two thousand paths that holds a text of 6 KB is accepted at the defaults, and each
// limit is still held by its own declaration.
func TestAPayloadMayHoldALongTextAndManyEntries(t *testing.T) {
	paths := make([]any, 2000)
	for i := range paths {
		paths[i] = fmt.Sprintf("src/pkg%d/file.go", i)
	}
	payload := map[string]any{"title": strings.Repeat("t", 6<<10), "paths": paths}
	for name, v := range map[string]struct {
		decl Var
		ok   bool
	}{
		"both at the defaults, entries declared": {Var{Name: "p", Type: AnyType(), MaxEntries: 2000}, true},
		"entries at the default of a thousand":   {Var{Name: "p", Type: AnyType()}, false},
		"text declared shorter than the title":   {Var{Name: "p", Type: AnyType(), MaxEntries: 2000, MaxText: 4096}, false},
		"text declared as long as the title":     {Var{Name: "p", Type: AnyType(), MaxEntries: 2000, MaxText: 6 << 10}, true},
	} {
		s, err := NewSurface("payload", "", ResultAny, []Var{v.decl}, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		c := mustCheck(t, s, "p.paths.size()")
		_, err = c.Eval(context.Background(), map[string]any{"p": payload})
		if (err == nil) != v.ok {
			t.Errorf("%s: err = %v, want ok = %v", name, err, v.ok)
		}
	}
	if _, err := NewSurface("big", "", ResultAny, []Var{{Name: "p", Type: AnyType(), MaxEntries: MaxLimits().VarSize + 1}}, Limits{}); err == nil {
		t.Error("more entries than any surface may have were accepted")
	}
}

// TestAGlobOverFiveThousandPathsFitsTheDefaultBudget: anyMatch, allMatch and countMatch over 5,000 paths are checked and
// run well inside the default limits, charged by the bytes they scan.
func TestAGlobOverFiveThousandPathsFitsTheDefaultBudget(t *testing.T) {
	s, err := NewSurface("paths", "", ResultAny, []Var{{Name: "paths", Type: ListOf(StringType()), MaxEntries: 5000, MaxText: 120}}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	values := make([]any, 5000)
	for i := range values {
		values[i] = fmt.Sprintf("services/api/internal/handlers/v%d/handler_%d.go", i%7, i)
	}
	for _, text := range []string{"paths.anyMatch('**/handlers/**/*.go')", "paths.allMatch('services/**/*.go')", "paths.countMatch('**/v3/*.go')"} {
		c, ps := Check(s, text)
		if len(ps) > 0 {
			t.Errorf("%s: %v", text, ps)
			continue
		}
		_, u, err := c.EvalMeasured(context.Background(), map[string]any{"paths": values})
		if err != nil || u.Steps > DefaultRunCost/2 || c.Estimate() > DefaultCheckCost {
			t.Errorf("%s: err = %v, %d steps, estimate %d", text, err, u.Steps, c.Estimate())
		}
	}
}
