package openfeature

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/toggles"
)

const vectorsFile = "../../sdk/vectors/evaluation.json"

type vectorCase struct {
	Name    string          `json:"name"`
	Ruleset toggles.Ruleset `json:"ruleset"`
	Toggle  string          `json:"toggle"`
	Context toggles.Context `json:"context"`
	Expect  toggles.Result  `json:"expect"`
}

func vectors(t *testing.T) []vectorCase {
	t.Helper()
	b, err := os.ReadFile(vectorsFile)
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []vectorCase `json:"cases"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f.Cases
}

func ruleset(flags ...toggles.Flag) *toggles.Ruleset {
	rs := &toggles.Ruleset{Schema: 1, Environment: "production", Toggles: map[string]toggles.Flag{}}
	for _, f := range flags {
		rs.Toggles[f.Key] = f
	}
	return rs
}

func on(key string, t toggles.ValueType, off, v any, rules ...toggles.Rule) toggles.Flag {
	return toggles.Flag{Key: key, Type: t, Salt: key, State: toggles.State{On: true, OffValue: off, Rules: rules, Fallthrough: toggles.Serve{Value: v}}}
}

// The examples of the OFREP specification, in the shape its OpenAPI document
// gives them: a success has key, value, reason, variant and metadata; a
// failure has key, errorCode and errorDetails.
func TestOFREPSingleEvaluationExamples(t *testing.T) {
	rs := ruleset(
		on("my-flag", toggles.Boolean, false, true),
		on("checkout", toggles.String, "old", "old", toggles.Rule{ID: "beta", Clauses: []toggles.Clause{{Attribute: "email", Op: toggles.OpSuffix, Values: []any{"@example.com"}}}, Serve: toggles.Serve{Value: "new"}}),
		toggles.Flag{Key: "off", Type: toggles.Boolean, Salt: "off", State: toggles.State{OffValue: false, Fallthrough: toggles.Serve{Value: true}}},
		toggles.Flag{Key: "split", Type: toggles.String, Salt: "split", State: toggles.State{On: true, OffValue: "a", Fallthrough: toggles.Serve{Rollout: &toggles.Rollout{Buckets: []toggles.Share{{Value: "a", Weight: 5000}, {Value: "b", Weight: 5000}}}}}},
	)
	cases := []struct {
		name string
		key  string
		ctx  map[string]any
		want Evaluation
	}{
		{"a static flag", "my-flag", map[string]any{"targetingKey": "u1"}, Evaluation{Key: "my-flag", Value: true, Reason: ReasonStatic, Variant: "true"}},
		{"a targeting match", "checkout", map[string]any{"targetingKey": "u1", "email": "a@example.com"}, Evaluation{Key: "checkout", Value: "new", Reason: ReasonTargetingMatch, Variant: "new"}},
		{"the default after rules", "checkout", map[string]any{"targetingKey": "u1", "email": "a@other.org"}, Evaluation{Key: "checkout", Value: "old", Reason: ReasonDefault, Variant: "old"}},
		{"a disabled flag", "off", map[string]any{}, Evaluation{Key: "off", Value: false, Reason: ReasonDisabled, Variant: "false"}},
		{"a flag that does not exist", "nope", map[string]any{}, Evaluation{Key: "nope", ErrorCode: ErrFlagNotFound, ErrorDetails: "there is no flag nope here"}},
		{"a split with no targeting key", "split", map[string]any{}, Evaluation{Key: "split", ErrorCode: ErrTargetingKeyNeeded, ErrorDetails: "this flag splits by targetingKey: the context needs it (targetingKey)"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, err := Context(c.ctx)
			if err != nil {
				t.Fatal(err)
			}
			got := Evaluate(rs, c.key, ctx, nil)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v\nwant %+v", got, c.want)
			}
		})
	}
	// A split gives the same answer to the same targeting key and reason SPLIT.
	ctx, _ := Context(map[string]any{"targetingKey": "user-1"})
	a, b := Evaluate(rs, "split", ctx, nil), Evaluate(rs, "split", ctx, nil)
	if a.Reason != ReasonSplit || !reflect.DeepEqual(a, b) {
		t.Fatalf("split: %+v %+v", a, b)
	}
	if _, err := Context(map[string]any{"targetingKey": 5}); err == nil {
		t.Fatal("a targetingKey that is not a string was accepted")
	}
}

func TestOFREPJSONShapes(t *testing.T) {
	rs := ruleset(on("my-flag", toggles.Boolean, false, true))
	ok, _ := json.Marshal(Evaluate(rs, "my-flag", toggles.Context{}, nil))
	if string(ok) != `{"key":"my-flag","value":true,"reason":"STATIC","variant":"true"}` {
		t.Fatalf("success body: %s", ok)
	}
	bad, _ := json.Marshal(Evaluate(rs, "x", toggles.Context{}, nil))
	if string(bad) != `{"key":"x","errorCode":"FLAG_NOT_FOUND","errorDetails":"there is no flag x here"}` {
		t.Fatalf("error body: %s", bad)
	}
	// A false value is still a value: it must be in the body.
	f, _ := json.Marshal(Evaluate(ruleset(on("f", toggles.Boolean, false, false)), "f", toggles.Context{}, nil))
	if !strings.Contains(string(f), `"value":false`) {
		t.Fatalf("a false value was left out: %s", f)
	}
}

func TestOFREPBulkAndCaching(t *testing.T) {
	hidden := on("secret-rule", toggles.Boolean, false, true)
	shown := on("shown", toggles.Boolean, false, true)
	shown.ClientVisible = true
	rs := ruleset(hidden, shown)
	visible := func(f toggles.Flag) bool { return f.ClientVisible }
	all, etag1 := EvaluateAll(rs, toggles.Context{}, nil)
	if len(all.Flags) != 2 || all.Flags[0].Key != "secret-rule" {
		t.Fatalf("all: %+v", all)
	}
	client, etag2 := EvaluateAll(rs, toggles.Context{}, visible)
	if len(client.Flags) != 1 || client.Flags[0].Key != "shown" || etag1 == etag2 {
		t.Fatalf("a client key must see only client-visible flags: %+v", client)
	}
	if _, again := EvaluateAll(rs, toggles.Context{}, visible); again != etag2 {
		t.Fatal("the same answer has a different ETag")
	}
	rs.Toggles["shown"] = func() toggles.Flag { f := shown; f.Fallthrough = toggles.Serve{Value: false}; return f }()
	if _, changed := EvaluateAll(rs, toggles.Context{}, visible); changed == etag2 {
		t.Fatal("a changed answer has the same ETag")
	}
	// A client key asking for a flag it may not see is told there is none.
	if e := Evaluate(rs, "secret-rule", toggles.Context{}, visible); e.ErrorCode != ErrFlagNotFound {
		t.Fatalf("a hidden flag: %+v", e)
	}
	cfg, _ := json.Marshal(ServerConfiguration())
	if !strings.Contains(string(cfg), `"supportedTypes":["boolean","string","integer","float","object"]`) {
		t.Fatalf("configuration: %s", cfg)
	}
}

// The definitions flagd reads give the answers Launchway's own evaluator gives,
// for every shared test vector that does not split by percentage (flagd hashes
// with its own function, so a split is checked for shape below).
func TestFlagdDefinitionsAgreeWithTheEvaluator(t *testing.T) {
	checked, skipped := 0, 0
	for _, c := range vectors(t) {
		f, ok := c.Ruleset.Toggles[c.Toggle]
		if !ok || c.Expect.Reason == toggles.ReasonNoBucketKey || c.Expect.Reason == toggles.ReasonError {
			skipped++
			continue
		}
		file := Compile(&c.Ruleset, nil)
		fl := file.Flags[c.Toggle]
		raw, _ := json.Marshal(fl)
		if strings.Contains(string(raw), "fractional") || hasListAttr(c.Context) {
			skipped++
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			data := map[string]any{}
			for k, v := range c.Context {
				data[k] = toggles.Normalize(v)
			}
			if k, ok := data["key"]; ok {
				data["targetingKey"] = k
			}
			variant := fl.DefaultVariant
			if fl.Targeting != nil {
				if got, ok := logic(fl.Targeting, data).(string); ok {
					variant = got
				}
			}
			got := fl.Variants[variant]
			if !equal(got, c.Expect.Value) {
				t.Fatalf("flagd definition gives %v (variant %s), the evaluator gives %v (%s)\n%s", got, variant, c.Expect.Value, c.Expect.Reason, raw)
			}
		})
		_ = f
		checked++
	}
	if checked < 30 {
		t.Fatalf("only %d vectors were compared (%d skipped)", checked, skipped)
	}
	t.Logf("%d vectors compared, %d skipped (rollouts, list attributes, errors)", checked, skipped)
}

func hasListAttr(c toggles.Context) bool {
	for _, v := range c {
		switch v.(type) {
		case []any, []string:
			return true
		}
	}
	return false
}

func TestFlagdFileShape(t *testing.T) {
	rs := ruleset(
		on("kill", toggles.Boolean, false, true),
		on("tier", toggles.String, "free", "free", toggles.Rule{Clauses: []toggles.Clause{{Attribute: "plan", Op: toggles.OpEquals, Values: []any{"pro"}}}, Serve: toggles.Serve{Value: "pro"}}),
		toggles.Flag{Key: "split", Type: toggles.String, Salt: "salt-1", State: toggles.State{On: true, OffValue: "a", Fallthrough: toggles.Serve{Rollout: &toggles.Rollout{Buckets: []toggles.Share{{Value: "a", Weight: 2500}, {Value: "b", Weight: 7500}}}}}},
		toggles.Flag{Key: "rate", Type: toggles.Number, Salt: "rate", State: toggles.State{On: true, OffValue: 1.0, Fallthrough: toggles.Serve{Value: 5.0}}},
	)
	file := Compile(rs, nil)
	b, etag := file.Bytes()
	if !strings.HasPrefix(etag, `"`) || etag == "" {
		t.Fatal("etag")
	}
	var back FlagdFile
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Schema != SchemaURL {
		t.Fatal("schema")
	}
	for key, f := range back.Flags {
		if f.State != "ENABLED" && f.State != "DISABLED" {
			t.Errorf("%s: state %q", key, f.State)
		}
		if _, ok := f.Variants[f.DefaultVariant]; !ok {
			t.Errorf("%s: defaultVariant %q is not a variant", key, f.DefaultVariant)
		}
	}
	// A constant flag has no targeting; a split uses fractional with the salt
	// in the bucketing key and the weights as given.
	if back.Flags["kill"].Targeting != nil && back.Flags["kill"].DefaultVariant != "on" {
		t.Errorf("kill: %+v", back.Flags["kill"])
	}
	split, _ := json.Marshal(back.Flags["split"].Targeting)
	if !strings.Contains(string(split), `"fractional"`) || !strings.Contains(string(split), "salt-1") || !strings.Contains(string(split), `["b",7500]`) {
		t.Errorf("split: %s", split)
	}
	if back.Flags["rate"].Variants["n_5"] != 5.0 {
		t.Errorf("rate: %+v", back.Flags["rate"])
	}
	// The file is the same bytes every time.
	b2, etag2 := Compile(rs, nil).Bytes()
	if string(b) != string(b2) || etag != etag2 {
		t.Fatal("the file changes between compiles")
	}
}

