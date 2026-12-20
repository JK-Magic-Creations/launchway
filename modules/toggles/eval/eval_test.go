package eval

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func isBool(v any, want bool) bool {
	b, ok := v.(bool)
	return ok && b == want
}

// one builds a ruleset with a single boolean toggle "t" that serves true when the clauses match and false otherwise.
func one(segments map[string]Segment, clauses ...Clause) *Ruleset {
	return &Ruleset{Schema: SchemaVersion, Environment: "production", Segments: segments, Toggles: map[string]Flag{"t": {
		Key: "t", Type: Boolean, Salt: "t", State: State{On: true, OffValue: false,
			Rules:       []Rule{{ID: "r1", Clauses: clauses, Serve: Serve{Value: true}}},
			Fallthrough: Serve{Value: false}}}}}
}

func matches(rs *Ruleset, ctx Context) bool {
	r := Evaluate(rs, "t", ctx)
	return isBool(r.Value, true) && r.Reason == ReasonRule && r.RuleID == "r1"
}

type opCase struct {
	name   string
	clause Clause
	ctx    Context
	want   bool
}

func opClause(op string, vals ...any) Clause { return Clause{Attribute: "a", Op: op, Values: vals} }

func negated(cl Clause) Clause { cl.Negate = true; return cl }

func TestEveryOperator(t *testing.T) {
	cases := append(textOperatorCases(), versionAndListCases()...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := matches(one(nil, tc.clause), tc.ctx); got != tc.want {
				t.Fatalf("matched = %v, want %v", got, tc.want)
			}
		})
	}
}

func textOperatorCases() []opCase {
	c := opClause
	return []opCase{
		{"equals text", c(OpEquals, "x"), Context{"a": "x"}, true},
		{"equals other text", c(OpEquals, "x"), Context{"a": "y"}, false},
		{"equals uses the first value only", c(OpEquals, "x", "y"), Context{"a": "y"}, false},
		{"equals a number to text is false", c(OpEquals, "1"), Context{"a": 1}, false},
		{"equals a Go int to a decoded float", c(OpEquals, 1.0), Context{"a": 1}, true},
		{"equals a bool", c(OpEquals, true), Context{"a": true}, true},
		{"equals a bool to the other", c(OpEquals, true), Context{"a": false}, false},
		{"equals a json number", c(OpEquals, json.Number("2.5")), Context{"a": 2.5}, true},
		{"in any", c(OpIn, "x", "y"), Context{"a": "y"}, true},
		{"in none", c(OpIn, "x", "y"), Context{"a": "z"}, false},
		{"in numbers", c(OpIn, 1.0, 2.0), Context{"a": int64(2)}, true},
		{"prefix", c(OpPrefix, "ab", "zz"), Context{"a": "abc"}, true},
		{"prefix no", c(OpPrefix, "bc"), Context{"a": "abc"}, false},
		{"prefix skips a value that is not text", c(OpPrefix, 5.0, "a"), Context{"a": "abc"}, true},
		{"suffix", c(OpSuffix, "bc"), Context{"a": "abc"}, true},
		{"suffix no", c(OpSuffix, "ab"), Context{"a": "abc"}, false},
		{"contains", c(OpContains, "b"), Context{"a": "abc"}, true},
		{"contains no", c(OpContains, "d"), Context{"a": "abc"}, false},
		{"contains on a number is false", c(OpContains, "1"), Context{"a": 1}, false},
		{"exists", Clause{Attribute: "a", Op: OpExists}, Context{"a": ""}, true},
		{"exists absent", Clause{Attribute: "a", Op: OpExists}, Context{"b": 1}, false},
		{"exists on nil is absent", Clause{Attribute: "a", Op: OpExists}, Context{"a": nil}, false},
		{"number_eq", c(OpNumberEq, 3.0), Context{"a": 3}, true},
		{"number_eq no", c(OpNumberEq, 3.0), Context{"a": 4}, false},
		{"number_lt", c(OpNumberLt, 3.0), Context{"a": 2}, true},
		{"number_lt equal", c(OpNumberLt, 3.0), Context{"a": 3}, false},
		{"number_lte equal", c(OpNumberLte, 3.0), Context{"a": 3}, true},
		{"number_lte above", c(OpNumberLte, 3.0), Context{"a": 4}, false},
		{"number_gt", c(OpNumberGt, 3.0), Context{"a": 4}, true},
		{"number_gt equal", c(OpNumberGt, 3.0), Context{"a": 3}, false},
		{"number_gte equal", c(OpNumberGte, 3.0), Context{"a": 3}, true},
		{"number_gte below", c(OpNumberGte, 3.0), Context{"a": 2}, false},
		{"number on text is false", c(OpNumberGt, 3.0), Context{"a": "9"}, false},
		{"number against text is false", c(OpNumberGt, "3"), Context{"a": 9}, false},
		{"number with no value is false", c(OpNumberGt), Context{"a": 9}, false},
	}
}

