package api_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

type fixedLimiter struct{ d api.RateDecision }

func (f fixedLimiter) Allow(_ context.Context, key api.RateKey) api.RateDecision {
	if key.Address != "" {
		return api.RateDecision{Allowed: true}
	}
	return f.d
}

func TestTheTokenBucketGivesABurstThenARateAndSaysWhenToComeBack(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	l := api.NewTokenBucket(clk, api.BucketConfig{Caller: api.Bucket{PerSecond: 1, Burst: 2}, Organization: api.Bucket{PerSecond: 10, Burst: 3}, MaxKeys: 2})
	a := api.RateKey{Caller: "a"}
	for i := range 2 {
		if !l.Allow(t.Context(), a).Allowed {
			t.Fatalf("request %d of the burst was refused", i+1)
		}
	}
	d := l.Allow(t.Context(), a)
	if d.Allowed || d.RetryAfter <= 0 || d.RetryAfter > time.Second {
		t.Errorf("past the burst: %+v", d)
	}
	clk.Advance(time.Second)
	if !l.Allow(t.Context(), a).Allowed {
		t.Error("a token that was earned was refused")
	}
	if l.Allow(t.Context(), a).Allowed {
		t.Error("only one token was earned")
	}
}

func TestTheBucketOfAnOrganizationIsSharedByItsCallersAndSeparateFromTheirs(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	l := api.NewTokenBucket(clk, api.BucketConfig{Caller: api.Bucket{PerSecond: 1, Burst: 1}, Organization: api.Bucket{PerSecond: 1, Burst: 2}, MaxKeys: 10})
	if !l.Allow(t.Context(), api.RateKey{Caller: "a", Organization: "o"}).Allowed || !l.Allow(t.Context(), api.RateKey{Caller: "b", Organization: "o"}).Allowed {
		t.Fatal("the Organization's burst was refused")
	}
	if l.Allow(t.Context(), api.RateKey{Caller: "c", Organization: "o"}).Allowed {
		t.Error("a third caller of the Organization was allowed past its burst")
	}
	if !l.Allow(t.Context(), api.RateKey{Caller: "a"}).Allowed {
		t.Error("the caller's own bucket was spent by the Organization's")
	}
}

// The limiter keeps a table of its own for each kind of key, so a key that was never seen is not made to wait for the doings of
// others, and a key that is busy is never forgotten (which would hand it a fresh burst). This is the sequence that found it, at a
// small size, for each kind of key.
func TestAKeyThatWasNeverSeenIsNeverMadeToWaitForOthersWhateverTheKind(t *testing.T) {
	kinds := []struct {
		name string
		key  func(string) api.RateKey
	}{
		{"address", func(n string) api.RateKey { return api.RateKey{Address: n} }},
		{"refused credential", func(n string) api.RateKey { return api.RateKey{Address: n, Failed: true, Credential: "c"} }},
		{"refused address", func(n string) api.RateKey { return api.RateKey{Address: n, Failed: true} }},
		{"caller", func(n string) api.RateKey { return api.RateKey{Caller: n} }},
		{"organization", func(n string) api.RateKey { return api.RateKey{Organization: n} }},
	}
	b := api.Bucket{PerSecond: 0.5, Burst: 3}
	for _, k := range kinds {
		t.Run(k.name, func(t *testing.T) {
			clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
			l := api.NewTokenBucket(clk, api.BucketConfig{Caller: b, Organization: b, Address: b, AuthFailure: b, AuthFailureAddress: b, MaxKeys: 64})
			for range 3 {
				l.Allow(t.Context(), k.key("noisy"))
			}
			if l.Allow(t.Context(), k.key("noisy")).Allowed {
				t.Fatal("the noisy key was not limited after its burst")
			}
			// Many other keys of the kind come, so many that every shard is full. The table is as small as it can be, so some are
			// turned away, and never for longer than their own window; none is made to wait for the noisy key's sake past that.
			for i := range 2000 {
				name := "other-" + strconv.Itoa(i)
				if d := l.Allow(t.Context(), k.key(name)); !d.Allowed && d.RetryAfter > 6*time.Second {
					t.Fatalf("a key that was never seen waited %v for %d, past its window of 6s", d.RetryAfter, i)
				}
			}
			// Asking about a key that was never seen costs it nothing, however full the table is.
			peek := k.key("never-seen")
			peek.Peek = true
			if !l.Allow(t.Context(), peek).Allowed {
				t.Error("a question about a key that was never seen was refused")
			}
			// The noisy key is still owing, as it was: it did not get a fresh burst by being pushed out.
			if l.Allow(t.Context(), k.key("noisy")).Allowed {
				t.Error("the noisy key was handed a burst after the others came")
			}
			// And a key that was never seen, in a table that may be full, waits at most its own window.
			if d := l.Allow(t.Context(), k.key("newcomer")); !d.Allowed && d.RetryAfter > 6*time.Second {
				t.Errorf("a newcomer was told to wait %v, longer than its own window of 6s", d.RetryAfter)
			}
			// Time passes: whatever was limited is free again and a newcomer is let in.
			clk.Advance(time.Minute)
			if !l.Allow(t.Context(), k.key("newcomer-2")).Allowed || !l.Allow(t.Context(), k.key("noisy")).Allowed {
				t.Error("keys were still refused a minute later")
			}
		})
	}
}

