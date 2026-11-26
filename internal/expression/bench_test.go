package expression

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A push as a forge sends it, about two kilobytes, with the parts that differ from one event to the next.
func pushEvent(n int) []byte {
	return []byte(fmt.Sprintf(`{"ref":"refs/heads/main","before":"%040d","after":"%040d","repository":{"full_name":"acme/app-%d","default_branch":"main","private":false,"owner":{"login":"acme"}},
	"pusher":{"name":"dev","email":"dev@example.test"},"sender":{"login":"dev","id":%d,"type":"User"},
	"head_commit":{"id":"%040d","message":"Fix the build\n\n%s","timestamp":"2026-11-26T10:00:00Z","author":{"name":"Dev One","email":"dev@example.test"}},
	"commits":[{"id":"%040d","added":["a.go"],"modified":["b.go","c.go"],"removed":[]},{"id":"%040d","added":[],"modified":["d.go"],"removed":["e.go"]}],"labels":["ship","docs"]}`,
		n-1, n, n%50, n, n, strings.Repeat("long commit text ", 40), n, n+1))
}

// BenchmarkWebhookEvents is the load of a busy installation: distinct webhook events, each judged by a filter (CEL)
// and worked into two inputs and a dedupe key (expr), for 50 projects at once on every processor. It reports the
// events a second and the slowest hundredth of the events, and fails if any event is refused as busy.
func BenchmarkWebhookEvents(b *testing.B) {
	const projects = 50
	type def struct {
		filter *Decision
		inputs []*Value
		key    *Value
	}
	defs := make([]def, projects)
	for p := range defs {
		f, err := CompileDecision(EventEnv, fmt.Sprintf(`begins(at(body, "ref"), "refs/heads/") && at(body, "repository.default_branch") == "main" && at(body, "repository.full_name") != "acme/none-%d" && !oneOf(at(body, "sender.type"), ["Bot"])`, p))
		if err != nil {
			b.Fatal(err)
		}
		in1, err := CompileValue(EventEnv, `at(body, "after")`)
		if err != nil {
			b.Fatal(err)
		}
		in2, err := CompileValue(EventEnv, fmt.Sprintf(`upper(trim(at(body, "repository.full_name"))) + "-%d/" + join(at(body, "labels"), ",")`, p))
		if err != nil {
			b.Fatal(err)
		}
		key, err := CompileValue(EventEnv, fmt.Sprintf(`at(body, "repository.full_name") + "@" + at(body, "after") + "#%d"`, p))
		if err != nil {
			b.Fatal(err)
		}
		defs[p] = def{f, []*Value{in1, in2}, key}
	}
	var seq, failed atomic.Int64
	var mu sync.Mutex
	var all []time.Duration
	b.ReportAllocs()
	b.ResetTimer()
	start := time.Now()
	b.RunParallel(func(pb *testing.PB) {
		var mine []time.Duration
		for pb.Next() {
			n := int(seq.Add(1))
			p := n % projects
			t0 := time.Now()
			ctx := WithOwner(context.Background(), fmt.Sprintf("project-%d", p))
			body, err := ParseBody(pushEvent(n))
			if err == nil {
				vars := map[string]any{"body": body, "headers": map[string]any{"X-Event": "push"}, "source": "hooks"}
				var ok bool
				if ok, err = defs[p].filter.Evaluate(ctx, vars); err == nil && ok {
					for _, in := range defs[p].inputs {
						if _, err = in.Text(ctx, vars); err != nil {
							break
						}
					}
					if err == nil {
						_, err = defs[p].key.Text(ctx, vars)
					}
				} else if err == nil {
					err = errors.New("the filter was false for a push to main")
				}
			}
			if err != nil {
				failed.Add(1)
				b.Error(err)
				return
			}
			mine = append(mine, time.Since(t0))
		}
		mu.Lock()
		all = append(all, mine...)
		mu.Unlock()
	})
	elapsed := time.Since(start)
	if failed.Load() > 0 {
		b.Fatalf("%d events failed", failed.Load())
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	b.ReportMetric(float64(len(all))/elapsed.Seconds(), "events/s")
	b.ReportMetric(float64(all[len(all)*99/100].Microseconds()), "p99-µs")
}
