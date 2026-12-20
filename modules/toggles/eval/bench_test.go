package eval

import (
	"strconv"
	"testing"
)

// hotRuleset is what a busy toggle looks like: a prerequisite, a segment rule, an equals, a version comparison and a list test, then
// a rollout.
func hotRuleset() *Ruleset {
	return &Ruleset{Schema: SchemaVersion, Environment: "production",
		Segments: map[string]Segment{"beta": {Included: []string{"alice", "bob"}, Rules: []SegmentRule{{Clauses: []Clause{{Attribute: "plan", Op: OpEquals, Values: []any{"pro"}}}}}}},
		Toggles: map[string]Flag{
			"base": {Key: "base", Type: Boolean, Salt: "base", State: State{On: true, OffValue: false, Fallthrough: Serve{Value: true}}},
			"checkout": {Key: "checkout", Type: String, Salt: "checkout", State: State{On: true, OffValue: "old",
				Prerequisites: []Prerequisite{{Toggle: "base", Value: true}},
				Rules: []Rule{
					{ID: "staff", Clauses: []Clause{{Op: OpInSegment, Values: []any{"beta"}}}, Serve: Serve{Value: "new"}},
					{ID: "app", Clauses: []Clause{
						{Attribute: "country", Op: OpIn, Values: []any{"US", "CA", "MX"}},
						{Attribute: "app_version", Op: OpSemverGte, Values: []any{"2.4.0"}},
						{Attribute: "tags", Op: OpEquals, Values: []any{"early"}},
					}, Serve: Serve{Value: "new"}},
				},
				Fallthrough: Serve{Rollout: &Rollout{Buckets: []Share{{Value: "new", Weight: 2500}, {Value: "old", Weight: 7500}}}}}},
		}}
}

var benchCtx = Context{"key": "user-12345", "country": "DE", "app_version": "2.3.9", "plan": "free", "tags": []any{"a", "b", "c"}}

var sink Result

func BenchmarkEvaluate(b *testing.B) {
	rs := hotRuleset()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sink = Evaluate(rs, "checkout", benchCtx)
	}
}

func BenchmarkEvaluateRuleMatch(b *testing.B) {
	rs := hotRuleset()
	ctx := Context{"key": "user-12345", "country": "US", "app_version": "v2.10.1", "tags": []any{"early"}}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sink = Evaluate(rs, "checkout", ctx)
	}
}

func BenchmarkBucket(b *testing.B) {
	b.ReportAllocs()
	n := 0
	for i := 0; i < b.N; i++ {
		n += Bucket("checkout", "user-12345")
	}
	_ = n
}

func BenchmarkCompareSemver(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = CompareSemver("v2.10.1-rc.2+build.7", "2.10.1-rc.11")
	}
}

// The worst case a checked ruleset allows: a segment of the most keys that does not hold the key, behind the most rules.
func BenchmarkEvaluateWorstCaseSegment(b *testing.B) {
	keys := make([]string, MaxSegmentKeys)
	for i := range keys {
		keys[i] = "member-" + strconv.Itoa(i)
	}
	rs := &Ruleset{Schema: SchemaVersion, Segments: map[string]Segment{"big": {Included: keys}}, Toggles: map[string]Flag{"t": {Key: "t", Type: Boolean, Salt: "t",
		State: State{On: true, OffValue: false, Rules: []Rule{{Clauses: []Clause{{Op: OpInSegment, Values: []any{"big"}}}, Serve: Serve{Value: true}}}, Fallthrough: Serve{Value: false}}}}}
	ctx := Context{"key": "stranger"}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sink = Evaluate(rs, "t", ctx)
	}
}

// An evaluation allocates nothing beyond the result it returns, which here holds no new memory: values are the ones stored in the
// ruleset. The budget is zero, so any allocation in the hot path is a failure.
func TestEvaluationDoesNotAllocate(t *testing.T) {
	rs := hotRuleset()
	cases := map[string]Context{
		"fallthrough rollout": benchCtx,
		"rule match":          {"key": "user-12345", "country": "US", "app_version": "v2.10.1", "tags": []any{"early"}},
		"segment by key":      {"key": "alice"},
		"numeric key":         {"key": 12345, "country": "US"},
		"no key":              {"country": "DE"},
	}
	for name, ctx := range cases {
		if n := testing.AllocsPerRun(100, func() { sink = Evaluate(rs, "checkout", ctx) }); n != 0 {
			t.Errorf("%s: %v allocations per evaluation", name, n)
		}
		if n := testing.AllocsPerRun(100, func() { _ = Explain(rs, "checkout", ctx) }); n != 0 {
			t.Errorf("%s: Explain makes %v allocations", name, n)
		}
	}
	if n := testing.AllocsPerRun(100, func() { _ = Bucket("checkout", "user-12345") }); n != 0 {
		t.Errorf("Bucket makes %v allocations", n)
	}
	if n := testing.AllocsPerRun(100, func() { _, _ = CompareSemver("v2.10.1-rc.2+build.7", "2.10.1-rc.11") }); n != 0 {
		t.Errorf("CompareSemver makes %v allocations", n)
	}
}
