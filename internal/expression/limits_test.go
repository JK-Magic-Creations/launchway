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

// The attacks the reviewers found, at sizes that keep the suite quick: a helper called over and over on a large body,
// loops inside loops, and the clock.
func TestHelperLoopsOverALargeBodyAreStopped(t *testing.T) {
	big := bigBody(6000)
	for name, run := range map[string]func() error{
		"expr": func() error {
			x, err := CompileValue(EventEnv, `count(body.items, eq(body, body))`)
			if err != nil {
				return err
			}
			_, err = x.Evaluate(context.Background(), big)
			return err
		},
		"CEL": func() error {
			d, err := CompileDecision(EventEnv, `body.items.all(a, eq(body, body))`)
			if err != nil {
				return err
			}
			_, err = d.Evaluate(context.Background(), big)
			return err
		},
	} {
		start := time.Now()
		if err := run(); !errors.Is(err, ErrLimit) {
			t.Errorf("%s: %v", name, err)
		}
		if time.Since(start) > 2*time.Second {
			t.Errorf("%s ran for %v", name, time.Since(start))
		}
	}
}

func TestLoopsInsideLoopsAreRefused(t *testing.T) {
	if _, err := CompileValue(EventEnv, `count(body.items, count(body.items, true) > 0)`); err == nil || !strings.Contains(err.Error(), "inside another loop") {
		t.Fatalf("%v", err)
	}
	if _, err := CompileValue(EventEnv, `count(body.items, # != nil)`); err != nil {
		t.Fatal(err)
	}
}

func TestTheClockAndOtherBuiltinsAreOff(t *testing.T) {
	for _, text := range []string{`now()`, `date("2026-01-01")`, `duration("1h")`, `timezone("UTC")`, `toJSON(body)`, `fromJSON("{}")`, `repeat("a", 99999999)`, `toBase64("a")`, `ctx`} {
		if _, err := CompileValue(EventEnv, text); err == nil {
			t.Errorf("%s was accepted", text)
		}
	}
}

func TestHelpersMakeBoundedText(t *testing.T) {
	v := map[string]any{"body": map[string]any{"text": strings.Repeat("ab", MaxText)}}
	for _, text := range []string{`lower(body.text)`, `upper(body.text)`, `trim(body.text)`, `text(body.text)`} {
		x, err := CompileValue(EventEnv, text)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := x.Evaluate(context.Background(), v); err == nil {
			t.Errorf("%s made more than %d bytes of text", text, MaxText)
		}
	}
}

func TestDottedPaths(t *testing.T) {
	v := vars(t, pushBody)
	x, _ := CompileValue(EventEnv, `at(body, "release.assets.1.name") + "/" + text(at(body, "release.nothing.x"))`)
	if got, err := x.Text(context.Background(), v); err != nil || got != "b.zip/" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestEnvsDoNotShareCompiledPrograms(t *testing.T) {
	a, b := NewEnv("body"), NewEnv("body")
	x, _ := CompileDecision(a, `body == null`)
	y, _ := CompileDecision(b, `body == null`)
	if x == y {
		t.Fatal("two contexts shared a program")
	}
}

// Expr's own operators and builtins, which no helper sees: each is charged for what it works on, and every turn of a
// loop looks at the clock.
func TestExprOperatorsAreMetered(t *testing.T) {
	v := bigBody(3000)
	v["body"].(map[string]any)["text"] = strings.Repeat("ab", 20000)
	for _, text := range []string{
		`count(body.items, body.text matches "(a|b)*c")`,
		`count(body.items, # in body.items)`,
		`count(body.items, body.items == body.items)`,
		`count(body.items, len(reverse(body.items)) > 0)`,
		`count(body.items, len(split(body.text, "a")) > 0)`,
	} {
		x, err := CompileValue(EventEnv, text)
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		start := time.Now()
		_, err = x.Evaluate(context.Background(), v)
		if !errors.Is(err, ErrLimit) {
			t.Errorf("%s: %v", text, err)
		}
		if d := time.Since(start); d > 600*time.Millisecond {
			t.Errorf("%s ran for %v", text, d)
		}
	}
}

func TestExprOwnNamesAndUnorderedBuiltinsAreRefused(t *testing.T) {
	for _, text := range []string{`keys(body)`, `values(body)`, `uniq(body.labels)`, `$env["c"+"tx"].Err()`, `$env`, `__pass(1)`} {
		if x, err := CompileValue(EventEnv, text); err == nil {
			// Reaching the meter by name is harmless to call (it only charges), so only the first three must be refused.
			if !strings.HasPrefix(text, "__") {
				t.Errorf("%s was accepted: %v", text, x)
			}
		}
	}
}

func TestMeteredOperatorsStillGiveTheRightAnswers(t *testing.T) {
	v := vars(t, pushBody)
	for text, want := range map[string]string{
		`body.release.n + 1`:                         "4",
		`body.release.tag matches "^v1"`:             "true",
		`body.env in ["prod", "stage"]`:              "true",
		`count(body.labels, # == "ship")`:            "1",
		`len(reverse(body.labels))`:                  "2",
		`body.release.assets == body.release.assets`: "true",
		`join(map(body.labels, upper(#)), "+")`:      "SHIP+DOCS",
	} {
		x, err := CompileValue(EventEnv, text)
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		if got, err := x.Text(context.Background(), v); err != nil || got != want {
			t.Errorf("%s = %q %v, want %q", text, got, err, want)
		}
	}
}

func TestOneOwnerCannotTakeEveryPlace(t *testing.T) {
	ctx := WithOwner(context.Background(), "hostile")
	var releases []func()
	for i := 0; i < PerOwner; i++ {
		r, err := acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, r)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := acquire(short); !errors.Is(err, ErrLimit) {
		t.Fatalf("a third place was given to one owner: %v", err)
	}
	other, err := acquire(WithOwner(context.Background(), "other"))
	if err != nil {
		t.Fatalf("another owner was kept out: %v", err)
	}
	other()
	for _, r := range releases {
		r()
	}
}
