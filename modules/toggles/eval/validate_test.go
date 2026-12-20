package eval

import (
	"errors"
	"strconv"
	"strings"
	"testing"
)

func okState() State {
	return State{On: true, OffValue: false, Fallthrough: Serve{Value: true}}
}

func TestValidStatePasses(t *testing.T) {
	st := okState()
	if err := CheckState(Boolean, &st); err != nil {
		t.Fatal(err)
	}
}

func rule(cl ...Clause) Rule { return Rule{Serve: Serve{Value: true}, Clauses: cl} }

func TestValidationRefusesWhatCannotWork(t *testing.T) {
	roll := func(ws ...int) Serve {
		var sh []Share
		for _, w := range ws {
			sh = append(sh, Share{Value: true, Weight: w})
		}
		return Serve{Rollout: &Rollout{Buckets: sh}}
	}
	clause := func(op string, v ...any) Clause { return Clause{Attribute: "a", Op: op, Values: v} }
	bad := map[string]State{
		"a string for a boolean":      {OffValue: "x", Fallthrough: Serve{Value: true}},
		"a bad fallthrough":           {OffValue: false, Fallthrough: Serve{Value: "x"}},
		"weights that do not add up":  {OffValue: false, Fallthrough: roll(10, 10)},
		"a weight below zero":         {OffValue: false, Fallthrough: roll(-1, 10001)},
		"a weight above the total":    {OffValue: false, Fallthrough: roll(10001)},
		"no shares":                   {OffValue: false, Fallthrough: Serve{Rollout: &Rollout{}}},
		"a value and a rollout":       {OffValue: false, Fallthrough: Serve{Value: true, Rollout: &Rollout{Buckets: []Share{{Value: true, Weight: 10000}}}}},
		"a rollout by a dotted name":  {OffValue: false, Fallthrough: Serve{Rollout: &Rollout{By: "a.b", Buckets: []Share{{Value: true, Weight: 10000}}}}},
		"a share of the wrong type":   {OffValue: false, Fallthrough: Serve{Rollout: &Rollout{Buckets: []Share{{Value: "x", Weight: 10000}}}}},
		"an unknown operator":         {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{rule(clause("matches", "x"))}},
		"semver with text":            {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{rule(clause(OpSemverGt, "latest"))}},
		"semver with a number":        {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{rule(clause(OpSemverGt, 1.0))}},
		"number with text":            {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{rule(clause(OpNumberGt, "1"))}},
		"number with a boolean":       {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{rule(clause(OpNumberGt, true))}},
		"prefix with a number":        {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{rule(clause(OpPrefix, 1.0))}},
		"a value that is a list":      {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{rule(clause(OpIn, []any{"a"}))}},
		"no attribute":                {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{rule(Clause{Op: OpEquals, Values: []any{"x"}})}},
		"a dotted attribute":          {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{rule(Clause{Attribute: "a.b", Op: OpExists})}},
		"no values":                   {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{rule(clause(OpIn))}},
		"two rules, one id":           {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{{ID: "x", Serve: Serve{Value: true}}, {ID: "x", Serve: Serve{Value: true}}}},
		"an id with a space":          {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{{ID: "a b", Serve: Serve{Value: true}}}},
		"an id too long":              {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{{ID: strings.Repeat("a", 41), Serve: Serve{Value: true}}}},
		"a description too long":      {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{{Description: strings.Repeat("a", MaxDescriptionBytes+1), Serve: Serve{Value: true}}}},
		"a rule serving the wrong":    {OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{{Serve: Serve{Value: 1.0}}}},
		"a prerequisite with no key":  {OffValue: false, Fallthrough: Serve{Value: true}, Prerequisites: []Prerequisite{{Toggle: "Bad Key", Value: true}}},
		"a prerequisite with no need": {OffValue: false, Fallthrough: Serve{Value: true}, Prerequisites: []Prerequisite{{Toggle: "a"}}},
	}
	for name, st := range bad {
		if err := CheckState(Boolean, &st); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	st := State{OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{{ID: "r1", Serve: Serve{Value: true}}, {Serve: Serve{Value: true}}, {Serve: Serve{Value: true}}}}
	if err := CheckState(Boolean, &st); err != nil || st.Rules[1].ID != "r2" || st.Rules[2].ID != "r3" {
		t.Fatalf("ids: %+v %v", st.Rules, err)
	}
	st = State{OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{{ID: "r1", Serve: Serve{Value: true}}, {Serve: Serve{Value: true}}}}
	if err := checkState(Boolean, &st, false); err != nil || st.Rules[1].ID != "" {
		t.Fatalf("a check that must not write wrote: %+v %v", st.Rules, err)
	}
}

func manyValues(n int) []any {
	v := make([]any, n)
	for i := range v {
		v[i] = "x"
	}
	return v
}

func manyRules(n int) []Rule {
	r := make([]Rule, n)
	for i := range r {
		r[i] = Rule{Serve: Serve{Value: true}}
	}
	return r
}

func manyClauses(n int) []Clause {
	c := make([]Clause, n)
	for i := range c {
		c[i] = Clause{Attribute: "a", Op: OpExists}
	}
	return c
}

func manyShares(n int) Serve {
	s := make([]Share, n)
	for i := range s {
		s[i] = Share{Value: true, Weight: BucketCount / n}
	}
	return Serve{Rollout: &Rollout{Buckets: s}}
}

func manyPrerequisites(n int) []Prerequisite {
	p := make([]Prerequisite, n)
	for i := range p {
		p[i] = Prerequisite{Toggle: "k" + strconv.Itoa(i), Value: true}
	}
	return p
}

func TestEachBoundIsRefusedWithAClearError(t *testing.T) {
	long := strings.Repeat("a", MaxStringBytes+1)
	many, rules, clauses, shares := manyValues, manyRules, manyClauses, manyShares
	bigJSON := map[string]any{"x": strings.Repeat("a", MaxJSONBytes)}
	cases := []struct {
		name      string
		t         ValueType
		st        State
		want      string
		wantValid bool
	}{
		{"rules at the limit", Boolean, State{OffValue: false, Fallthrough: Serve{Value: true}, Rules: rules(MaxRules)}, "", true},
		{"rules past the limit", Boolean, State{OffValue: false, Fallthrough: Serve{Value: true}, Rules: rules(MaxRules + 1)}, BoundRules, false},
		{"clauses at the limit", Boolean, State{OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{{Clauses: clauses(MaxClauses), Serve: Serve{Value: true}}}}, "", true},
		{"clauses past the limit", Boolean, State{OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{{Clauses: clauses(MaxClauses + 1), Serve: Serve{Value: true}}}}, BoundClauses, false},
		{"values at the limit", Boolean, State{OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{rule(Clause{Attribute: "a", Op: OpIn, Values: many(MaxValues)})}}, "", true},
		{"values past the limit", Boolean, State{OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{rule(Clause{Attribute: "a", Op: OpIn, Values: many(MaxValues + 1)})}}, BoundValues, false},
		{"shares at the limit", Boolean, State{OffValue: false, Fallthrough: shares(MaxBuckets)}, "", true},
		{"shares past the limit", Boolean, State{OffValue: false, Fallthrough: shares(MaxBuckets + 1)}, BoundShares, false},
		{"prerequisites past the limit", Boolean, State{OffValue: false, Fallthrough: Serve{Value: true}, Prerequisites: manyPrerequisites(MaxPrereqs + 1)}, BoundPrerequisites, false},
		{"a string value past the limit", String, State{OffValue: "x", Fallthrough: Serve{Value: long}}, BoundStringBytes, false},
		{"a string value at the limit", String, State{OffValue: strings.Repeat("a", MaxStringBytes), Fallthrough: Serve{Value: "x"}}, "", true},
		{"a clause text past the limit", Boolean, State{OffValue: false, Fallthrough: Serve{Value: true}, Rules: []Rule{rule(Clause{Attribute: "a", Op: OpEquals, Values: []any{long}})}}, BoundStringBytes, false},
		{"a json value past the limit", JSON, State{OffValue: map[string]any{}, Fallthrough: Serve{Value: bigJSON}}, BoundJSONBytes, false},
		{"a json value that cannot be written", JSON, State{OffValue: map[string]any{}, Fallthrough: Serve{Value: func() {}}}, "", false},
		{"a number as text", Number, State{OffValue: 1.0, Fallthrough: Serve{Value: "1"}}, "", false},
		{"a number as a boolean", Number, State{OffValue: 1.0, Fallthrough: Serve{Value: true}}, "", false},
		{"a number as nothing", Number, State{OffValue: 1.0, Fallthrough: Serve{Value: nil}}, "", false},
		{"a number as a list", Number, State{OffValue: 1.0, Fallthrough: Serve{Value: []any{}}}, "", false},
		{"a number", Number, State{OffValue: 1, Fallthrough: Serve{Value: int64(2)}}, "", true},
		{"a string toggle with a number", String, State{OffValue: "x", Fallthrough: Serve{Value: 1.0}}, "", false},
		{"an unknown type", ValueType("date"), State{OffValue: "x", Fallthrough: Serve{Value: "x"}}, "", false},
	}
	for _, tc := range cases {
		err := CheckState(tc.t, &tc.st)
		var be *BoundError
		switch {
		case tc.wantValid && err != nil:
			t.Errorf("%s: %v", tc.name, err)
		case !tc.wantValid && err == nil:
			t.Errorf("%s was accepted", tc.name)
		case tc.want != "" && (!errors.As(err, &be) || be.Bound != tc.want):
			t.Errorf("%s: error %v is not a BoundError for %s", tc.name, err, tc.want)
		}
	}
}

func TestKeysAndNames(t *testing.T) {
	for k, ok := range map[string]bool{"checkout": true, "checkout-v2.new_ui": true, "a": true, "Checkout": false, "1a": false, "a--b": false, "a-": false, "": false, strings.Repeat("a", 64): true, strings.Repeat("a", 65): false} {
		if err := CheckKey(k); (err == nil) != ok {
			t.Errorf("CheckKey(%q) = %v", k, err)
		}
	}
	for n, ok := range map[string]bool{"beta-users": true, "a_b": false, "a.b": false, "Beta": false, strings.Repeat("a", 65): false} {
		if err := CheckSegmentName(n); (err == nil) != ok {
			t.Errorf("CheckSegmentName(%q) = %v", n, err)
		}
	}
	if err := CheckKey(strings.Repeat("A", 500)); err == nil {
		t.Errorf("a long upper-case key was accepted")
	}
	if got := clip(strings.Repeat("A", 500)); len(got) > 100 {
		t.Errorf("clip left %d bytes", len(got))
	}
}

func TestSegmentChecks(t *testing.T) {
	keys := func(n int) []string {
		k := make([]string, n)
		for i := range k {
			k[i] = "k" + strconv.Itoa(i)
		}
		return k
	}
	eq := Clause{Attribute: "a", Op: OpEquals, Values: []any{"x"}}
	cases := map[string]struct {
		s    Segment
		want string
	}{
		"fine":                {Segment{Included: []string{"a"}, Rules: []SegmentRule{{Clauses: []Clause{eq}}}}, ""},
		"keys at the limit":   {Segment{Included: keys(MaxSegmentKeys)}, ""},
		"keys past the limit": {Segment{Included: keys(MaxSegmentKeys - 1), Excluded: keys(2)}, BoundSegmentKeys},
		"an empty key":        {Segment{Included: []string{""}}, BoundSegmentKeyBytes},
		"an empty excluded":   {Segment{Excluded: []string{""}}, BoundSegmentKeyBytes},
		"a key too long":      {Segment{Included: []string{strings.Repeat("a", MaxSegmentKeyBytes+1)}}, BoundSegmentKeyBytes},
		BoundDescriptionBytes: {Segment{Description: strings.Repeat("a", MaxDescriptionBytes+1)}, BoundDescriptionBytes},
		"rules past":          {Segment{Rules: make([]SegmentRule, MaxRules+1)}, BoundRules},
		"a rule of no clause": {Segment{Rules: []SegmentRule{{}}}, "x"},
		"names a segment":     {Segment{Rules: []SegmentRule{{Clauses: []Clause{{Op: OpInSegment, Values: []any{"x"}}}}}}, "x"},
		"a bad clause":        {Segment{Rules: []SegmentRule{{Clauses: []Clause{{Attribute: "a", Op: "nope"}}}}}, "x"},
	}
	for name, tc := range cases {
		err := CheckSegment("beta", tc.s)
		var be *BoundError
		switch {
		case tc.want == "" && err != nil, tc.want != "" && err == nil:
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		case tc.want != "" && tc.want != "x" && (!errors.As(err, &be) || be.Bound != tc.want):
			t.Errorf("%s: %v is not a BoundError for %s", name, err, tc.want)
		}
	}
	if err := CheckSegment("Bad Name", Segment{}); err == nil {
		t.Error("a bad name was accepted")
	}
}

func goodRuleset() *Ruleset {
	return &Ruleset{Schema: SchemaVersion, Environment: "production",
		Toggles: map[string]Flag{
			"base": {Key: "base", Type: Boolean, Kind: KindRelease, Salt: "base", State: State{On: true, OffValue: false, Fallthrough: Serve{Value: true}}},
			"next": {Key: "next", Type: Boolean, Salt: "next", State: State{On: true, OffValue: false, Prerequisites: []Prerequisite{{Toggle: "base", Value: true}}, Fallthrough: Serve{Value: true}}},
		},
		Segments: map[string]Segment{"beta": {Included: []string{"alice"}}}}
}

func TestCheckRuleset(t *testing.T) {
	if err := CheckRuleset(goodRuleset()); err != nil {
		t.Fatal(err)
	}
	mut := map[string]func(*Ruleset){
		"schema":       func(r *Ruleset) { r.Schema = 2 },
		"environment":  func(r *Ruleset) { r.Environment = strings.Repeat("e", MaxKeyBytes+1) },
		"key mismatch": func(r *Ruleset) { f := r.Toggles["base"]; f.Key = "other"; r.Toggles["base"] = f },
		"bad key":      func(r *Ruleset) { r.Toggles["Bad"] = r.Toggles["base"] },
		"salt": func(r *Ruleset) {
			f := r.Toggles["base"]
			f.Salt = strings.Repeat("s", MaxSaltBytes+1)
			r.Toggles["base"] = f
		},
		"kind":           func(r *Ruleset) { f := r.Toggles["base"]; f.Kind = "other"; r.Toggles["base"] = f },
		"state":          func(r *Ruleset) { f := r.Toggles["base"]; f.OffValue = "x"; r.Toggles["base"] = f },
		"missing prereq": func(r *Ruleset) { delete(r.Toggles, "base") },
		"loop": func(r *Ruleset) {
			f := r.Toggles["base"]
			f.Prerequisites = []Prerequisite{{Toggle: "next", Value: true}}
			r.Toggles["base"] = f
		},
		"segment":  func(r *Ruleset) { r.Segments["Bad"] = Segment{} },
		"toggles":  func(r *Ruleset) { r.Toggles = bigToggles(MaxToggles + 1) },
		"segments": func(r *Ruleset) { r.Segments = bigSegments(MaxSegments + 1) },
	}
	for name, m := range mut {
		rs := goodRuleset()
		m(rs)
		if err := CheckRuleset(rs); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := CheckRuleset(nil); err == nil {
		t.Error("a missing ruleset was accepted")
	}
	if err := CheckRuleset(&Ruleset{Schema: SchemaVersion, Toggles: bigToggles(MaxToggles), Segments: bigSegments(MaxSegments)}); err != nil {
		t.Errorf("a ruleset at the limits: %v", err)
	}
	// Checking does not write: a rule with no id keeps none.
	rs := goodRuleset()
	f := rs.Toggles["base"]
	f.Rules = []Rule{{Serve: Serve{Value: true}}}
	rs.Toggles["base"] = f
	if err := CheckRuleset(rs); err != nil || rs.Toggles["base"].Rules[0].ID != "" {
		t.Errorf("CheckRuleset wrote: %v %+v", err, rs.Toggles["base"].Rules)
	}
}

func bigToggles(n int) map[string]Flag {
	m := make(map[string]Flag, n)
	for i := 0; i < n; i++ {
		k := "t" + strconv.Itoa(i)
		m[k] = Flag{Key: k, Type: Boolean, Salt: k, State: State{OffValue: false, Fallthrough: Serve{Value: true}}}
	}
	return m
}

func bigSegments(n int) map[string]Segment {
	m := make(map[string]Segment, n)
	for i := 0; i < n; i++ {
		m["s"+strings.Repeat("a", i%5)+"-"+strconv.Itoa(i)] = Segment{}
	}
	return m
}

func TestCheckContext(t *testing.T) {
	if err := CheckContext(Context{"key": "u1", "n": 3, "b": true, "tags": []any{"a", 1.0}, "s": []string{"x"}, "none": nil}); err != nil {
		t.Fatal(err)
	}
	many := make(Context)
	for i := 0; i <= MaxContextAttributes; i++ {
		many["a"+strconv.Itoa(i)] = 1
	}
	list := make([]any, MaxContextList+1)
	strs := make([]string, MaxContextList+1)
	for name, c := range map[string]Context{
		"attributes":      many,
		"a name":          {strings.Repeat("n", MaxKeyBytes+1): 1},
		"a text":          {"a": strings.Repeat("x", MaxStringBytes+1)},
		"the key":         {"key": strings.Repeat("x", MaxSegmentKeyBytes+1)},
		"a list":          {"a": list},
		"a string list":   {"a": strs},
		"a nested list":   {"a": []any{[]any{"x"}}},
		"a text in list":  {"a": []any{strings.Repeat("x", MaxStringBytes+1)}},
		"a map":           {"a": map[string]any{}},
		"a list of lists": {"a": []string{strings.Repeat("x", MaxStringBytes+1)}},
	} {
		if err := CheckContext(c); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestSettled(t *testing.T) {
	if v, ok := Settled(State{On: true, Fallthrough: Serve{Value: true}}); !ok || v != "true" {
		t.Errorf("%q %v", v, ok)
	}
	for name, s := range map[string]State{
		"a rollout":      {On: true, Fallthrough: Serve{Rollout: &Rollout{}}},
		"off":            {On: false},
		"a rule":         {On: true, Rules: []Rule{{}}},
		"a prerequisite": {On: true, Prerequisites: []Prerequisite{{}}},
		"unwritable":     {On: true, Fallthrough: Serve{Value: func() {}}},
	} {
		if _, ok := Settled(s); ok {
			t.Errorf("%s is not settled", name)
		}
	}
}

func TestPrerequisiteLoops(t *testing.T) {
	flags := map[string]Flag{
		"a": {State: State{Prerequisites: []Prerequisite{{Toggle: "b", Value: true}}}},
		"b": {State: State{Prerequisites: []Prerequisite{{Toggle: "c", Value: true}}}},
		"c": {},
	}
	if l := PrerequisiteLoop(flags); l != nil {
		t.Fatalf("a chain is not a loop: %v", l)
	}
	flags["c"] = Flag{State: State{Prerequisites: []Prerequisite{{Toggle: "a", Value: true}}}}
	if l := PrerequisiteLoop(flags); len(l) != 4 || l[0] != "a" || l[3] != "a" {
		t.Fatalf("loop: %v", l)
	}
	// A diamond is not a loop.
	d := map[string]Flag{
		"top":  {State: State{Prerequisites: []Prerequisite{{Toggle: "l"}, {Toggle: "r"}}}},
		"l":    {State: State{Prerequisites: []Prerequisite{{Toggle: "base"}}}},
		"r":    {State: State{Prerequisites: []Prerequisite{{Toggle: "base"}}}},
		"base": {},
	}
	if l := PrerequisiteLoop(d); l != nil {
		t.Fatalf("a diamond: %v", l)
	}
}

// A kill switch names its safe value and its off value is that value: what it serves when off and on any evaluation error.
func TestAKillSwitchOffValueIsItsSafeValue(t *testing.T) {
	kill := func(off, safe any, kind Kind) *Flag {
		return &Flag{Key: "stop", Type: Boolean, Kind: kind, Salt: "stop", SafeValue: safe, State: State{On: true, OffValue: off, Fallthrough: Serve{Value: true}}}
	}
	if err := CheckFlag(kill(false, false, KindKill)); err != nil {
		t.Errorf("a kill switch whose off value is its safe value: %v", err)
	}
	for name, f := range map[string]*Flag{
		"no safe value":                   kill(false, nil, KindKill),
		"an off value that is not it":     kill(true, false, KindKill),
		"a safe value of the wrong type":  {Key: "stop", Type: Boolean, Kind: KindKill, SafeValue: "off", State: State{OffValue: false, Fallthrough: Serve{Value: true}}},
		"a state that does not check":     kill("x", "x", KindKill),
		"a kind that does not exist":      kill(false, false, "other"),
		"a number off value that differs": {Key: "stop", Type: Number, Kind: KindKill, SafeValue: 0.0, State: State{OffValue: 1.0, Fallthrough: Serve{Value: 1.0}}},
	} {
		if err := CheckFlag(f); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// The other kinds need no safe value, and a number safe value agrees across Go types.
	if err := CheckFlag(kill(false, nil, KindRelease)); err != nil {
		t.Errorf("a release toggle: %v", err)
	}
	num := &Flag{Key: "stop", Type: Number, Kind: KindKill, SafeValue: 0, State: State{OffValue: 0.0, Fallthrough: Serve{Value: 1.0}}}
	if err := CheckFlag(num); err != nil {
		t.Errorf("0 and 0.0 are the same safe value: %v", err)
	}
	// CheckRuleset applies it to every toggle.
	rs := goodRuleset()
	rs.Toggles["stop"] = *kill(true, false, KindKill)
	if err := CheckRuleset(rs); err == nil {
		t.Error("CheckRuleset accepted a kill switch whose off value is not its safe value")
	}
}

// The first error of CheckContext is the same whatever order the map is walked in: the keys are taken in order.
func TestCheckContextReportsTheSameFirstError(t *testing.T) {
	c := Context{"b": make([]any, MaxContextList+1), "a": strings.Repeat("x", MaxStringBytes+1), "c": map[string]any{}}
	for range 50 {
		var be *BoundError
		if err := CheckContext(c); !errors.As(err, &be) || be.Bound != BoundContextTextBytes {
			t.Fatalf("the first error is %v", err)
		}
	}
}
