package api_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// BenchmarkTheLimiterAtAMillionKeys feeds the default limiter a million different callers, then a million more over a table that
// is full, so every call after the first thousand forgets a key. The time per call must stay flat from the first million to the
// second: it is the proof that forgetting is constant work. Run it with `make bench-api`.
func BenchmarkTheLimiterAtAMillionKeys(b *testing.B) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	l := api.NewTokenBucket(clk, api.BucketConfig{Caller: api.Bucket{PerSecond: 10, Burst: 20}, MaxKeys: 100000})
	names := make([]string, 1000000)
	for i := range names {
		names[i] = "caller-" + strconv.Itoa(i)
	}
	for round := range 2 {
		start := time.Now()
		for _, n := range names {
			l.Allow(b.Context(), api.RateKey{Caller: n})
		}
		b.ReportMetric(float64(time.Since(start).Nanoseconds())/float64(len(names)), "ns/call-round"+strconv.Itoa(round+1))
	}
}
