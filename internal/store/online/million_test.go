package online

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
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

// lockWait is one session seen waiting for a lock, with what it waited for and who stood in its way.
type lockWait struct {
	Waited    time.Duration
	Event     string // wait_event: relation, extend, transactionid, tuple, virtualxid, ...
	Locktype  string
	Mode      string
	Relation  string
	Query     string
	Blockers  string // each blocker: pid, application_name, state, query
	Migration bool   // some blocker is a connection of the online helpers
}

func (w lockWait) String() string {
	return fmt.Sprintf("waited %s on %s/%s %s %s for [%s]; its statement: %.80q; blocked by: %s", w.Waited.Round(time.Millisecond), w.Event, w.Locktype, w.Mode, w.Relation, map[bool]string{true: "the migration", false: "the application's own sessions"}[w.Migration], w.Query, w.Blockers)
}

// lockWaits samples what PostgreSQL itself says about sessions waiting for a lock: how long (the server's clock, now - query_start, so
// a client that is slow to be scheduled on a starved machine does not show up as a wait), what they wait for (pg_stat_activity's
// wait_event and the ungranted lock in pg_locks) and who blocks them (pg_blocking_pids, with the blocker's application_name). The
// longest wait behind the migration and the longest of any kind are kept apart: the product promises the first is short, and the
// second also holds the test's own writers waiting on each other (a relation extension, a row) on a slow disk.
type lockWaits struct {
	mu        sync.Mutex
	migration lockWait
	other     lockWait
	seen      int
	slow      map[string]time.Duration // what any statement older than 300 ms was waiting on: wait_event_type/wait_event, longest age
}

const lockWaitSQL = `
SELECT extract(epoch FROM clock_timestamp()) * 1000, a.pid || '/' || a.query_start::text,
       coalesce(a.wait_event, ''), coalesce(l.locktype, ''), coalesce(l.mode, ''), coalesce(l.relation::regclass::text, ''), a.query,
       coalesce((SELECT string_agg(b.pid || ' ' || b.application_name || ' ' || b.state || ' ' || left(b.query, 60), '; ')
                 FROM pg_stat_activity b WHERE b.pid = ANY (pg_blocking_pids(a.pid))), ''),
       coalesce((SELECT bool_or(b.application_name = '` + ApplicationName + `') FROM pg_stat_activity b WHERE b.pid = ANY (pg_blocking_pids(a.pid))), false)
FROM pg_stat_activity a LEFT JOIN pg_locks l ON l.pid = a.pid AND NOT l.granted
WHERE a.datname = current_database() AND a.pid <> pg_backend_pid() AND a.wait_event_type = 'Lock' AND a.application_name <> '` + ApplicationName + `'`

func (l *lockWaits) run(db *sql.DB, stop <-chan struct{}) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		// A wait is the time one statement is seen waiting on the same lock in consecutive samples, by the server's clock. (The age of
		// the statement is not the wait: a statement slow on WAL I/O that then waits a moment for a lock is old but did not wait long.)
		type spell struct {
			first float64
			w     lockWait
		}
		open := map[string]*spell{}
		for {
			select {
			case <-stop:
				return
			default:
			}
			l.sampleSlow(db)
			rows, err := db.Query(lockWaitSQL)
			if err == nil {
				now := map[string]*spell{}
				for rows.Next() {
					var at float64
					var stmt string
					var w lockWait
					if rows.Scan(&at, &stmt, &w.Event, &w.Locktype, &w.Mode, &w.Relation, &w.Query, &w.Blockers, &w.Migration) != nil {
						continue
					}
					key := stmt + "/" + w.Event + "/" + w.Locktype + "/" + w.Relation
					sp := open[key]
					if sp == nil {
						sp = &spell{first: at}
					}
					sp.w = w
					sp.w.Waited = time.Duration((at - sp.first) * float64(time.Millisecond))
					now[key] = sp
					l.mu.Lock()
					l.seen++
					if w.Migration && sp.w.Waited >= l.migration.Waited {
						l.migration = sp.w
					}
					if !w.Migration && sp.w.Waited >= l.other.Waited {
						l.other = sp.w
					}
					l.mu.Unlock()
				}
				rows.Close()
				open = now
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()
	return done
}

// sampleSlow notes what every statement of the application that has run for over 300 ms is waiting on, whatever the wait is, so
// that a slow statement that is not a lock wait says what it was (WAL write, data file I/O, a checkpoint, CPU: no wait event).
func (l *lockWaits) sampleSlow(db *sql.DB) {
	rows, err := db.Query(`SELECT coalesce(wait_event_type, 'none') || '/' || coalesce(wait_event, 'none'), extract(epoch FROM clock_timestamp() - query_start) * 1000
		FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid() AND state = 'active'
		AND application_name <> '` + ApplicationName + `' AND clock_timestamp() - query_start > interval '300 ms'`)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var ms float64
		if rows.Scan(&k, &ms) != nil {
			continue
		}
		l.mu.Lock()
		if l.slow == nil {
			l.slow = map[string]time.Duration{}
		}
		l.slow[k] = max(l.slow[k], time.Duration(ms*float64(time.Millisecond)))
		l.mu.Unlock()
	}
}