func versionAndListCases() []opCase {
	c, neg := opClause, negated
	return []opCase{
		{"semver_eq", c(OpSemverEq, "1.2.3"), Context{"a": "v1.2.3"}, true},
		{"semver_eq no", c(OpSemverEq, "1.2.3"), Context{"a": "1.2.4"}, false},
		{"semver_lt", c(OpSemverLt, "1.10.0"), Context{"a": "1.9.9"}, true},
		{"semver_lt equal", c(OpSemverLt, "1.0.0"), Context{"a": "1.0.0"}, false},
		{"semver_lte equal", c(OpSemverLte, "1.0.0"), Context{"a": "1.0.0"}, true},
		{"semver_lte above", c(OpSemverLte, "1.0.0"), Context{"a": "1.0.1"}, false},
		{"semver_gt", c(OpSemverGt, "1.0.0"), Context{"a": "1.0.1"}, true},
		{"semver_gt equal", c(OpSemverGt, "1.0.0"), Context{"a": "1.0.0"}, false},
		{"semver_gte equal", c(OpSemverGte, "1.0.0"), Context{"a": "1.0.0"}, true},
		{"semver_gte below", c(OpSemverGte, "1.0.0"), Context{"a": "0.9.9"}, false},
		{"semver pre-release is below the release", c(OpSemverLt, "1.0.0"), Context{"a": "1.0.0-rc.1"}, true},
		{"semver on a number is false", c(OpSemverGte, "1.0.0"), Context{"a": 2}, false},
		{"semver against a number is false", c(OpSemverGte, 1.0), Context{"a": "1.0.0"}, false},
		{"semver with no value is false", c(OpSemverGte), Context{"a": "1.0.0"}, false},
		{"semver of text is false", c(OpSemverGte, "1.0.0"), Context{"a": "latest"}, false},
		{"an unknown operator never matches", c("matches", "x"), Context{"a": "x"}, false},
		{"missing attribute is false", c(OpEquals, "x"), Context{}, false},
		{"missing attribute, negated, is true", neg(c(OpEquals, "x")), Context{}, true},
		{"negate flips a match", neg(c(OpEquals, "x")), Context{"a": "x"}, false},
		{"negate flips a miss", neg(c(OpEquals, "x")), Context{"a": "y"}, true},
		{"list: any element", c(OpEquals, "b"), Context{"a": []any{"a", "b"}}, true},
		{"list of strings: any element", c(OpEquals, "b"), Context{"a": []string{"a", "b"}}, true},
		{"list: none", c(OpEquals, "z"), Context{"a": []any{"a", "b"}}, false},
		{"list of strings: none", c(OpEquals, "z"), Context{"a": []string{"a"}}, false},
		{"list: numbers", c(OpNumberGt, 5.0), Context{"a": []any{1, 9}}, true},
		{"list: negated, none matches, is true", neg(c(OpEquals, "z")), Context{"a": []any{"a"}}, true},
		{"list: elements of an unknown type are skipped", c(OpEquals, "a"), Context{"a": []any{map[string]any{}, "a"}}, true},
	}
}

