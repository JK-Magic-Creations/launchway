package expression

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func vars(t testing.TB, body string) map[string]any {
	t.Helper()
	v, err := ParseBody([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"body": v, "headers": map[string]any{"X-Event": "push"}, "source": "s"}
}

const pushBody = `{"ref":"refs/heads/main","action":"released","release":{"tag":"v1.4.0","draft":false,"n":3,"assets":[{"name":"a.zip"},{"name":"b.zip"}]},"labels":["ship","docs"],"env":"prod"}`

func TestDecisionInCEL(t *testing.T) {
	v := vars(t, pushBody)
	for text, want := range map[string]bool{
		`eq(at(body, ["action"]), "released")`:                                      true,
		`at(body, ["release", "tag"]).startsWith("v1.")`:                            true,
		`begins(at(body, ["release", "tag"]), "v1.")`:                               true,
		`body.release.n >= 3 && !body.release.draft`:                                true,
		`body.?missing.?deeper.orValue(null) == null`:                               true,
		`at(body, ["missing", "deeper"]) == null`:                                   true,
		`oneOf(at(body, ["env"]), ["prod", "stage"])`:                               true,
		`includes(at(body, ["labels"]), "ship")`:                                    true,
		`glob(at(body, ["release", "tag"]), "v2.*")`:                                false,
		`lower(headers["X-Event"]) == "push"`:                                       true,
		`has(body.release.tag) && !has(body.release.nothing)`:                       true,
		`eq(at(body, ["release", "assets", 1, "name"]), "b.zip")`:                   true,
		`gt(at(body, ["release", "n"]), 2) && lt(at(body, ["release", "n"]), "10")`: true,
	} {
		d, err := CompileDecision(EventEnv, text)
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		got, err := d.Evaluate(context.Background(), v)
		if err != nil || got != want {
			t.Errorf("%s = %v, %v; want %v", text, got, err, want)
		}
	}
}

func TestValueInExpr(t *testing.T) {
	v := vars(t, pushBody)
	for text, want := range map[string]string{
		`at(body, ["release", "tag"])`:                       "v1.4.0",
		`body.release.tag + "-" + upper(body.env)`:           "v1.4.0-PROD",
		`join(body.labels, ",")`:                             "ship,docs",
		`default(at(body, ["nothing"]), "dev")`:              "dev",
		`body?.nothing?.deeper ?? "x"`:                       "x",
		`len(body.release.assets)`:                           "2",
		`at(body, ["nothing"])`:                              "",
		`body.release.assets`:                                `[{"name":"a.zip"},{"name":"b.zip"}]`,
		`text(body.release.n)`:                               "3",
		`body.release.n * 2`:                                 "6",
		`eq(at(body, ["release", "n"]), "3") ? "yes" : "no"`: "yes",
	} {
		x, err := CompileValue(EventEnv, text)
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		got, err := x.Text(context.Background(), v)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", text, got, err, want)
		}
	}
}

func TestFilterMustAnswerYesOrNo(t *testing.T) {
	if _, err := CompileDecision(EventEnv, `"text"`); err == nil || !strings.Contains(err.Error(), "true or false") {
		t.Fatalf("%v", err)
	}
	d, err := CompileDecision(EventEnv, `at(body, ["action"])`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Evaluate(context.Background(), vars(t, pushBody)); err == nil || !strings.Contains(err.Error(), "not true or false") {
		t.Fatalf("%v", err)
	}
	if _, err := CompileDecision(EventEnv, `nosuch.a == 1`); err == nil {
		t.Fatal("an unknown name was accepted")
	}
	if _, err := CompileValue(EventEnv, `nosuch.a`); err == nil {
		t.Fatal("an unknown name was accepted")
	}
}

func TestMissingNamesAreNull(t *testing.T) {
	d, _ := CompileDecision(ResultEnv, `at(launch, ["verdict"]) == null`)
	if ok, err := d.Evaluate(context.Background(), map[string]any{"run": map[string]any{}}); err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
}

func TestCompiledOnceAndBounded(t *testing.T) {
	a, _ := CompileDecision(EventEnv, `eq(at(body, ["a"]), 1)`)
	b, _ := CompileDecision(EventEnv, `eq(at(body, ["a"]), 1)`)
	if a != b {
		t.Fatal("the same text was compiled twice")
	}
	for i := 0; i < CacheSize+50; i++ {
		if _, err := CompileValue(EventEnv, `body.n + `+jsonInt(i)); err != nil {
			t.Fatal(err)
		}
	}
	if CacheLen() > CacheSize {
		t.Fatalf("the cache holds %d", CacheLen())
	}
}

func jsonInt(i int) string { b, _ := json.Marshal(i); return string(b) }

func TestTextLimits(t *testing.T) {
	long := strings.Repeat("a", MaxLength+1)
	if _, err := CompileDecision(EventEnv, long); err == nil {
		t.Fatal("a long CEL text was accepted")
	}
	if _, err := CompileValue(EventEnv, long); err == nil {
		t.Fatal("a long expr text was accepted")
	}
	if _, err := CompileDecision(EventEnv, " "); err == nil {
		t.Fatal("an empty text was accepted")
	}
	deep := strings.Repeat("(", 60) + "true" + strings.Repeat(")", 60)
	if _, err := CompileDecision(EventEnv, deep); err == nil {
		t.Fatal("a deeply nested text was accepted")
	}
}
