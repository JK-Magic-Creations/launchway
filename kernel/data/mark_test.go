package data_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// markOf reads the mark of the tables behind the wall the transaction wrote, as the end of a unit of work reads it, sorted.
func markOf(t *testing.T, tx pgx.Tx) []string {
	t.Helper()
	var mark string
	if err := tx.QueryRow(t.Context(), "SELECT coalesce(current_setting($1, true), '')", data.UnitWrittenSetting).Scan(&mark); err != nil {
		t.Fatal(err)
	}
	if mark == "" {
		return nil
	}
	tables := strings.Split(mark, ",")
	slices.Sort(tables)
	return tables
}

// inOrg runs fn in a transaction of the pool bound to org, and rolls it back unless keep.
func inOrg(t *testing.T, pool *pgxpool.Pool, org uuid.UUID, keep bool, fn func(tx pgx.Tx)) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(t, tx) // a test that stops early leaves no connection held
	if _, err = tx.Exec(t.Context(), "SELECT set_config($1, $2, true)", data.OrgSetting, org.String()); err != nil {
		t.Fatal(err)
	}
	fn(tx)
	if !keep {
		return // the deferred rollback ends it
	}
	if err = tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func must(t *testing.T, tx pgx.Tx, sql string, args ...any) {
	t.Helper()
	if _, err := tx.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// A statement that writes a row of a table behind the wall marks its transaction with the table, whatever reached it: a
// statement that names it, a cascade, a partition written through its parent or directly (named by the root), COPY. A statement
// that wrote no row, a read, and a write rolled back to a save point leave no mark.
func TestAWriteBehindTheWallMarksItsTransaction(t *testing.T) {
	pool := testlib.Database(t, probe("mark"))
	org, note := uuid.New(), uuid.New()
	at := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	inOrg(t, pool, org, true, func(tx pgx.Tx) {
		must(t, tx, "INSERT INTO probe.notes (org_id, id, body) VALUES ($1, $2, 'kept')", org, note)
		must(t, tx, "INSERT INTO probe.tags (org_id, id, note_id) VALUES ($1, $2, $3)", org, uuid.New(), note)
	})
	for name, c := range map[string]struct {
		write func(tx pgx.Tx)
		want  []string
	}{
		"an insert": {func(tx pgx.Tx) {
			must(t, tx, "INSERT INTO probe.notes (org_id, id, body) VALUES ($1, $2, 'x')", org, uuid.New())
		}, []string{"probe.notes"}},
		"an update of a row that changes no value": {func(tx pgx.Tx) { must(t, tx, "UPDATE probe.notes SET body = 'kept' WHERE id = $1", note) }, []string{"probe.notes"}},
		"an update of no row":                      {func(tx pgx.Tx) { must(t, tx, "UPDATE probe.notes SET body = 'x' WHERE id = $1", uuid.New()) }, nil},
		"a delete that cascades":                   {func(tx pgx.Tx) { must(t, tx, "DELETE FROM probe.notes WHERE id = $1", note) }, []string{"probe.notes", "probe.tags"}},
		"a read":                                   {func(tx pgx.Tx) { must(t, tx, "SELECT count(*) FROM probe.notes") }, nil},
		"a partition through its parent": {func(tx pgx.Tx) {
			must(t, tx, "INSERT INTO probe.events (org_id, id, at) VALUES ($1, $2, $3)", org, uuid.New(), at)
		}, []string{"probe.events"}},
		"a partition directly": {func(tx pgx.Tx) {
			must(t, tx, "INSERT INTO probe.events_2026 (org_id, id, at) VALUES ($1, $2, $3)", org, uuid.New(), at)
		}, []string{"probe.events"}},
		"a write rolled back to a save point": {func(tx pgx.Tx) {
			must(t, tx, "SAVEPOINT a")
			must(t, tx, "INSERT INTO probe.notes (org_id, id, body) VALUES ($1, $2, 'x')", org, uuid.New())
			must(t, tx, "ROLLBACK TO SAVEPOINT a")
		}, nil},
		"a write kept past a save point": {func(tx pgx.Tx) {
			must(t, tx, "SAVEPOINT a")
			must(t, tx, "INSERT INTO probe.events (org_id, id, at) VALUES ($1, $2, $3)", org, uuid.New(), at)
			must(t, tx, "RELEASE SAVEPOINT a")
			must(t, tx, "INSERT INTO probe.notes (org_id, id, body) VALUES ($1, $2, 'x')", org, uuid.New())
		}, []string{"probe.events", "probe.notes"}},
	} {
		inOrg(t, pool, org, false, func(tx pgx.Tx) {
			c.write(tx)
			if got := markOf(t, tx); !slices.Equal(got, c.want) {
				t.Errorf("%s: marked %v, want %v", name, got, c.want)
			}
		})
	}
}

// COPY into a table behind the wall is refused, for the application login and the owner alike (row-level security does not
// allow it, and the wall forces it on the owner): no write reaches such a table by COPY, marked or not.
func TestCopyIntoATableBehindTheWallIsRefused(t *testing.T) {
	for name, pool := range map[string]*pgxpool.Pool{"application": testlib.Database(t, probe("mark")), "owner": testlib.OwnerPool(t, probe("mark"))} {
		org := uuid.New()
		inOrg(t, pool, org, false, func(tx pgx.Tx) {
			rows := [][]any{{org, uuid.New(), "copied"}}
			if _, err := tx.CopyFrom(t.Context(), pgx.Identifier{"probe", "notes"}, []string{"org_id", "id", "body"}, pgx.CopyFromRows(rows)); err == nil {
				t.Errorf("the %s login copied into a table behind the wall", name)
			}
		})
	}
}

// A truncation marks its transaction too, of the parent and of a partition alike; only the owner login may truncate.
func TestATruncationMarksItsTransaction(t *testing.T) {
	owner := testlib.OwnerPool(t, probe("mark"))
	for _, table := range []string{"probe.events", "probe.events_2026", "probe.tags"} {
		inOrg(t, owner, uuid.New(), false, func(tx pgx.Tx) {
			must(t, tx, "TRUNCATE "+table+" CASCADE")
			if got := markOf(t, tx); len(got) == 0 || !strings.HasPrefix(table, got[0]) {
				t.Errorf("a truncation of %s: marked %v", table, got)
			}
		})
	}
}

// The mark lives as long as its transaction: the next transaction on the same connection, after a commit or a rollback, starts
// with none.
func TestTheMarkEndsWithItsTransaction(t *testing.T) {
	cfg, err := pgxpool.ParseConfig(testlib.DatabaseURL(t, probe("mark")))
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	org := uuid.New()
	var pids []uint32
	for _, keep := range []bool{true, false} {
		inOrg(t, pool, org, keep, func(tx pgx.Tx) {
			must(t, tx, "INSERT INTO probe.notes (org_id, id, body) VALUES ($1, $2, 'x')", org, uuid.New())
			pids = append(pids, tx.Conn().PgConn().PID())
		})
		inOrg(t, pool, org, false, func(tx pgx.Tx) {
			pids = append(pids, tx.Conn().PgConn().PID())
			if got := markOf(t, tx); got != nil {
				t.Errorf("after a transaction that ended (kept %v), the next on the connection is marked %v", keep, got)
			}
		})
	}
	if len(slices.Compact(slices.Clone(pids))) != 1 {
		t.Errorf("the transactions ran on connections %v, not on one", pids)
	}
}

// The application login cannot silence the mark: it cannot turn a trigger off, drop it, run the database as a replica (which
// skips triggers), or call the function of the mark but as a trigger.
func TestTheApplicationLoginCannotSilenceTheMark(t *testing.T) {
	pool := testlib.Database(t, probe("mark"))
	for name, sql := range map[string]string{
		"turn a trigger off": "ALTER TABLE probe.notes DISABLE TRIGGER unit_written_insert",
		"turn all off":       "ALTER TABLE probe.notes DISABLE TRIGGER ALL",
		"drop a trigger":     "DROP TRIGGER unit_written_insert ON probe.notes",
		"run as a replica":   "SET LOCAL session_replication_role = replica",
		"call the function":  "SELECT kernel.unit_written()",
	} {
		inOrg(t, pool, uuid.New(), false, func(tx pgx.Tx) {
			must(t, tx, "SAVEPOINT a")
			if _, err := tx.Exec(t.Context(), sql); err == nil {
				t.Errorf("the application login could %s", name)
			}
			must(t, tx, "ROLLBACK TO SAVEPOINT a")
		})
	}
}

// BenchmarkTheMarkOfAWrite measures what the mark costs a statement that writes a table behind the wall, on the server, where
// the trigger runs: a block of the server's own language runs a thousand one-row inserts, a thousand one-row updates, or one
// insert of a thousand rows, once with the table's triggers of the mark and once with them turned off, each in a transaction
// of the owner (in the benchmark's own database) that is rolled back, the two alternating. Only the block is timed. The metrics
// are the time of a statement each way and the difference, the cost of the mark, in microseconds; a read fires no trigger.
func BenchmarkTheMarkOfAWrite(b *testing.B) {
	url := testlib.DatabaseURL(b, probe("mark"))
	cfg, err := pgxpool.ParseConfig(testlib.OwnerURL(b, url))
	if err != nil {
		b.Fatal(err)
	}
	cfg.MaxConns = 1
	owner, err := pgxpool.NewWithConfig(b.Context(), cfg)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(owner.Close)
	org := uuid.New()
	rows := fmt.Sprintf("INSERT INTO probe.notes (org_id, id, body) SELECT '%s', gen_random_uuid(), 'x' FROM generate_series(1, 1000)", org)
	kinds := []struct {
		name       string
		setup      string
		block      string
		statements int
	}{
		{"insert", "", fmt.Sprintf("DO $b$ BEGIN FOR i IN 1..1000 LOOP INSERT INTO probe.notes (org_id, id, body) VALUES ('%s', gen_random_uuid(), 'x'); END LOOP; END $b$", org), 1000},
		{"update", rows, fmt.Sprintf("DO $b$ DECLARE r record; BEGIN FOR r IN SELECT id FROM probe.notes WHERE org_id = '%[1]s' LOOP UPDATE probe.notes SET body = 'y' WHERE org_id = '%[1]s' AND id = r.id; END LOOP; END $b$", org), 1000},
		{"insert-1000-rows", "", "DO $b$ BEGIN " + rows + "; END $b$", 1},
	}
	run := func(kind int, marked bool) time.Duration {
		tx, err := owner.Begin(b.Context())
		if err != nil {
			b.Fatal(err)
		}
		defer rollback(b, tx)
		must := func(sql string) {
			if _, err := tx.Exec(b.Context(), sql); err != nil {
				b.Fatal(err)
			}
		}
		if _, err := tx.Exec(b.Context(), "SELECT set_config($1, $2, true)", data.OrgSetting, org.String()); err != nil {
			b.Fatal(err)
		}
		if !marked {
			for _, event := range []string{"insert", "update", "delete", "truncate"} {
				must("ALTER TABLE probe.notes DISABLE TRIGGER unit_written_" + event)
			}
		}
		if kinds[kind].setup != "" {
			must(kinds[kind].setup)
		}
		start := time.Now()
		must(kinds[kind].block)
		return time.Since(start)
	}
	for k := range kinds {
		b.Run(kinds[k].name, func(b *testing.B) {
			var with, without time.Duration
			n := 0
			for b.Loop() {
				with += run(k, true)
				without += run(k, false)
				n++
			}
			per := func(d time.Duration) float64 { return float64(d.Nanoseconds()) / 1e3 / float64(n*kinds[k].statements) }
			b.ReportMetric(per(with), "marked-us/stmt")
			b.ReportMetric(per(without), "unmarked-us/stmt")
			b.ReportMetric(per(with-without), "mark-us/stmt")
		})
	}
}

// BenchmarkTheReadOfTheMark measures the statement of the end check against a statement of the same shape that reads nothing,
// both sent by one client and by 32 at once, each in a transaction of its own that wrote a row behind the wall and is rolled back: the
// difference is what reading the mark costs beyond the round trip every statement pays. The 50th and 99th percentiles of each
// are reported, in microseconds.
func BenchmarkTheReadOfTheMark(b *testing.B) {
	for _, clients := range []int32{1, 32} {
		b.Run(fmt.Sprintf("clients=%d", clients), func(b *testing.B) { readTheMark(b, clients) })
	}
}

// readTheMark is BenchmarkTheReadOfTheMark with the number of clients given.
func readTheMark(b *testing.B, clients int32) {
	cfg, err := pgxpool.ParseConfig(testlib.DatabaseURL(b, probe("mark")))
	if err != nil {
		b.Fatal(err)
	}
	cfg.MaxConns = clients
	pool, err := pgxpool.NewWithConfig(b.Context(), cfg)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(pool.Close)
	m := &markReads{pool: pool, org: uuid.New(), total: int64(b.N)}
	b.ResetTimer()
	tasks := make([]*spawn.Task, clients)
	for i := range tasks {
		tasks[i] = spawn.Go(b.Context(), "client", m.client)
	}
	for _, task := range tasks {
		if err := task.Wait(b.Context()); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	for name, d := range map[string][]time.Duration{"mark": m.mark, "bare": m.bare} {
		slices.Sort(d)
		if len(d) > 0 {
			b.ReportMetric(float64(d[len(d)/2].Nanoseconds())/1e3, name+"-p50-us")
			b.ReportMetric(float64(d[len(d)*99/100].Nanoseconds())/1e3, name+"-p99-us")
		}
	}
}

// markReads is the work of the clients of BenchmarkTheReadOfTheMark: total transactions between them, and the times of the
// two statements of each.
type markReads struct {
	pool       *pgxpool.Pool
	org        uuid.UUID
	total      int64
	next       atomic.Int64
	mu         sync.Mutex
	mark, bare []time.Duration
}

// client runs transactions until total have run.
func (m *markReads) client(ctx context.Context) error {
	var mark, bare []time.Duration
	defer func() {
		m.mu.Lock()
		m.mark, m.bare = append(m.mark, mark...), append(m.bare, bare...)
		m.mu.Unlock()
	}()
	for m.next.Add(1) <= m.total {
		took, err := m.one(ctx)
		if err != nil {
			return err
		}
		mark, bare = append(mark, took[0]), append(bare, took[1])
	}
	return nil
}

// one runs one transaction: a write behind the wall, then the statement of the check and the bare one, each timed.
func (m *markReads) one(ctx context.Context) (took [2]time.Duration, err error) {
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return took, err
	}
	defer func() {
		if rerr := tx.Rollback(ctx); err == nil {
			err = rerr
		}
	}()
	if _, err = tx.Exec(ctx, "SELECT set_config($1, $2, true)", data.OrgSetting, m.org.String()); err != nil {
		return took, err
	}
	if _, err = tx.Exec(ctx, "INSERT INTO probe.notes (org_id, id, body) VALUES ($1, $2, 'x')", m.org, uuid.New()); err != nil {
		return took, err
	}
	for i, sql := range []string{"SELECT coalesce(current_setting($1, true), '')::text", "SELECT coalesce($1::text, '')::text"} {
		var got string
		start := time.Now()
		if err = tx.QueryRow(ctx, sql, data.UnitWrittenSetting).Scan(&got); err != nil {
			return took, err
		}
		took[i] = time.Since(start)
	}
	return took, nil
}

// rollback ends tx for a deferred call: a transaction that already ended is no error.
func rollback(tb testing.TB, tx pgx.Tx) {
	tb.Helper()
	if err := tx.Rollback(tb.Context()); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		tb.Error(err)
	}
}
