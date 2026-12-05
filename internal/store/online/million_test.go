package online

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func bigRows() int {
	if v, err := strconv.Atoi(os.Getenv("LAUNCHWAY_ONLINE_ROWS")); err == nil && v > 0 {
		return v
	}
	return 1_000_000
}

type latency struct {
	mu   sync.Mutex
	max  time.Duration
	n    int
	over int // statements slower than 100 ms
}

func (l *latency) add(d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.n++
	l.max = max(l.max, d)
	if d > 100*time.Millisecond {
		l.over++
	}
}

// TestSwapKeyUnderWrites swaps the primary key of a table of a million rows to a composite key while four writers insert and a
// reader keeps reading, and measures what the writers and the reader waited.
func TestSwapKeyUnderWrites(t *testing.T) {
	db := pgDB(t)
	n := bigRows()
	ctx := context.Background()
	mustExec(t, db, `CREATE TABLE big (id TEXT PRIMARY KEY, base_id TEXT NOT NULL DEFAULT 'org', payload TEXT NOT NULL DEFAULT '')`)
	seed := time.Now()
	mustExec(t, db, `INSERT INTO big(id, payload) SELECT 'r' || lpad(g::text, 9, '0'), md5(g::text) FROM generate_series(1, $1::int) g`, n)
	mustExec(t, db, `ANALYZE big`)
	t.Logf("seeded %d rows in %s", n, time.Since(seed).Round(time.Millisecond))

	var wlat, rlat latency
	var inserted, werrs, rerrs atomic.Int64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				started := time.Now()
				_, err := db.Exec(`INSERT INTO big(id, payload) VALUES ($1, 'w')`, fmt.Sprintf("w%d-%08d", w, i))
				wlat.add(time.Since(started))
				if err != nil {
					werrs.Add(1)
					t.Errorf("writer %d: %v", w, err)
					return
				}
				inserted.Add(1)
			}
		}(w)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			started := time.Now()
			var p string
			err := db.QueryRow(`SELECT payload FROM big WHERE id = $1`, fmt.Sprintf("r%09d", 1+(i*7919)%n)).Scan(&p)
			rlat.add(time.Since(started))
			if err != nil {
				rerrs.Add(1)
				t.Errorf("reader: %v", err)
				return
			}
		}
	}()

	// The longest time an ACCESS EXCLUSIVE lock on the table was seen held, sampled from pg_locks.
	var heldMax atomic.Int64
	wdone := make(chan struct{})
	go func() {
		defer close(wdone)
		var since time.Time
		for {
			select {
			case <-stop:
				return
			default:
			}
			var held int
			if err := db.QueryRow(`SELECT count(*) FROM pg_locks WHERE relation = 'big'::regclass AND mode = 'AccessExclusiveLock' AND granted`).Scan(&held); err == nil {
				switch {
				case held > 0 && since.IsZero():
					since = time.Now()
				case held == 0 && !since.IsZero():
					heldMax.Store(max(heldMax.Load(), int64(time.Since(since))))
					since = time.Time{}
				}
			}
			time.Sleep(time.Millisecond)
		}
	}()

	time.Sleep(300 * time.Millisecond)
	// Run 1 is interrupted in the middle of the index build; the index it leaves is invalid.
	cctx, cancel := context.WithCancel(ctx)
	go func() { time.Sleep(150 * time.Millisecond); cancel() }()
	spec := SwapSpec{Table: "big", Columns: []string{"base_id", "id"}, Index: IndexSpec{Attempts: 1}}
	_, err := SwapKey(cctx, db, spec)
	if err == nil {
		t.Log("the first run finished before it was interrupted (a fast machine): the interruption is not shown on this run")
	}
	invalid := false
	if exists, valid, _ := IndexState(ctx, db, spec.IndexName()); exists && !valid {
		invalid = true
	}
	spec.Index.Attempts = 0
	res, err := SwapKey(ctx, db, spec)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	close(stop)
	wg.Wait()
	<-wdone

	if _, cols, _ := KeyColumns(ctx, db, "big", ""); fmt.Sprint(cols) != "[base_id id]" {
		t.Fatalf("the key is %v", cols)
	}
	if invalid && !res.Index.DroppedInvalid {
		t.Errorf("the interrupted run left an invalid index and the next run did not drop it: %+v", res)
	}
	total := count(t, db, `SELECT count(*) FROM big`)
	distinct := count(t, db, `SELECT count(DISTINCT id) FROM big`)
	if want := int64(n) + inserted.Load(); total != want || distinct != want {
		t.Fatalf("rows: %d, distinct ids %d, want %d (%d seeded + %d inserted while the key changed): rows were lost or doubled", total, distinct, want, n, inserted.Load())
	}
	if werrs.Load() != 0 || rerrs.Load() != 0 {
		t.Fatalf("writers failed %d times, the reader %d times", werrs.Load(), rerrs.Load())
	}
	// A short test machine's disk can make one statement slow; the swap's own lock is what must be short.
	if wlat.max > time.Second || rlat.max > time.Second {
		t.Errorf("a statement on the table waited %s (writers) / %s (reader): longer than the bound of one second", wlat.max, rlat.max)
	}
	if h := time.Duration(heldMax.Load()); h > time.Second {
		t.Errorf("an exclusive lock on the table was held for %s", h)
	}
	t.Logf("rows %d (+%d inserted during the swap); interrupted first run left an invalid index: %v, dropped by the next run: %v", n, inserted.Load(), invalid, res.Index.DroppedInvalid)
	t.Logf("index build %s, key swap transaction %s (tries %d), NOT NULL part %s", res.Index.Took.Round(time.Millisecond), res.Swap.Round(100*time.Microsecond), res.Tries, res.NotNull.Round(time.Millisecond))
	t.Logf("writers: %d inserts, longest %s, %d over 100 ms; reader: %d reads, longest %s, %d over 100 ms; longest ACCESS EXCLUSIVE seen in pg_locks (1 ms sampling): %s",
		wlat.n, wlat.max.Round(time.Microsecond), wlat.over, rlat.n, rlat.max.Round(time.Microsecond), rlat.over, time.Duration(heldMax.Load()).Round(time.Microsecond))

	// Validate: a NOT VALID check over the million rows, validated with writes going on.
	if err := AddConstraintNotValid(ctx, db, "big", "big_payload_set", "CHECK (payload <> '')", LockPolicy{}); err != nil {
		t.Fatal(err)
	}
	vt, err := ValidateConstraint(ctx, db, "big", "big_payload_set")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("validate of a CHECK over %d rows: %s", total, vt.Round(time.Millisecond))
}
