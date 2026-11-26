package expression

import (
	"context"
	"testing"
)

// The task of docs/reference/expressions.md, written as the page writes it.
func TestTheDocumentedTaskWorks(t *testing.T) {
	v := vars(t, `{"release":{"tag":"v1.4.0","draft":false},"env":null}`)
	d, err := CompileDecision(EventEnv, `begins(at(body, ["release", "tag"]), "v1.") && at(body, ["release", "draft"]) == false`)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := d.Evaluate(context.Background(), v); err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	x, err := CompileValue(EventEnv, `at(body, ["release", "tag"]) + "@" + default(at(body, ["env"]), "dev")`)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := x.Text(context.Background(), v); err != nil || got != "v1.4.0@dev" {
		t.Fatalf("%q %v", got, err)
	}
	// What the page says of a missing field in each language's own syntax.
	if d, err := CompileDecision(EventEnv, `body.release.tag == "x"`); err == nil {
		if _, err := d.Evaluate(context.Background(), vars(t, `{}`)); err == nil {
			t.Error("CEL's own access to a missing field did not fail")
		}
	}
	if x, err := CompileValue(EventEnv, `body.release.tag`); err == nil {
		got, err := x.Evaluate(context.Background(), vars(t, `{}`))
		t.Logf("expr's own access to a missing field: %v %v", got, err)
	}
}