// JsonLogic as flagd evaluates it coerces types where Launchway's rules never do. The definitions guard against
// that, so a context whose attribute has another type than the rule expects gets the answer Launchway gives.
func TestFlagdDefinitionsDoNotCoerceTypes(t *testing.T) {
	rs := ruleset(
		on("n", toggles.String, "no", "no", toggles.Rule{Clauses: []toggles.Clause{{Attribute: "age", Op: toggles.OpNumberGt, Values: []any{5.0}}}, Serve: toggles.Serve{Value: "yes"}}),
		on("e", toggles.String, "no", "no", toggles.Rule{Clauses: []toggles.Clause{{Attribute: "plan", Op: toggles.OpEquals, Values: []any{"5"}}}, Serve: toggles.Serve{Value: "yes"}}),
		on("i", toggles.String, "no", "no", toggles.Rule{Clauses: []toggles.Clause{{Attribute: "tier", Op: toggles.OpIn, Values: []any{"1", "2"}}}, Serve: toggles.Serve{Value: "yes"}}),
		on("p", toggles.String, "no", "no", toggles.Rule{Clauses: []toggles.Clause{{Attribute: "name", Op: toggles.OpPrefix, Values: []any{"7"}}}, Serve: toggles.Serve{Value: "yes"}}),
		on("d", toggles.String, "no", "no", toggles.Rule{Clauses: []toggles.Clause{{Attribute: "a.b", Op: toggles.OpEquals, Values: []any{"x"}}}, Serve: toggles.Serve{Value: "yes"}}),
	)
	file := Compile(rs, nil)
	cases := []struct {
		flag string
		ctx  map[string]any
	}{
		{"n", map[string]any{"age": 9.0}}, {"n", map[string]any{"age": "9"}}, {"n", map[string]any{"age": true}}, {"n", map[string]any{}}, {"n", map[string]any{"age": "abc"}},
		{"e", map[string]any{"plan": "5"}}, {"e", map[string]any{"plan": 5.0}}, {"e", map[string]any{"plan": true}},
		{"i", map[string]any{"tier": "1"}}, {"i", map[string]any{"tier": 1.0}},
		{"p", map[string]any{"name": "7up"}}, {"p", map[string]any{"name": 7.0}},
	}
	for _, c := range cases {
		fl := file.Flags[c.flag]
		variant := fl.DefaultVariant
		if got, ok := logic(fl.Targeting, c.ctx).(string); ok {
			variant = got
		}
		want := toggles.Evaluate(rs, c.flag, toggles.Context(c.ctx)).Value
		if got := fl.Variants[variant]; !equal(got, want) {
			t.Errorf("%s with %v: flagd gives %v, Launchway gives %v", c.flag, c.ctx, got, want)
		}
	}
}

