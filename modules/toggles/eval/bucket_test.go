package eval

import (
	"fmt"
	"math"
	"strconv"
	"testing"
)

// The same salt and value land in the same bucket every time, and the buckets are spread evenly: over 100000 keys each tenth holds
// 10% within a small margin.
func TestBucketingIsStableAndEven(t *testing.T) {
	const n = 100000
	var tenths [10]int
	for i := 0; i < n; i++ {
		v := "user-" + strconv.Itoa(i)
		b := Bucket("checkout", v)
		if b != Bucket("checkout", v) || b < 0 || b >= BucketCount {
			t.Fatalf("bucket of %s: %d", v, b)
		}
		tenths[b/1000]++
	}
	for i, c := range tenths {
		if c < n/10*95/100 || c > n/10*105/100 {
			t.Errorf("tenth %d holds %d of %d", i, c, n)
		}
	}
	if Bucket("a", "x") == Bucket("b", "x") && Bucket("a", "y") == Bucket("b", "y") && Bucket("a", "z") == Bucket("b", "z") {
		t.Error("two salts bucket alike")
	}
}

// A salt and value too long for the stack buffer hash the same as a short one would: the text is salt + "." + value.
func TestBucketOfLongTextAgreesWithBucket(t *testing.T) {
	long := make([]byte, 1000)
	for i := range long {
		long[i] = 'a' + byte(i%26)
	}
	v := string(long)
	got, ok := bucketOf("salt", v)
	if !ok || got != Bucket("salt", v) {
		t.Fatalf("bucketOf = %d %v, Bucket = %d", got, ok, Bucket("salt", v))
	}
}

// Raising a rollout keeps everyone who was in: 5% is inside 25% is inside 50%, and the share that gets the value is close to what was
// asked for.
func TestRolloutGrowthKeepsEveryoneIn(t *testing.T) {
	steps := []int{5, 25, 50, 100}
	in := map[int]map[string]bool{}
	for _, p := range steps {
		in[p] = map[string]bool{}
		rs := rampRuleset(p)
		for i := 0; i < 20000; i++ {
			k := "u" + strconv.Itoa(i)
			if isBool(Evaluate(rs, "f", Context{"key": k}).Value, true) {
				in[p][k] = true
			}
		}
		if got := float64(len(in[p])) / 200; got < float64(p)-1.5 || got > float64(p)+1.5 {
			t.Errorf("%d%% rollout reached %.2f%%", p, got)
		}
	}
	for i := 1; i < len(steps); i++ {
		for k := range in[steps[i-1]] {
			if !in[steps[i]][k] {
				t.Fatalf("%s was in at %d%% and out at %d%%", k, steps[i-1], steps[i])
			}
		}
	}
}

func rampRuleset(pct int) *Ruleset {
	return &Ruleset{Schema: SchemaVersion, Toggles: map[string]Flag{"f": {Key: "f", Type: Boolean, Salt: "f", State: State{On: true, OffValue: false,
		Fallthrough: Serve{Rollout: &Rollout{Buckets: []Share{{Value: true, Weight: pct * 100}, {Value: false, Weight: 10000 - pct*100}}}}}}}}
}

// Explain says which bucket and share decided, and the bucket is the one Bucket gives.
func TestExplainNamesTheBucketAndShare(t *testing.T) {
	rs := rampRuleset(50)
	for _, k := range []string{"user-0", "user-1", "user-2", "user-3"} {
		d := Explain(rs, "f", Context{"key": k})
		want := Bucket("f", k)
		share := 1
		if want < 5000 {
			share = 0
		}
		if d.Bucket != want || d.Share != share || d.Reason != ReasonFallthrough {
			t.Errorf("%s: bucket %d share %d reason %s; want %d %d", k, d.Bucket, d.Share, d.Reason, want, share)
		}
	}
	if d := Explain(rs, "f", Context{}); d.Bucket != -1 || d.Share != -1 || d.Reason != ReasonNoBucketKey || d.Why != WhyUnbucket {
		t.Errorf("no key: %+v", d)
	}
}

// Whatever type the bucketing attribute has, it is hashed as the text that every SDK writes.
func TestBucketTextOfEveryScalar(t *testing.T) {
	cases := []struct {
		v    any
		text string
	}{
		{"abc", "abc"}, {true, "true"}, {false, "false"}, {42, "42"}, {int64(-7), "-7"}, {uint8(9), "9"}, {float32(2), "2"},
		{42.0, "42"}, {1.5, "1.5"}, {-0.25, "-0.25"}, {1234567.5, "1234567.5"}, {1e15, "1000000000000000"}, {1e-5, "0.00001"}, {1e-6, "0.000001"}, {1e-7, "1e-7"},
		{1.5e-7, "1.5e-7"}, {math.Copysign(0, -1), "0"}, {0.1, "0.1"}, {1e20, "100000000000000000000"}, {1e21, "1e+21"}, {1.5e21, "1.5e+21"},
		{-1e21, "-1e+21"}, {123456789012345680000.0, "123456789012345680000"}, {5e-324, "5e-324"}, {1.7976931348623157e308, "1.7976931348623157e+308"},
		{0.000123, "0.000123"}, {100, "100"}, {-7.25, "-7.25"},
	}
	for _, c := range cases {
		got, ok := bucketOf("s", c.v)
		if !ok || got != Bucket("s", c.text) {
			t.Errorf("%v: bucket %d ok %v, want the bucket of %q (%d)", c.v, got, ok, c.text, Bucket("s", c.text))
		}
	}
	for _, v := range []any{nil, "", []any{"a"}, map[string]any{}, struct{}{}, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, ok := bucketOf("s", v); ok {
			t.Errorf("%#v named a bucket", v)
		}
	}
}

func TestPickLaysSharesEndToEnd(t *testing.T) {
	r := &Rollout{Buckets: []Share{{Value: "a", Weight: 100}, {Value: "b", Weight: 0}, {Value: "c", Weight: 9900}}}
	for bucket, want := range map[int]int{0: 0, 99: 0, 100: 2, 9999: 2} {
		if got := r.pick(bucket); got != want {
			t.Errorf("pick(%d) = %d, want %d", bucket, got, want)
		}
	}
	short := &Rollout{Buckets: []Share{{Value: "a", Weight: 10}}}
	if got := short.pick(500); got != 0 {
		t.Errorf("past the last edge the last share serves, got %d", got)
	}
}

func ExampleBucket() {
	fmt.Println(Bucket("rollout-salt", "user-1"))
	// Output: 9178
}

// Strings are bucketed as raw UTF-8 bytes with no normalization: a letter written precomposed and decomposed is two keys.
func TestBucketingDoesNotNormalizeText(t *testing.T) {
	nfc, nfd := "\u00e9", "e\u0301"
	if nfc == nfd || Bucket("s", nfc) == Bucket("s", nfd) {
		t.Errorf("the two spellings of é share a bucket: %d %d", Bucket("s", nfc), Bucket("s", nfd))
	}
}
