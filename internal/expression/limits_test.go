package expression

import (
	"context"
	"errors"
	"math/rand"
	"strings"
	"testing"
	"time"
)

func bigBody(items int) map[string]any {
	list := make([]any, items)
	for i := range list {
		list[i] = map[string]any{"name": strings.Repeat("x", 100), "n": float64(i)}
	}
	return map[string]any{"body": map[string]any{"items": list, "text": strings.Repeat("ab", 100000)}}
}

func TestACostlyDecisionIsStopped(t *testing.T) {
	d, err := CompileDecision(EventEnv, `body.items.all(a, body.items.all(b, body.items.all(c, a.n + b.n + c.n >= 0)))`)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = d.Evaluate(context.Background(), bigBody(3000))
	if !errors.Is(err, ErrLimit) {
		t.Fatalf("%v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("it ran for %v", time.Since(start))
	}
}

func TestACostlyValueIsStopped(t *testing.T) {
	for _, text := range []string{
		`len(map(1..100000000, # * 2))`,
		`join(map(1..50000, "abcdefghij"), ",")`,
		`len(filter(1..1000000, # > 0))`,
	} {
		x, err := CompileValue(EventEnv, text)
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		start := time.Now()
		_, err = x.Evaluate(context.Background(), bigBody(10))
		if err == nil {
			t.Errorf("%s: no limit was reached", text)
		}
		if time.Since(start) > 2*time.Second {
			t.Errorf("%s ran for %v", text, time.Since(start))
		}
	}
}

func TestHostileBodiesStayWithinLimits(t *testing.T) {
	deep := any("leaf")
	for i := 0; i < 3000; i++ {
		deep = map[string]any{"a": deep}
	}
	bodies := []map[string]any{
		{"body": deep},
		bigBody(4000),
		{"body": strings.Repeat("z", 1<<20)},
		{"body": []any{}, "headers": nil},
		{"body": map[string]any{"a": []any{nil, nil, map[string]any{}}}},
	}
	rng := rand.New(rand.NewSource(7))
	paths := []string{`body.a`, `body.items`, `at(body, ["a", "a", "a"])`, `body.text`, `body`, `headers`, `at(body, ["items", 5, "name"])`}
	wrap := []string{`lower(%s)`, `text(%s)`, `len(%s)`, `eq(%s, %s)`, `includes(%s, "x")`, `join(%s, ",")`, `begins(%s, %s)`, `glob(%s, "a*")`, `default(%s, %s)`}
	for n := 0; n < 150; n++ {
		p := func() string { return paths[rng.Intn(len(paths))] }
		w := wrap[rng.Intn(len(wrap))]
		text := strings.Replace(strings.Replace(w, "%s", p(), 1), "%s", p(), 1)
		start := time.Now()
		if d, err := CompileDecision(EventEnv, "eq("+text+", "+text+")"); err == nil {
			for _, b := range bodies {
				_, _ = d.Evaluate(context.Background(), b)
			}
		}
		if x, err := CompileValue(EventEnv, text); err == nil {
			for _, b := range bodies {
				_, _ = x.Text(context.Background(), b)
			}
		}
		if time.Since(start) > 3*time.Second {
			t.Fatalf("%s ran for %v", text, time.Since(start))
		}
	}
}

func FuzzEvaluationIsBounded(f *testing.F) {
	for _, s := range []string{`body.a`, `eq(at(body, ["a"]), 1)`, `body.a.all(x, x > 1)`, `len(map(1..9999999, #))`, `join(body.a, ",")`} {
		f.Add(s, `{"a":[1,2,3]}`)
	}
	f.Fuzz(func(t *testing.T, text, body string) {
		b, err := ParseBody([]byte(body))
		if err != nil {
			return
		}
		vars := map[string]any{"body": b}
		start := time.Now()
		if d, err := CompileDecision(EventEnv, text); err == nil {
			_, _ = d.Evaluate(context.Background(), vars)
		}
		if x, err := CompileValue(EventEnv, text); err == nil {
			_, _ = x.Evaluate(context.Background(), vars)
		}
		if time.Since(start) > 3*time.Second {
			t.Fatalf("%q took %v", text, time.Since(start))
		}
	})
}
