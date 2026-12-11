package operate

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// checkCounts says that the counts the operator reads are what counting the jobs of every Organization gives, state by state.
func checkCounts(t *testing.T, w *world, scopes ...tenancy.Scope) View {
	t.Helper()
	var want Stats
	var oldest time.Duration
	for _, s := range scopes {
		st := w.stats(s)
		want.Scheduled += st.Scheduled
		want.Pending += st.Pending
		want.Running += st.Running
		want.Failed += st.Failed
		want.Parked += st.Parked
		oldest = max(oldest, st.OldestReady)
	}
	for {
		folded, err := w.q.FoldCounts(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if folded == 0 {
			break
		}
	}
	got, err := w.q.OperatorView(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got.Scheduled != want.Scheduled || got.Pending != want.Pending || got.Running != want.Running || got.Failed != want.Failed || got.Parked != want.Parked {
		t.Errorf("the operator's counts are %+v, counting the jobs gives %+v", got, want)
	}
	// Both ages are read at their own moment, a little apart.
	if got.OldestReady < oldest || got.OldestReady > oldest+time.Minute {
		t.Errorf("the oldest ready job has waited %s by the counts and %s by counting", got.OldestReady, oldest)
	}
	return got
}

var errMixed = errors.New("a handler that always fails")

// Eight clients enqueue, delay, cancel and retry jobs in eight Organizations while eight workers run them, ten thousand operations
// in all. When they stop, the counts that were kept in the same statements as the changes are what a full count says.
func TestTheCountsEqualAFullCountAfterTenThousandMixedOperationsUnderEightWorkers(t *testing.T) {
	var runs atomic.Int64
	w := newWorldIn(t, wall.Pool{MaxConns: 40}, func(w *world) {
		register(t, w, "ok", noteHandler(&runs), KindOptions{})
		register(t, w, "bad", func(context.Context, tenancy.Tx, Lease, []byte) error { return errMixed }, KindOptions{})
	}, func(c *Config) {
		c.StateClock = nil
		c.Concurrency = 8
		c.Poll = 5 * time.Millisecond
		c.Retry = Retry{Base: time.Millisecond, Limit: 2 * time.Millisecond}
	})
	const orgs, clients, each = 8, 8, 1250
	scopes := make([]tenancy.Scope, orgs)
	for i := range scopes {
		scopes[i] = w.org("count-" + strconv.Itoa(i))
	}
	r, err := w.q.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var tasks []*spawn.Task
	for c := range clients {
		tasks = append(tasks, spawn.Go(t.Context(), "client-"+strconv.Itoa(c), func(ctx context.Context) error {
			return mixedOperations(ctx, w, scopes, c, each)
		}))
	}
	for _, task := range tasks {
		if err = task.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if err = r.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	v := checkCounts(t, w, scopes...)
	t.Logf("after %d operations: %+v, %d runs", clients*each, v, runs.Load())
	if v.Failed == 0 || v.Scheduled == 0 || v.Pending+v.Running == 0 {
		t.Errorf("the operations did not reach every state: %+v", v)
	}
}

// xorshift is the next of a sequence of numbers that looks random and is the same in every run.
func xorshift(seed uint64) uint64 {
	seed ^= seed << 13
	seed ^= seed >> 7
	return seed ^ seed<<17
}

// mixedOperations does n operations for one client: each of the Organizations gets jobs that succeed, fail for good, wait for an hour,
// share a key, are cancelled, or are put back after they failed.
func mixedOperations(ctx context.Context, w *world, scopes []tenancy.Scope, client, n int) error {
	seed := uint64(88172645463325252)
	for range client {
		seed = xorshift(seed)
	}
	var made []JobID
	for i := range n {
		seed = xorshift(seed)
		scope := scopes[int(seed>>8)%len(scopes)]
		err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			switch seed % 8 {
			case 0, 6:
				id, err := w.q.Enqueue(ctx, tx, scope, "ok", i)
				made = append(made, id)
				return err
			case 1:
				_, err := w.q.Enqueue(ctx, tx, scope, "bad", i, MaxAttempts(1))
				return err
			case 2:
				_, err := w.q.Enqueue(ctx, tx, scope, "ok", i, Delay(time.Hour))
				return err
			case 3:
				_, err := w.q.Enqueue(ctx, tx, scope, "ok", i, DedupKey("k"+strconv.Itoa(int(seed>>20)%5)), Delay(time.Hour))
				return err
			case 4:
				if len(made) == 0 {
					return nil
				}
				_, err := w.q.Cancel(ctx, tx, scope, made[len(made)-1])
				made = made[:len(made)-1]
				return err
			case 5:
				stuck, err := w.q.Stuck(ctx, tx, scope, uuid.Nil, 3)
				if err != nil || len(stuck) == 0 {
					return err
				}
				_, err = w.q.Retry(ctx, tx, scope, stuck[0].ID)
				return err
			default:
				_, err := w.q.EnqueueMany(ctx, tx, scope, "ok", []any{i, i + 1, i + 2})
				return err
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Reading the counts reads the table of counts and never the jobs: no scan of the jobs table, from beginning to end or by an index.
func TestReadingTheCountsNeverTouchesTheJobsTable(t *testing.T) {
	w := newWorld(t, nil, nil)
	testlib.Analyze(t, w.url, "kernel.job_counts")
	plan := testlib.ExplainGeneric(t, w.url, testlib.GeneratedQuery(t, "kernel/jobs/internal/claimdb", "operatorView"), "NULL::timestamptz")
	t.Logf("indexes %v, seq scans %v", plan.Indexes, plan.SeqScans)
	for _, table := range plan.SeqScans {
		if table != "kernel.job_counts" && table != "job_counts" && table != "kernel.job_count_changes" && table != "job_count_changes" {
			t.Errorf("the counts are read by reading %s from beginning to end", table)
		}
	}
	if len(plan.SeqScans) == 0 && len(plan.Indexes) == 0 {
		t.Error("the plan reads nothing: the test looks at no table")
	}
	for _, index := range plan.Indexes {
		if strings.HasPrefix(index, "jobs_") {
			t.Errorf("the counts are read through %s, an index of the jobs", index)
		}
	}
}