// slowWaits says what the slow statements were waiting on.
func (l *lockWaits) slowWaits() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.slow) == 0 {
		return "none seen"
	}
	var parts []string
	for k, d := range l.slow {
		parts = append(parts, fmt.Sprintf("%s up to %s", k, d.Round(time.Millisecond)))
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

// longest returns the longest wait behind the migration, the longest wait behind anything else, and the number of waits seen.
func (l *lockWaits) longest() (migration, other lockWait, seen int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.migration, l.other, l.seen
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

	var waits lockWaits
	lwdone := waits.run(db, stop)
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
	<-lwdone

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
	// What the product promises is that no session waits behind a lock the migration holds or asks for for longer than the bound; the
	// attribution is PostgreSQL's (pg_blocking_pids). Waits behind the application's own sessions (the writers on each other, a
	// relation extension on a slow disk) are logged with their attribution, not asserted. The client's wall clock and the 1 ms
	// pg_locks sampling also count scheduling delay, so they are logged too.
	mw, ow, _ := waits.longest()
	if mw.Waited > time.Second {
		t.Errorf("a session waited behind the migration for longer than the bound of one second: %s", mw)
	}
	t.Logf("longest wait behind the migration: %s", mw)
	t.Logf("longest wait behind anything else: %s", ow)
	t.Logf("statements over 300 ms were waiting on: %s", waits.slowWaits())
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

// TestSwapKeyUnderALongReader is the swap on a table of a million rows while a transaction holds a read lock for a few seconds, as a
// dump does: each try waits for the lock, and everything that wants the table queues behind the try. No session may wait behind a
// try for longer than the try's lock timeout, and the swap gets through once the reader is gone.
func TestSwapKeyUnderALongReader(t *testing.T) {
	db := pgDB(t)
	n := bigRows()
	ctx := context.Background()
	mustExec(t, db, `CREATE TABLE big (id TEXT PRIMARY KEY, base_id TEXT NOT NULL DEFAULT 'org', payload TEXT NOT NULL DEFAULT '')`)
	mustExec(t, db, `INSERT INTO big(id, payload) SELECT 'r' || lpad(g::text, 9, '0'), md5(g::text) FROM generate_series(1, $1::int) g`, n)
	const lockTimeout = 150 * time.Millisecond
	spec := SwapSpec{Table: "big", Columns: []string{"base_id", "id"}, Lock: LockPolicy{Timeout: lockTimeout}}
	if _, err := BuildIndex(ctx, db, IndexSpec{Table: "big", Name: spec.IndexName(), Columns: spec.Columns, Unique: true}); err != nil {
		t.Fatal(err)
	}
	reader, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Rollback()
	var c int
	if err := reader.QueryRow(`SELECT count(*) FROM big WHERE id < 'r000000100'`).Scan(&c); err != nil { // ACCESS SHARE until the transaction ends
		t.Fatal(err)
	}
	const held = 3 * time.Second
	go func() { time.Sleep(held); reader.Rollback() }()
	var lat latency
	var failed atomic.Int64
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
				var err error
				if w%2 == 0 {
					_, err = db.Exec(`INSERT INTO big(id, payload) VALUES ($1, 'w')`, fmt.Sprintf("w%d-%08d", w, i))
				} else {
					var p string
					err = db.QueryRow(`SELECT payload FROM big WHERE id = $1`, fmt.Sprintf("r%09d", 1+(i*7919)%n)).Scan(&p)
				}
				lat.add(time.Since(started))
				if err != nil {
					failed.Add(1)
				}
			}
		}(w)
	}
	var waits lockWaits
	wdone := waits.run(db, stop)
	time.Sleep(200 * time.Millisecond)
	started := time.Now()
	res, err := SwapKey(ctx, db, spec)
	took := time.Since(started)
	close(stop)
	wg.Wait()
	<-wdone
	if err != nil {
		t.Fatal(err)
	}
	if failed.Load() != 0 {
		t.Fatalf("%d statements failed", failed.Load())
	}
	// What is bounded is the time a session waits for a LOCK, as PostgreSQL reports it: behind a try for no longer than the try's
	// lock timeout, plus the swap transaction's own work once it has the lock, plus a margin for the server's timers. The client's
	// wall clock (lat.max) also counts the time the test process waited to be scheduled, so it is logged, not asserted.
	mw, ow, seen := waits.longest()
	if bound := lockTimeout + res.Swap + 250*time.Millisecond; mw.Waited > bound {
		t.Errorf("a session waited behind the migration for longer than the try's lock timeout %s plus the swap transaction %s plus a margin (%s): %s", lockTimeout, res.Swap, bound, mw)
	}
	t.Logf("longest wait behind the migration: %s", mw)
	t.Logf("longest wait behind anything else: %s", ow)
	if seen == 0 {
		t.Errorf("no session was ever seen waiting for a lock: the sampler or the scenario is not measuring what it claims")
	}
	if res.Tries < 5 {
		t.Errorf("only %d tries during a read lock held for %s", res.Tries, held)
	}
	t.Logf("a read lock held for %s over %d rows: the swap took %d tries and %s in all, its last transaction %s; PostgreSQL saw a session wait behind the migration at most %s and behind anything else at most %s (%d samples); client wall clock, which includes scheduling: the longest any of %d statements took: %s (%d over 100 ms)",
		held, n, res.Tries, took.Round(time.Millisecond), res.Swap.Round(100*time.Microsecond), mw.Waited.Round(time.Millisecond), ow.Waited.Round(time.Millisecond), seen, lat.n, lat.max.Round(time.Millisecond), lat.over)
}