// A kind of key cannot take room or time from another: a table of addresses full of keys that owe time does not touch callers.
func TestAFullTableOfOneKindDoesNotTouchAnother(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	slow := api.Bucket{PerSecond: 0.01, Burst: 1}
	l := api.NewTokenBucket(clk, api.BucketConfig{Address: slow, Caller: api.Bucket{PerSecond: 1, Burst: 1}, MaxKeys: 6400})
	refused := 0
	for i := range 50000 {
		if !l.Allow(t.Context(), api.RateKey{Address: "a" + strconv.Itoa(i)}).Allowed {
			refused++
		}
	}
	if refused == 0 {
		t.Fatal("the table of addresses never filled, so the test shows nothing")
	}
	for i := range 20 {
		if d := l.Allow(t.Context(), api.RateKey{Caller: "c" + strconv.Itoa(i)}); !d.Allowed {
			t.Fatalf("a caller was refused because addresses filled their table: key %d", i)
		}
	}
}

// A key that owes nothing costs nothing to forget, and a key that owes time is kept: the table holds at most MaxKeys.
func TestOnlyAKeyThatOwesNothingIsForgottenAndTheTableIsBounded(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	l := api.NewTokenBucket(clk, api.BucketConfig{Caller: api.Bucket{PerSecond: 1, Burst: 1}, MaxKeys: 64})
	for i := range 64 {
		l.Allow(t.Context(), api.RateKey{Caller: "k" + strconv.Itoa(i)})
	}
	clk.Advance(time.Hour)
	for i := range 6400 {
		if !l.Allow(t.Context(), api.RateKey{Caller: "n" + strconv.Itoa(i)}).Allowed {
			// A shard may be full of keys of this second: only they are refused, and the table never grows past its bound.
			clk.Advance(2 * time.Second)
		}
	}
	size, ok := l.(interface{ Size() int })
	if !ok {
		t.Fatal("the limiter does not say how many keys it holds")
	}
	if n := size.Size(); n > 64 {
		t.Errorf("the table holds %d keys, bound is 64", n)
	}
}

func TestACallCostsABoundedNumberOfStepsHoweverManyKeysAreTracked(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	l := api.NewTokenBucket(clk, api.BucketConfig{Caller: api.Bucket{PerSecond: 1, Burst: 1}, MaxKeys: 1000})
	counter, ok := l.(interface{ Work() uint64 })
	if !ok {
		t.Fatal("the default limiter does not report its work")
	}
	var worst, best float64
	for _, keys := range []int{20000, 200000} {
		before := counter.Work()
		for i := range keys {
			l.Allow(t.Context(), api.RateKey{Caller: "key-" + strconv.Itoa(i)})
		}
		per := float64(counter.Work()-before) / float64(keys)
		worst = max(worst, per)
		if best == 0 || per < best {
			best = per
		}
	}
	// Every new key is one lookup, one insertion and a look at no more than eight keys to find one to forget, whatever the table
	// holds: a bounded number of steps, and the same at 2,000 keys as at 200,000.
	if worst > 32 || worst > best*1.5 {
		t.Errorf("a call took %.1f steps at worst and %.1f at best: the work grows with the table", worst, best)
	}
}

func TestALimiterThatRefusesIsAnsweredWith429AndRetryAfter(t *testing.T) {
	w := newWorld(t, options{limiter: fixedLimiter{d: api.RateDecision{Allowed: false, RetryAfter: 2500 * time.Millisecond}}})
	got := w.do("GET", whoamiPath, "alice", "")
	if got.status != 429 || got.code(t) != "rate_limited" || got.header.Get("Retry-After") != "3" {
		t.Errorf("%d %s %v", got.status, got.body, got.header)
	}
	if got = w.do("GET", "/v1/health", "", ""); got.status != 200 {
		t.Errorf("a route with no caller is not limited per caller: %d", got.status)
	}
}

func TestStreamsAreCountedPerCallerAndPerOrganizationAndGivenBack(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	l, ok := api.NewTokenBucket(clk, api.BucketConfig{StreamsPerCaller: 2, StreamsPerOrganization: 3, MaxKeys: 10}).(api.StreamLimiter)
	if !ok {
		t.Fatal("the default limiter does not cap streams")
	}
	caller, org := api.RateKey{Caller: "a"}, api.RateKey{Caller: "a", Organization: "o"}
	r1, d1 := l.AcquireStream(t.Context(), caller)
	r2, d2 := l.AcquireStream(t.Context(), caller)
	_, d3 := l.AcquireStream(t.Context(), caller)
	if !d1.Allowed || !d2.Allowed || d3.Allowed || d3.RetryAfter <= 0 {
		t.Fatalf("the cap of a caller: %+v %+v %+v", d1, d2, d3)
	}
	r1()
	r1()
	if _, d := l.AcquireStream(t.Context(), caller); !d.Allowed {
		t.Error("a slot that was given back was not free")
	}
	if _, d := l.AcquireStream(t.Context(), caller); d.Allowed {
		t.Error("a slot given back twice was counted twice")
	}
	r2()
	for i := range 3 {
		if _, d := l.AcquireStream(t.Context(), org); !d.Allowed {
			t.Fatalf("stream %d of the Organization was refused", i+1)
		}
	}
	if _, d := l.AcquireStream(t.Context(), org); d.Allowed {
		t.Error("a fourth stream of the Organization was allowed")
	}
	free, ok := api.NewTokenBucket(clk, api.BucketConfig{}).(api.StreamLimiter)
	if !ok {
		t.Fatal("the default limiter does not cap streams")
	}
	if _, d := free.AcquireStream(t.Context(), caller); !d.Allowed {
		t.Error("a limiter with no cap refused a stream")
	}
}