// An attribute of a type that cannot be compared never matches, even when the clause is negated: "no match", never "match".
func TestAnUnknownAttributeTypeNeverMatches(t *testing.T) {
	odd := []any{map[string]any{"x": 1}, struct{}{}, make(chan int), func() {}, []int{1}, [2]string{"a", "b"}, json.Number("nope"), new(int)}
	for _, v := range odd {
		for _, op := range Operators {
			if op == OpInSegment {
				continue
			}
			for _, negate := range []bool{false, true} {
				cl := Clause{Attribute: "a", Op: op, Values: []any{"x", 1.0}, Negate: negate}
				if matches(one(nil, cl), Context{"a": v}) {
					t.Fatalf("%T matched %s (negate %v)", v, op, negate)
				}
			}
		}
	}
}

func TestRulesAreInOrderAndAllClausesMustMatch(t *testing.T) {
	st := State{On: true, OffValue: "off", Fallthrough: Serve{Value: "fall"}, Rules: []Rule{
		{ID: "a", Clauses: []Clause{{Attribute: "x", Op: OpEquals, Values: []any{"1"}}, {Attribute: "y", Op: OpEquals, Values: []any{"2"}}}, Serve: Serve{Value: "A"}},
		{ID: "b", Clauses: []Clause{{Attribute: "x", Op: OpEquals, Values: []any{"1"}}}, Serve: Serve{Value: "B"}},
		{ID: "c", Serve: Serve{Value: "C"}},
	}}
	rs := &Ruleset{Schema: 1, Toggles: map[string]Flag{"t": {Key: "t", Type: String, Salt: "t", State: st}}}
	for _, tc := range []struct {
		ctx         Context
		value, rule string
	}{
		{Context{"x": "1", "y": "2"}, "A", "a"},
		{Context{"x": "1", "y": "3"}, "B", "b"},
		{Context{"x": "0"}, "C", "c"}, // a rule with no clauses matches everyone
	} {
		r := Evaluate(rs, "t", tc.ctx)
		if r.Value != tc.value || r.RuleID != tc.rule || r.Reason != ReasonRule {
			t.Errorf("%v: %+v", tc.ctx, r)
		}
	}
}

func TestOffNotFoundAndFallthrough(t *testing.T) {
	rs := one(nil, Clause{Attribute: "a", Op: OpEquals, Values: []any{"x"}})
	if r := Evaluate(rs, "nope", nil); r.Reason != ReasonNotFound || r.Value != nil {
		t.Errorf("not found: %+v", r)
	}
	if r := Evaluate(nil, "t", nil); r.Reason != ReasonNotFound {
		t.Errorf("no ruleset: %+v", r)
	}
	if r := Evaluate(rs, "t", nil); r.Reason != ReasonFallthrough || !isBool(r.Value, false) || r.RuleID != "" {
		t.Errorf("fallthrough: %+v", r)
	}
	f := rs.Toggles["t"]
	f.On = false
	f.OffValue = "off"
	rs.Toggles["t"] = f
	if r := Evaluate(rs, "t", Context{"a": "x"}); r.Reason != ReasonOff || r.Value != "off" {
		t.Errorf("off: %+v", r)
	}
}

