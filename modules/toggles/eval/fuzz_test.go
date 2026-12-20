package eval

import (
	"encoding/json"
	"reflect"
	"testing"
)

var knownReasons = map[string]bool{ReasonNotFound: true, ReasonOff: true, ReasonPrerequisite: true, ReasonRule: true,
	ReasonFallthrough: true, ReasonNoBucketKey: true, ReasonError: true}

// FuzzEvaluate feeds arbitrary stored data and contexts to the evaluator: it must not panic, must answer with a known reason, must
// answer the same twice, and Explain must agree with Evaluate. `go test` runs the seeds (every shared vector); the open-ended run is
// go test ./modules/toggles/eval -run '^$' -fuzz '^FuzzEvaluate$'.
func FuzzEvaluate(f *testing.F) {
	for _, c := range loadVectors(f).Cases {
		rs, err := json.Marshal(c.Ruleset)
		if err != nil {
			f.Fatal(err)
		}
		ctx, err := json.Marshal(c.Context)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(rs, ctx, c.Toggle)
	}
	f.Add([]byte(`{"toggles":{"t":{"on":true,"fallthrough":{"rollout":{"buckets":[]}}}}}`), []byte(`{"key":[1,{"a":2}]}`), "t")
	f.Add([]byte(`{"toggles":{"t":{"on":true,"prerequisites":[{"toggle":"t","value":1}]}}}`), []byte(`null`), "t")
	f.Add([]byte(`{"toggles":{"t":{"on":true,"rules":[{"clauses":[{"attribute":"a","op":"semver_gt","values":[1,null,"9"]}]}]}}}`), []byte(`{"a":{"b":1}}`), "t")
	f.Fuzz(func(t *testing.T, rulesetJSON, ctxJSON []byte, key string) {
		var rs Ruleset
		if json.Unmarshal(rulesetJSON, &rs) != nil {
			return
		}
		var ctx Context
		if json.Unmarshal(ctxJSON, &ctx) != nil {
			return
		}
		keys := []string{key}
		for k := range rs.Toggles {
			keys = append(keys, k)
		}
		for _, k := range keys {
			a := Evaluate(&rs, k, ctx)
			d := Explain(&rs, k, ctx)
			if !reflect.DeepEqual(a, d.Result) || !reflect.DeepEqual(a, Evaluate(&rs, k, ctx)) {
				t.Fatalf("%s: not the same twice: %+v %+v", k, a, d)
			}
			if !knownReasons[a.Reason] {
				t.Fatalf("%s: reason %q", k, a.Reason)
			}
			if _, present := rs.Toggles[k]; present == (a.Reason == ReasonNotFound) {
				t.Fatalf("%s: present %v and reason %s", k, present, a.Reason)
			}
			if d.Bucket < -1 || d.Bucket >= BucketCount || d.Share < -1 {
				t.Fatalf("%s: bucket %d share %d", k, d.Bucket, d.Share)
			}
		}
	})
}

func FuzzCompareSemver(f *testing.F) {
	for _, s := range []string{"1.2.3", "v1.0.0-rc.1+b", "1.0.0-", "1..", "", "99999999999999999999.0.0", "1.0.0-1.2.3", "1.0.0-a.b.c"} {
		f.Add(s, "1.2.3")
		f.Add("1.0.0-alpha.1", s)
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		ab, ok1 := CompareSemver(a, b)
		ba, ok2 := CompareSemver(b, a)
		if ok1 != ok2 || ab != -ba {
			t.Fatalf("%q %q: %d %v, back %d %v", a, b, ab, ok1, ba, ok2)
		}
		if aa, ok := CompareSemver(a, a); ok && aa != 0 {
			t.Fatalf("%q is not equal to itself", a)
		}
	})
}

func FuzzBucket(f *testing.F) {
	f.Add("salt", "user")
	f.Add("", "")
	f.Fuzz(func(t *testing.T, salt, value string) {
		b := Bucket(salt, value)
		if b < 0 || b >= BucketCount || b != Bucket(salt, value) {
			t.Fatalf("bucket %d", b)
		}
		if got, ok := bucketOf(salt, value); ok != (value != "") || (ok && got != b) {
			t.Fatalf("bucketOf = %d %v, Bucket = %d", got, ok, b)
		}
	})
}