// A dotted attribute name cannot be written for flagd (JsonLogic reads it as a path): the clause is never true there,
// and the toggle editor refuses such names.
func TestFlagdWritesADottedAttributeAsNeverTrue(t *testing.T) {
	rs := ruleset(on("d", toggles.String, "no", "no", toggles.Rule{Clauses: []toggles.Clause{{Attribute: "a.b", Op: toggles.OpEquals, Values: []any{"x"}}}, Serve: toggles.Serve{Value: "yes"}}))
	fl := Compile(rs, nil).Flags["d"]
	if got := logic(fl.Targeting, map[string]any{"a": map[string]any{"b": "x"}, "a.b": "x"}); got != "no" {
		t.Fatalf("%v", got)
	}
	if err := toggles.CheckState(toggles.String, &toggles.State{On: true, OffValue: "no", Rules: rs.Toggles["d"].Rules, Fallthrough: toggles.Serve{Value: "no"}}); err == nil {
		t.Fatal("a dotted attribute name was accepted by the toggle editor")
	}
}

func TestFlagdCompilationIsBounded(t *testing.T) {
	// A flag whose prerequisites double at each step would write 2^n branches inline.
	rs := ruleset()
	rs.Toggles["f0"] = on("f0", toggles.Boolean, false, true)
	for i := 1; i <= 9; i++ {
		f := on("f"+string(rune('0'+i)), toggles.Boolean, false, true)
		prev := "f" + string(rune('0'+i-1))
		f.Prerequisites = []toggles.Prerequisite{{Toggle: prev, Value: true}, {Toggle: prev, Value: true}, {Toggle: prev, Value: true}}
		f.Rules = []toggles.Rule{{Clauses: []toggles.Clause{{Attribute: "x", Op: toggles.OpExists}}, Serve: toggles.Serve{Value: false}}}
		rs.Toggles[f.Key] = f
	}
	b, _ := Compile(rs, nil).Bytes()
	if len(b) > 1<<20 {
		t.Fatalf("the definitions are %d bytes", len(b))
	}
	if !strings.Contains(string(b), "launchwayUnsupported") {
		t.Fatal("a flag too large for flagd was not marked")
	}
}