func TestSegments(t *testing.T) {
	seg := map[string]Segment{
		"beta": {Included: []string{"alice", "7"}, Excluded: []string{"mallory"}, Rules: []SegmentRule{{Clauses: []Clause{{Attribute: "plan", Op: OpEquals, Values: []any{"pro"}}}}}},
		"gone": {Included: []string{"zed"}},
	}
	in := Clause{Op: OpInSegment, Values: []any{"beta"}}
	for _, tc := range []struct {
		name string
		cl   Clause
		ctx  Context
		want bool
	}{
		{"included key", in, Context{"key": "alice"}, true},
		{"included numeric key", in, Context{"key": 7}, true},
		{"excluded beats a rule", in, Context{"key": "mallory", "plan": "pro"}, false},
		{"rule match", in, Context{"key": "bob", "plan": "pro"}, true},
		{"no match", in, Context{"key": "bob", "plan": "free"}, false},
		{"no key, rule still applies", in, Context{"plan": "pro"}, true},
		{"empty key is never listed", Clause{Op: OpInSegment, Values: []any{"gone"}}, Context{"key": ""}, false},
		{"an unknown segment never matches", Clause{Op: OpInSegment, Values: []any{"nope"}}, Context{"key": "alice"}, false},
		{"a value that is not a name never matches", Clause{Op: OpInSegment, Values: []any{3.0}}, Context{"key": "alice"}, false},
		{"any of several", Clause{Op: OpInSegment, Values: []any{"nope", "beta"}}, Context{"key": "alice"}, true},
		{"negated", Clause{Op: OpInSegment, Values: []any{"beta"}, Negate: true}, Context{"key": "alice"}, false},
		{"negated, outside", Clause{Op: OpInSegment, Values: []any{"beta"}, Negate: true}, Context{"key": "bob"}, true},
		{"a boolean key", Clause{Op: OpInSegment, Values: []any{"b"}}, Context{"key": true}, true},
	} {
		s := seg
		if tc.name == "a boolean key" {
			s = map[string]Segment{"b": {Included: []string{"true"}}}
		}
		if got := matches(one(s), tc.ctx); got == tc.want && tc.want {
			continue
		}
		if got := matches(one(s, tc.cl), tc.ctx); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A segment that names itself in a rule, which Check refuses, does not loop.
func TestASegmentThatNamesItselfStopsAtADepth(t *testing.T) {
	seg := map[string]Segment{"s": {Rules: []SegmentRule{{Clauses: []Clause{{Op: OpInSegment, Values: []any{"s"}}}}}}}
	if matches(one(seg, Clause{Op: OpInSegment, Values: []any{"s"}}), Context{"key": "a"}) {
		t.Fatal("matched")
	}
}

func prereqRuleset(on bool, offValue any) *Ruleset {
	flag := func(key string, st State) Flag { return Flag{Key: key, Type: Boolean, Salt: key, State: st} }
	return &Ruleset{Schema: 1, Toggles: map[string]Flag{
		"parent": flag("parent", State{On: on, OffValue: offValue, Fallthrough: Serve{Value: true}}),
		"child": flag("child", State{On: true, OffValue: false, Prerequisites: []Prerequisite{{Toggle: "parent", Value: true}},
			Fallthrough: Serve{Value: true}}),
	}}
}

func TestPrerequisites(t *testing.T) {
	if r := Evaluate(prereqRuleset(true, false), "child", nil); r.Reason != ReasonFallthrough || !isBool(r.Value, true) {
		t.Errorf("met: %+v", r)
	}
	d := Explain(prereqRuleset(false, false), "child", nil)
	if d.Reason != ReasonPrerequisite || !isBool(d.Value, false) || d.Prerequisite != "parent" || d.Why != "" {
		t.Errorf("parent off: %+v", d)
	}
	rs := prereqRuleset(true, false)
	delete(rs.Toggles, "parent")
	if d := Explain(rs, "child", nil); d.Reason != ReasonPrerequisite || d.Why != WhyMissingPQ {
		t.Errorf("missing: %+v", d)
	}
	rs = prereqRuleset(true, false)
	c := rs.Toggles["child"]
	c.Prerequisites[0].Value = "true" // a string is not a boolean
	if r := Evaluate(rs, "child", nil); r.Reason != ReasonPrerequisite {
		t.Errorf("another type: %+v", r)
	}
}

func TestALoopOfPrerequisitesIsAnErrorWithTheOffValue(t *testing.T) {
	f := func(k, next string) Flag {
		return Flag{Key: k, Type: String, Salt: k, State: State{On: true, OffValue: "off", Prerequisites: []Prerequisite{{Toggle: next, Value: "x"}}, Fallthrough: Serve{Value: "x"}}}
	}
	rs := &Ruleset{Schema: 1, Toggles: map[string]Flag{"a": f("a", "b"), "b": f("b", "a")}}
	d := Explain(rs, "a", nil)
	// The loop makes b fail, so a's prerequisite fails: the off value, the reason of a failed prerequisite.
	if d.Value != "off" || d.Reason != ReasonPrerequisite {
		t.Errorf("loop: %+v", d)
	}
	if loop := PrerequisiteLoop(rs.Toggles); len(loop) != 3 {
		t.Errorf("PrerequisiteLoop = %v", loop)
	}
}

// Toggles that each name the next ten times over, with no loop, would cost ten to the power of the depth. The budget ends it.
func TestPrerequisiteFanOutIsBounded(t *testing.T) {
	rs := &Ruleset{Schema: 1, Toggles: map[string]Flag{}}
	for i := 0; i < 8; i++ {
		var ps []Prerequisite
		for j := 0; j < MaxPrereqs; j++ {
			ps = append(ps, Prerequisite{Toggle: "l" + strconv.Itoa(i+1), Value: true})
		}
		k := "l" + strconv.Itoa(i)
		rs.Toggles[k] = Flag{Key: k, Type: Boolean, Salt: k, State: State{On: true, OffValue: false, Prerequisites: ps, Fallthrough: Serve{Value: true}}}
	}
	rs.Toggles["l8"] = Flag{Key: "l8", Type: Boolean, Salt: "l8", State: State{On: true, OffValue: false, Fallthrough: Serve{Value: true}}}
	d := Explain(rs, "l0", nil)
	if !isBool(d.Value, false) || d.Reason != ReasonError || d.Why != WhyBudget {
		t.Fatalf("fan-out: %+v", d)
	}
}

func TestAChainPastTheDepthIsAnError(t *testing.T) {
	rs := &Ruleset{Schema: 1, Toggles: map[string]Flag{}}
	for i := 0; i <= maxDepth+2; i++ {
		k := "c" + strconv.Itoa(i)
		st := State{On: true, OffValue: false, Fallthrough: Serve{Value: true}}
		if i <= maxDepth+1 {
			st.Prerequisites = []Prerequisite{{Toggle: "c" + strconv.Itoa(i+1), Value: true}}
		}
		rs.Toggles[k] = Flag{Key: k, Type: Boolean, Salt: k, State: st}
	}
	if d := Explain(rs, "c0", nil); d.Reason != ReasonPrerequisite || !isBool(d.Value, false) {
		t.Errorf("deep chain: %+v", d)
	}
	if d := Explain(rs, "c2", nil); d.Reason != ReasonFallthrough {
		t.Errorf("a chain within the depth: %+v", d)
	}
	// The toggle at the bottom of the allowed depth reports why.
	if d := (&run{rs: rs}).evaluate("c0", maxDepth+1); d.Reason != ReasonError || d.Why != WhyLoop {
		t.Errorf("at depth: %+v", d)
	}
}

// A ruleset past a bound, which Check refuses, evaluates to an error with the off value, never to a match.
func TestEvaluationBoundsOnUncheckedData(t *testing.T) {
	yes := Serve{Value: true}
	many := func(n int) []any {
		v := make([]any, n)
		for i := range v {
			v[i] = "v" + strconv.Itoa(i)
		}
		return v
	}
	tooManyRules := make([]Rule, MaxRules+1)
	tooManyClauses := make([]Clause, MaxClauses+1)
	for i := range tooManyClauses {
		tooManyClauses[i] = Clause{Attribute: "a", Op: OpExists}
	}
	keys := make([]string, MaxSegmentKeys+1)
	for i := range keys {
		keys[i] = "k" + strconv.Itoa(i)
	}
	shares := make([]Share, MaxBuckets+1)
	for i := range shares {
		shares[i] = Share{Value: true, Weight: 1}
	}
	cases := map[string]*Ruleset{
		"rules":      {Schema: 1, Toggles: map[string]Flag{"t": {State: State{On: true, OffValue: false, Rules: tooManyRules, Fallthrough: yes}}}},
		"clauses":    one(nil, tooManyClauses...),
		"values":     one(nil, Clause{Attribute: "a", Op: OpIn, Values: many(MaxValues + 1)}),
		"segment":    one(map[string]Segment{"s": {Included: keys}}, Clause{Op: OpInSegment, Values: []any{"s"}}),
		"segrules":   one(map[string]Segment{"s": {Rules: make([]SegmentRule, MaxRules+1)}}, Clause{Op: OpInSegment, Values: []any{"s"}}),
		"shares":     {Schema: 1, Toggles: map[string]Flag{"t": {Salt: "s", State: State{On: true, OffValue: false, Fallthrough: Serve{Rollout: &Rollout{Buckets: shares}}}}}},
		"no shares":  {Schema: 1, Toggles: map[string]Flag{"t": {Salt: "s", State: State{On: true, OffValue: false, Fallthrough: Serve{Rollout: &Rollout{}}}}}},
		"prereqs":    {Schema: 1, Toggles: map[string]Flag{"t": {State: State{On: true, OffValue: false, Prerequisites: make([]Prerequisite, MaxPrereqs+1), Fallthrough: yes}}}},
		"rule share": {Schema: 1, Toggles: map[string]Flag{"t": {Salt: "s", State: State{On: true, OffValue: false, Rules: []Rule{{Serve: Serve{Rollout: &Rollout{}}}}}}}},
	}
	for name, rs := range cases {
		t.Run(name, func(t *testing.T) {
			d := Explain(rs, "t", Context{"key": "k0", "a": "v0"})
			if d.Reason != ReasonError || !isBool(d.Value, false) || d.Why != WhyOversize {
				t.Fatalf("got %+v", d)
			}
		})
	}
	// Just inside every bound is evaluated normally.
	ok := one(nil, Clause{Attribute: "a", Op: OpIn, Values: many(MaxValues)})
	if r := Evaluate(ok, "t", Context{"a": "v199"}); r.Reason != ReasonRule {
		t.Errorf("%d values: %+v", MaxValues, r)
	}
	if r := Evaluate(one(nil, tooManyClauses[:MaxClauses]...), "t", Context{"a": 1}); r.Reason != ReasonRule {
		t.Errorf("%d clauses: %+v", MaxClauses, r)
	}
}

func TestAListAttributeIsReadUpToItsBound(t *testing.T) {
	list := make([]any, maxListScan+1)
	for i := range list {
		list[i] = "x"
	}
	list[maxListScan] = "needle"
	cl := Clause{Attribute: "a", Op: OpEquals, Values: []any{"needle"}}
	if matches(one(nil, cl), Context{"a": list}) {
		t.Error("an element past the bound was read")
	}
	list[maxListScan-1] = "needle"
	if !matches(one(nil, cl), Context{"a": list}) {
		t.Error("the last element within the bound was not read")
	}
	strs := make([]string, maxListScan+1)
	strs[maxListScan] = "needle"
	if matches(one(nil, cl), Context{"a": strs}) {
		t.Error("a string element past the bound was read")
	}
}

func TestServesAValueOfEveryType(t *testing.T) {
	for _, v := range []any{true, "text", 3.5, map[string]any{"a": []any{1.0}}} {
		rs := &Ruleset{Schema: 1, Toggles: map[string]Flag{"t": {State: State{On: true, Fallthrough: Serve{Value: v}}}}}
		if r := Evaluate(rs, "t", nil); r.Reason != ReasonFallthrough || !reflect.DeepEqual(r.Value, v) {
			t.Errorf("%v: %+v", v, r)
		}
	}
}

func TestARolloutByAnotherAttribute(t *testing.T) {
	rs := rampRuleset(50)
	f := rs.Toggles["f"]
	f.Fallthrough.Rollout.By = "account"
	rs.Toggles["f"] = f
	d := Explain(rs, "f", Context{"key": "ignored", "account": "acme"})
	if d.Bucket != Bucket("f", "acme") {
		t.Errorf("bucket %d, want %d", d.Bucket, Bucket("f", "acme"))
	}
	if d := Explain(rs, "f", Context{"key": "ignored"}); d.Reason != ReasonNoBucketKey || !isBool(d.Value, false) {
		t.Errorf("no account: %+v", d)
	}
}

func TestNormalize(t *testing.T) {
	for _, v := range []any{1, int8(1), int16(1), int32(1), int64(1), uint(1), uint8(1), uint16(1), uint32(1), uint64(1), float32(1), 1.0, json.Number("1")} {
		if got := Normalize(v); got != 1.0 {
			t.Errorf("Normalize(%T) = %v", v, got)
		}
	}
	if got := Normalize("a"); got != "a" {
		t.Error(got)
	}
	if got := Normalize(json.Number("x")); got != json.Number("x") {
		t.Errorf("an unreadable number stays as it is: %v", got)
	}
}

func TestTypeAndKind(t *testing.T) {
	for _, v := range []ValueType{Boolean, String, Number, JSON} {
		if !v.Valid() {
			t.Error(v)
		}
	}
	if ValueType("date").Valid() {
		t.Error("date")
	}
	for _, k := range []Kind{KindRelease, KindKill, KindExperiment, KindOperations, KindPermission} {
		if !k.Valid() {
			t.Error(k)
		}
	}
	if Kind("other").Valid() || Kind("").Valid() {
		t.Error("an unknown kind")
	}
	if !strings.Contains(strings.Join(Operators, " "), OpSemverGte) || len(Operators) != 17 {
		t.Error("operators")
	}
}

// A segment that names another is followed five deep and no further, and one prerequisite budget pays for all the prerequisites of
// a call: exactly the budget is allowed, one more is not.
func TestSegmentsNestedToTheirDepth(t *testing.T) {
	chain := func(n int) *Ruleset {
		segs := map[string]Segment{}
		for i := 0; i < n; i++ {
			s := Segment{}
			if i == n-1 {
				s.Included = []string{"alice"}
			} else {
				s.Rules = []SegmentRule{{Clauses: []Clause{{Op: OpInSegment, Values: []any{"s" + strconv.Itoa(i+1)}}}}}
			}
			segs["s"+strconv.Itoa(i)] = s
		}
		return one(segs, Clause{Op: OpInSegment, Values: []any{"s0"}})
	}
	if !matches(chain(maxSegmentDepth+1), Context{"key": "alice"}) {
		t.Errorf("a chain of %d segments is followed", maxSegmentDepth+1)
	}
	if matches(chain(maxSegmentDepth+2), Context{"key": "alice"}) {
		t.Errorf("a chain of %d segments is followed", maxSegmentDepth+2)
	}
}

func TestThePrerequisiteBudgetIsExact(t *testing.T) {
	build := func(perMid int) *Ruleset {
		leaf := Flag{Key: "leaf", Type: Boolean, Salt: "leaf", State: State{On: true, OffValue: false, Fallthrough: Serve{Value: true}}}
		rs := &Ruleset{Schema: 1, Toggles: map[string]Flag{"leaf": leaf}}
		var top []Prerequisite
		for i := 0; i < MaxPrereqs; i++ {
			k := "m" + strconv.Itoa(i)
			ps := make([]Prerequisite, perMid)
			for j := range ps {
				ps[j] = Prerequisite{Toggle: "leaf", Value: true}
			}
			rs.Toggles[k] = Flag{Key: k, Type: Boolean, Salt: k, State: State{On: true, OffValue: false, Prerequisites: ps, Fallthrough: Serve{Value: true}}}
			top = append(top, Prerequisite{Toggle: k, Value: true})
		}
		rs.Toggles["top"] = Flag{Key: "top", Type: Boolean, Salt: "top", State: State{On: true, OffValue: false, Prerequisites: top, Fallthrough: Serve{Value: true}}}
		return rs
	}
	// 10 mids + 10 x 5 leaves = 60 evaluations; 10 + 10 x 6 = 70.
	if d := Explain(build(5), "top", nil); d.Reason != ReasonFallthrough {
		t.Errorf("60 prerequisite evaluations: %+v", d)
	}
	if d := Explain(build(6), "top", nil); d.Reason != ReasonError || d.Why != WhyBudget {
		t.Errorf("70 prerequisite evaluations: %+v", d)
	}
}
