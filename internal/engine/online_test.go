package engine

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/store/online"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// withOnline makes the online migrations of a test the ones the build has after the 95 it ships, and puts the build back after. The
// tests that use it do not run in parallel with others.
func withOnline(t *testing.T, ms ...listedOnline) {
	t.Helper()
	prevM, prevO := migrations, onlineByNumber
	migrations = mustAssembleMigrations(firstMigrations, mergeOnline(startupList, ms))
	onlineByNumber = indexOnline(ms)
	t.Cleanup(func() { migrations, onlineByNumber = prevM, prevO })
}

const fxSeed = `CREATE TABLE fx_items (id TEXT PRIMARY KEY, base_id TEXT, n INTEGER NOT NULL DEFAULT 0);
INSERT INTO fx_items(id, n) WITH RECURSIVE c(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM c WHERE i < 3000) SELECT 'k' || CAST(1000000 + i AS TEXT), i FROM c;
`

var fxBackfill = online.BackfillSpec{Table: "fx_items", KeyColumn: "id", Set: "base_id = 'b'", Where: "base_id IS NULL", BatchRows: 500, Pause: time.Millisecond}

// fxOnline is an online migration: its transaction part makes and fills a table, and its steps fill a column in batches and build a
// unique index on it.
func fxOnline() listedOnline {
	return listedOnline{97, onlineMigration{kind: kindOnline, compat: additive, sql: fxSeed, steps: []onlineStep{
		backfillStep("fill-base", fxBackfill, `UPDATE fx_items SET base_id = 'b' WHERE base_id IS NULL`),
		indexStep("index-base", online.IndexSpec{Table: "fx_items", Name: "fx_items_base_id_idx", Columns: []string{"base_id", "id"}, Unique: true},
			`CREATE UNIQUE INDEX fx_items_base_id_idx ON fx_items (base_id, id)`),
	}}}
}

// fxContract is a contract migration: it switches the key of the table to (base_id, id) once 97 is complete.
func fxContract() listedOnline {
	return listedOnline{98, onlineMigration{kind: kindContract, compat: breaking, needs: []int{97}, steps: []onlineStep{
		swapKeyStep("key", online.SwapSpec{Table: "fx_items", Columns: []string{"base_id", "id"}, Lock: online.LockPolicy{Timeout: 200 * time.Millisecond}}, ""),
	}}}
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// openFixture migrates the database to n, as the server does at start, and returns it.
func openFixture(t *testing.T, addr string, n int) *dbx {
	t.Helper()
	d, _, err := openDB(addr, 0, n, quiet())
	if err != nil {
		t.Fatalf("migrating to %d: %v", n, err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func testRunner(d *dbx, known int, holder string) *onlineRunner {
	r := newOnlineRunner(d, known, quiet(), func(context.Context, int) ([]string, error) { return nil, nil })
	r.holder, r.ttl, r.poll, r.maxAttempts = holder, 10*time.Second, time.Millisecond, 3
	return r
}

// expireLeases makes every lease that is held run out now, as if its holder had stopped for longer than the lease.
func expireLeases(t *testing.T, d *dbx) {
	t.Helper()
	if _, err := d.Exec(`UPDATE migration_jobs SET lease_until = 1 WHERE state = 'running'`); err != nil {
		t.Fatal(err)
	}
}

func fxCount(t *testing.T, d *dbx, q string) int {
	t.Helper()
	var n int
	if err := d.QueryRow(q).Scan(&n); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
	return n
}

func jobsOf(t *testing.T, d *dbx) map[string]online.Job {
	t.Helper()
	all, err := (online.Jobs{Q: d.DB, PG: d.pg}).All(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]online.Job{}
	for _, j := range all {
		out[j.Job] = j
	}
	return out
}

func needOnlinePG(t *testing.T) {
	t.Helper()
	if !testdb.Postgres() {
		t.Skip("online steps run on PostgreSQL; SQLite takes the simple route (TestOnlineMigrationOnSQLiteTakesTheSimpleRoute)")
	}
}

// The transaction part of an online migration commits at start and the server serves; the steps wait as jobs; the schema says
// "running" until they are done and "complete" after, and the catalog is not called drifted meanwhile.
func TestOnlineMigrationAppliesItsTransactionPartThenRunsItsSteps(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, fxOnline())
	d := openFixture(t, testdb.Empty(t), 97)
	ctx := context.Background()
	jobs := jobsOf(t, d)
	if len(jobs) != 2 || jobs["97:fill-base"].State != online.StateWaiting || jobs["97:fill-base"].RunsAs != online.RunsAsApp ||
		jobs["97:index-base"].RunsAs != online.RunsAsOwner || jobs["97:index-base"].Ordinal != 1 {
		t.Fatalf("the jobs the migration queued: %+v", jobs)
	}
	var kind, compat, sum string
	if err := d.QueryRow(`SELECT kind, compat, sql_sha256 FROM schema_migrations WHERE number = 97`).Scan(&kind, &compat, &sum); err != nil {
		t.Fatal(err)
	}
	if kind != "online" || compat != "additive" || sum != migrationChecksum(true, 97) {
		t.Fatalf("ledger row of 97: %s %s %s", kind, compat, sum)
	}
	if n := fxCount(t, d, `SELECT COUNT(*) FROM fx_items WHERE base_id IS NULL`); n != 3000 {
		t.Fatalf("the transaction part left %d unfilled rows, want 3000: the backfill has not run", n)
	}
	e := &Engine{db: d, schema: 97}
	info, err := e.schemaInfo(ctx)
	if err != nil || info.Database != 97 || info.Online != "running" || !info.Compatible() {
		t.Fatalf("while the steps are to run: %+v %v", info, err)
	}
	if done, _ := e.OnlineDone(ctx, 97); done {
		t.Fatal("OnlineDone said done before any step ran")
	}
	info.Code = 97
	if st, err := catalogStatus(d, info); err != nil || st.State != "skipped" || !strings.Contains(st.Reason, "online migration step") {
		t.Fatalf("the catalog while steps are to run: %+v %v", st, err)
	}
	open, ran, err := testRunner(d, 97, "a").runPending(ctx)
	if err != nil || open != 0 || !ran {
		t.Fatalf("the runner: open %d ran %v %v", open, ran, err)
	}
	if n := fxCount(t, d, `SELECT COUNT(*) FROM fx_items WHERE base_id IS NULL`); n != 0 {
		t.Fatalf("%d rows still unfilled", n)
	}
	if n := fxCount(t, d, `SELECT COUNT(*) FROM pg_index WHERE indexrelid = 'fx_items_base_id_idx'::regclass AND indisvalid`); n != 1 {
		t.Fatal("the index is missing or invalid")
	}
	jobs = jobsOf(t, d)
	if jobs["97:fill-base"].State != "done" || jobs["97:fill-base"].RowsDone != 3000 || jobs["97:index-base"].State != "done" || jobs["97:fill-base"].Holder != "" {
		t.Fatalf("after: %+v", jobs)
	}
	if info, _ = e.schemaInfo(ctx); info.Online != "complete" {
		t.Fatalf("after: %+v", info)
	}
	if done, err := e.OnlineDone(ctx, 97); err != nil || !done {
		t.Fatalf("OnlineDone after: %v %v", done, err)
	}
	if done, _ := e.OnlineDone(ctx, 95); !done {
		t.Fatal("a startup migration is done when it has committed")
	}
}

// The runner is killed at every point a run can be stopped at: after the lease is taken, in the middle of the backfill (after
// some batches committed and before the next), and after the step ran and before it was recorded. A second server takes the step
// over when the lease runs out, from the cursor the last committed batch left, and the table ends complete and unduplicated.
func TestOnlineStepsResumeAfterAKillAtAnyPoint(t *testing.T) {
	needOnlinePG(t)
	for _, tc := range []struct {
		name  string
		point string
		after int // how many times the point is passed before the kill
	}{
		{"after taking the lease", "acquired", 1},
		{"in the middle of the backfill", "batch", 3},
		{"before the first batch commits", "batch", 1},
		{"after the backfill ran, before it was recorded", "step-done", 1},
		{"after the backfill was recorded", "finished", 1},
		{"in the middle of the index step", "step-done", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withOnline(t, fxOnline())
			d := openFixture(t, testdb.Empty(t), 97)
			ctx := context.Background()
			a := testRunner(d, 97, "server-a")
			seen := 0
			a.hook = func(point string, j online.Job) error {
				if point == tc.point {
					if seen++; seen == tc.after {
						return errKilled
					}
				}
				return nil
			}
			if _, _, err := a.runPending(ctx); err != errKilled {
				t.Fatalf("the first server was not killed: %v", err)
			}
			killedAt := jobsOf(t, d)
			// Another server comes while the first's lease still runs: it must not take the step.
			b := testRunner(d, 97, "server-b")
			if tc.point == "acquired" || tc.point == "batch" || tc.name == "after the backfill ran, before it was recorded" || tc.name == "in the middle of the index step" {
				open, ran, err := b.runPending(ctx)
				if err != nil || ran || open == 0 {
					t.Fatalf("a second server ran a step whose lease was held: open %d ran %v %v", open, ran, err)
				}
			}
			expireLeases(t, d) // the lease runs out
			firstBatch := int64(-1)
			b.hook = func(point string, j online.Job) error {
				if point == "batch" && firstBatch < 0 {
					firstBatch = j.RowsDone
				}
				return nil
			}
			open, _, err := b.runPending(ctx)
			if err != nil || open != 0 {
				t.Fatalf("the second server did not finish: open %d %v (jobs after the kill: %+v)", open, err, killedAt)
			}
			if n := fxCount(t, d, `SELECT COUNT(*) FROM fx_items WHERE base_id IS NULL`); n != 0 {
				t.Fatalf("%d rows unfilled", n)
			}
			jobs := jobsOf(t, d)
			if got := jobs["97:fill-base"].RowsDone; got != 3000 {
				t.Fatalf("rows_done is %d, want the table's 3000: a batch was counted twice or missed (after the kill: %+v)", got, killedAt["97:fill-base"])
			}
			if jobs["97:fill-base"].Fence < 1 || jobs["97:index-base"].State != "done" {
				t.Fatalf("%+v", jobs)
			}
			if tc.point == "batch" && tc.after == 3 {
				if k := killedAt["97:fill-base"]; k.RowsDone != 1000 || k.Cursor == "" || k.State != "running" || k.Holder != "server-a" {
					t.Fatalf("after the kill the row should hold the two committed batches (1000 rows) and the dead holder: %+v", k)
				}
				if firstBatch != 1500 {
					t.Fatalf("the takeover's first batch ended at %d rows: it did not resume from the cursor (the two committed batches covered 1000, a batch is 500)", firstBatch)
				}
				if jobs["97:fill-base"].Fence != 2 {
					t.Fatalf("the takeover did not raise the fence: %+v", jobs["97:fill-base"])
				}
			}
		})
	}
}

// A server that lost its lease cannot write to the job, and a batch it is in the middle of does not commit.
func TestFencedJobWriteRefusedAfterTakeOver(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, fxOnline())
	d := openFixture(t, testdb.Empty(t), 97)
	ctx := context.Background()
	jobs := online.Jobs{Q: d.DB, PG: true}
	a, ok, err := jobs.Acquire(ctx, 97, "fill-base", "a", 10_000)
	if err != nil || !ok || a.Fence != 1 {
		t.Fatalf("a: %+v %v %v", a, ok, err)
	}
	if _, ok, _ := jobs.Acquire(ctx, 97, "fill-base", "b", 10_000); ok {
		t.Fatal("b took a step a holds")
	}
	expireLeases(t, d)
	b, ok, err := jobs.Acquire(ctx, 97, "fill-base", "b", 10_000)
	if err != nil || !ok || b.Fence != 2 || b.Holder != "b" {
		t.Fatalf("b: %+v %v %v", b, ok, err)
	}
	for name, err := range map[string]error{
		"heartbeat":  jobs.Heartbeat(ctx, a, 10_000),
		"checkpoint": jobs.Checkpoint(ctx, a, "k1000100", 100),
		"finish":     jobs.Finish(ctx, a),
		"fail":       jobs.Fail(ctx, a, "x", 3),
		"hold":       jobs.Hold(ctx, a, "x"),
	} {
		if err != online.ErrLeaseLost {
			t.Errorf("%s by the server that lost the lease: %v, want ErrLeaseLost", name, err)
		}
	}
	// A batch of the old holder is refused inside its own transaction and rolls back with it.
	spec := fxBackfill
	spec.Checkpoint = online.BatchCheckpoint(true, a, nil)
	if _, err := online.Backfill(ctx, d.DB, spec); err != online.ErrLeaseLost {
		t.Fatalf("the old holder's batch: %v", err)
	}
	if n := fxCount(t, d, `SELECT COUNT(*) FROM fx_items WHERE base_id IS NOT NULL`); n != 0 {
		t.Fatalf("the refused batch changed %d rows", n)
	}
	if got := jobsOf(t, d)["97:fill-base"]; got.Cursor != "" || got.RowsDone != 0 || got.State != "running" || got.Holder != "b" {
		t.Fatalf("the new holder's row was changed by the old one: %+v", got)
	}
	// The new holder's own write is accepted.
	if err := jobs.Checkpoint(ctx, b, "k1000100", 100); err != nil {
		t.Fatal(err)
	}
}

// The runner of a server whose lease was taken stops its step instead of finishing it.
func TestARunnerThatLosesItsLeaseStopsItsStep(t *testing.T) {
	needOnlinePG(t)
	stopped := make(chan struct{})
	// The step does nothing until it is told to stop: it can only end because the runner stopped it.
	block := stubStep("block", func(ctx context.Context, r *online.Env) error {
		select {
		case <-ctx.Done():
			close(stopped)
			return ctx.Err()
		case <-time.After(30 * time.Second):
			return errors.New("nobody stopped the step")
		}
	})
	withOnline(t, stubMigration(97, block))
	d := openFixture(t, testdb.Empty(t), 97)
	ctx := context.Background()
	a := testRunner(d, 97, "a")
	a.ttl = 60 * time.Millisecond // the heartbeat runs every 20 ms
	jobs := online.Jobs{Q: d.DB, PG: true}
	a.hook = func(point string, j online.Job) error {
		if point == "acquired" {
			go func() {
				for try := 0; ; try++ { // the holder stalled: its lease ran out (its heartbeat may extend it again before the thief looks)
					expireLeases(t, d)
					if _, ok, err := jobs.Acquire(ctx, 97, "block", "thief", 3_600_000); err == nil && ok {
						return
					} else if try > 200 {
						t.Errorf("the thief could not take the lease: %v %v", ok, err)
						return
					}
				}
			}()
		}
		return nil
	}
	if _, _, err := a.runPending(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	default:
		t.Fatal("the runner returned and the step was not stopped")
	}
	got := jobsOf(t, d)["97:block"]
	if got.Holder != "thief" || got.State != "running" || got.Fence != 2 || got.Attempts != 0 {
		t.Fatalf("the row of the step the runner lost: %+v", got)
	}
}

// A contract migration does not start until the migrations it needs are complete and no older server is connected, and raises the
// minimum code schema only when its steps are done; until then an older build keeps running against the database.
func TestContractWaitsForOlderServersWithoutRaisingTheMinimumThenRaisesItAndChecksAgain(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, fxOnline(), fxContract())
	d := openFixture(t, testdb.Empty(t), 98)
	ctx := context.Background()
	if _, err := (&Inspected{d: d}).ReleaseContract(98, "ada", "the test releases it"); err != nil {
		t.Fatal(err)
	}
	var older atomic.Int64
	older.Store(1)
	r := testRunner(d, 98, "a")
	r.serversBelow = func(context.Context, int) ([]string, error) { return make([]string, older.Load()), nil }
	var kind, compat string
	if err := d.QueryRow(`SELECT kind, compat FROM schema_migrations WHERE number = 98`).Scan(&kind, &compat); err != nil || kind != "contract" || compat != "breaking" {
		t.Fatalf("ledger row of 98: %s %s %v", kind, compat, err)
	}
	if info, _ := readSchema(d); info.Minimum >= 98 {
		t.Fatalf("the contract migration's transaction raised the minimum to %d before its steps ran", info.Minimum)
	}
	// The older server is connected: 97's steps run, the contract does not.
	open, _, err := r.runPending(ctx)
	if err != nil || open != 1 {
		t.Fatalf("with an older server connected: open %d %v", open, err)
	}
	jobs := jobsOf(t, d)
	if jobs["97:index-base"].State != "done" || jobs["98:key"].State != "waiting" || !strings.Contains(jobs["98:key"].LastError, "do not know schema 98") {
		t.Fatalf("%+v", jobs["98:key"])
	}
	if info, _ := readSchema(d); info.Minimum >= 98 {
		t.Fatalf("minimum %d while an older server runs: raising it would make that server unready before the contract can proceed", info.Minimum)
	}
	// The server appears between the first look and the raise: the second look, after the raise, finds it and the step does not start.
	looks := 0
	r.serversBelow = func(context.Context, int) ([]string, error) {
		if looks++; looks == 2 {
			return []string{"a server that started in between"}, nil
		}
		return nil, nil
	}
	if open, _, err = r.runPending(ctx); err != nil || open != 1 {
		t.Fatalf("a server between the two looks: open %d %v", open, err)
	}
	if info, _ := readSchema(d); info.Minimum != 98 || looks != 2 {
		t.Fatalf("minimum %d after %d looks: it is raised between them", info.Minimum, looks)
	}
	older.Store(0)
	r.serversBelow = func(context.Context, int) ([]string, error) { return make([]string, older.Load()), nil }
	if open, _, err = r.runPending(ctx); err != nil || open != 0 {
		t.Fatalf("with no older server: open %d %v", open, err)
	}
	if info, _ := readSchema(d); info.Minimum != 98 || info.Database != 98 {
		t.Fatalf("after the contract: %+v", info)
	}
	if n := fxCount(t, d, `SELECT COUNT(*) FROM pg_constraint WHERE conrelid = 'fx_items'::regclass AND contype = 'p' AND conkey::text = '{2,1}'`); n != 1 {
		t.Fatal("the key was not switched to (base_id, id)")
	}
	var min int
	if err := d.QueryRow(`SELECT schema_min FROM schema_state WHERE id = 1`).Scan(&min); err != nil || min != 98 {
		t.Fatalf("schema_state's minimum: %d %v", min, err)
	}
	// An older build is refused now, as the compatibility rules say for a breaking migration.
	if info := (SchemaInfo{Code: 97, Database: 98, Minimum: 98}); info.Compatible() || info.Refusal() == "" {
		t.Fatal("a build below the contract is not refused")
	}
}

// An older build keeps working against a database whose online migration is half done, and a newer build that starts then runs the
// step that is left, in order, before its own.
func TestOlderBuildRunsAgainstHalfDoneMigrationAndNewerBuildFinishesIt(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, fxOnline())
	addr := testdb.Empty(t)
	d := openFixture(t, addr, 97)
	ctx := context.Background()
	a := testRunner(d, 97, "a")
	a.hook = func(point string, j online.Job) error {
		if point == "finished" && j.Step == "fill-base" {
			return errKilled
		}
		return nil
	}
	if _, _, err := a.runPending(ctx); err != errKilled {
		t.Fatal(err)
	}
	// The build before the migration: it knows 95, reads the database as it is, and is compatible.
	older := &Engine{db: d, schema: 96}
	info, err := older.schemaInfo(ctx)
	if err != nil || !info.Compatible() || info.Database != 97 || info.Online != "running" {
		t.Fatalf("the older build against the half-done migration: %+v %v", info, err)
	}
	// A build that knows 97 and one more migration finds the step left and runs it before anything else.
	withOnline(t, fxOnline(), fxContract())
	d2 := openFixture(t, addr, 98)
	if _, err := (&Inspected{d: d2}).ReleaseContract(98, "ada", "the test releases it"); err != nil {
		t.Fatal(err)
	}
	b := testRunner(d2, 98, "b")
	b.serversBelow = func(context.Context, int) ([]string, error) { return nil, nil }
	if done, _ := (&Engine{db: d2, schema: 98}).OnlineDone(ctx, 97); done {
		t.Fatal("97 reported done with a step left")
	}
	if err := b.ensureJobs(ctx, 98); err != nil {
		t.Fatal(err)
	}
	if open, _, err := b.runPending(ctx); err != nil || open != 0 {
		t.Fatalf("%d %v", open, err)
	}
	if done, _ := (&Engine{db: d2, schema: 98}).OnlineDone(ctx, 97); !done {
		t.Fatal("97 is not done")
	}
}

// SQLite has no concurrent builds and its tables are small: the same migration leaves SQLite with the equivalent schema by the
// simple route, in the migration's own transaction, with its jobs recorded as done and the contract's minimum raised at once.
func TestOnlineMigrationOnSQLiteTakesTheSimpleRoute(t *testing.T) {
	if testdb.Postgres() {
		t.Skip("SQLite only")
	}
	withOnline(t, fxOnline(), fxContract())
	d := openFixture(t, testdb.Empty(t), 98)
	ctx := context.Background()
	if n := fxCount(t, d, `SELECT COUNT(*) FROM fx_items WHERE base_id = 'b'`); n != 3000 {
		t.Fatalf("the simple route filled %d rows", n)
	}
	if n := fxCount(t, d, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'fx_items_base_id_idx'`); n != 1 {
		t.Fatal("the index was not built")
	}
	for name, j := range jobsOf(t, d) {
		if j.State != online.StateDone || j.FinishedAt == 0 {
			t.Errorf("%s: %+v", name, j)
		}
	}
	info, _ := readSchema(d)
	if info.Database != 98 || info.Minimum != 98 {
		t.Fatalf("%+v", info)
	}
	e := &Engine{db: d, schema: 98}
	if si, err := e.schemaInfo(ctx); err != nil || si.Online != "complete" {
		t.Fatalf("%+v %v", si, err)
	}
	var sum string
	if err := d.QueryRow(`SELECT sql_sha256 FROM schema_migrations WHERE number = 97`).Scan(&sum); err != nil || sum != migrationChecksum(false, 97) {
		t.Fatalf("the ledger's checksum on SQLite: %s %v", sum, err)
	}
	// A server starting again does not run anything and finds the ledger whole.
	d.Close()
	if err := verifyLedger(openFixture(t, d.dsn, 98), 98, quiet()); err != nil {
		t.Fatal(err)
	}
}

// The checksum of an online migration covers its kind, what it needs, and each step's name, runner, version and statements, and
// differs between the databases as a startup migration's does.
func TestOnlineChecksumCoversEveryStep(t *testing.T) {
	m := fxOnline().m
	base := onlineChecksum(true, 95, &m) // number 95's SQL stands in for the transaction part: only the difference matters
	vary := map[string]func(*onlineMigration){
		"the kind":      func(m *onlineMigration) { m.kind = kindContract },
		"a step's name": func(m *onlineMigration) { m.steps = append([]onlineStep(nil), m.steps...); m.steps[0].Name = "other" },
		"a step's runner": func(m *onlineMigration) {
			m.steps = append([]onlineStep(nil), m.steps...)
			m.steps[0].RunsAs = online.RunsAsOwner
		},
		"a step's statement": func(m *onlineMigration) {
			m.steps = append([]onlineStep(nil), m.steps...)
			m.steps[1].Text = []string{"CREATE INDEX x ON y (z)"}
		},
		"a step's version": func(m *onlineMigration) {
			m.steps = append([]onlineStep(nil), m.steps...)
			m.steps[0].Version = "backfill/2"
		},
		"the order of steps": func(m *onlineMigration) { m.steps = []onlineStep{m.steps[1], m.steps[0]} },
		"what it needs":      func(m *onlineMigration) { m.needs = []int{94} },
		"a step less":        func(m *onlineMigration) { m.steps = m.steps[:1] },
	}
	for what, f := range vary {
		c := fxOnline().m
		f(&c)
		if onlineChecksum(true, 95, &c) == base {
			t.Errorf("the checksum does not cover %s", what)
		}
	}
	if onlineChecksum(false, 95, &m) == base {
		t.Error("the two databases hash alike")
	}
	c := fxOnline().m
	c.steps = append([]onlineStep(nil), c.steps...)
	c.steps[0].SQLite = "UPDATE fx_items SET base_id = 'x'"
	if onlineChecksum(false, 95, &c) == onlineChecksum(false, 95, &m) || onlineChecksum(true, 95, &c) != base {
		t.Error("a step's SQLite form is hashed for SQLite only")
	}
}

// The registration refuses what cannot work.
func TestOnlineRegistrationRefusesWhatCannotWork(t *testing.T) {
	refused := func(name string, ms ...listedOnline) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s was accepted", name)
			}
		}()
		indexOnline(ms)
	}
	step := backfillStep("s", fxBackfill, "")
	refused("an online migration numbered at or before the jobs table", listedOnline{95, onlineMigration{kind: kindOnline, compat: additive, steps: []onlineStep{step}}})
	refused("a contract migration that is additive", listedOnline{97, onlineMigration{kind: kindContract, compat: additive, needs: []int{95}, steps: []onlineStep{step}}})
	refused("a contract migration that needs nothing", listedOnline{97, onlineMigration{kind: kindContract, compat: breaking, steps: []onlineStep{step}}})
	refused("a migration without steps", listedOnline{97, onlineMigration{kind: kindOnline, compat: additive}})
	refused("a step named twice", listedOnline{97, onlineMigration{kind: kindOnline, compat: additive, steps: []onlineStep{step, step}}})
	refused("a migration that needs a later one", listedOnline{97, onlineMigration{kind: kindContract, compat: breaking, needs: []int{98}, steps: []onlineStep{step}}})
	refused("a number listed twice", fxOnline(), fxOnline())
}

// The ledger names the kind, and a build whose kind for a migration differs from the one recorded is refused like an edited one.
func TestLedgerRecordsTheKindAndRefusesADifferentOne(t *testing.T) {
	withOnline(t, fxOnline(), fxContract())
	d := openFixture(t, testdb.Empty(t), 98)
	rows, err := (&Inspected{d: d}).Ledger(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[int]string{}
	for _, r := range rows.Migrations {
		kinds[r.Number] = r.Kind
	}
	if kinds[94] != "startup" || kinds[95] != "startup" || kinds[96] != "startup" || kinds[97] != "online" || kinds[98] != "contract" || len(rows.Problems) != 0 {
		t.Fatalf("kinds %v problems %v", kinds, rows.Problems)
	}
	// The same database read by a build that declares 97 a startup migration: refused.
	bad := append([]LedgerRow(nil), rows.Migrations...)
	for i := range bad {
		if bad[i].Number == 97 {
			bad[i].Kind = "startup"
		}
	}
	if p := ledgerProblems(d.pg, bad, 98, 98); len(p) != 1 || p[0].Kind != "kind" || p[0].Number != 97 {
		t.Fatalf("%v", p)
	}
}

func catalogLines(d *dbx) ([]string, error) { return store.CatalogListing(dbxConn{d}, d.pg) }

// finishOnline runs every online step of the database to the end, as a server's runner does after it starts.
func finishOnline(t *testing.T, d *dbx, known int) {
	t.Helper()
	if !d.pg {
		return // the simple route ran them in the migrations' transactions
	}
	info, err := readSchema(d)
	if err != nil {
		t.Fatal(err)
	}
	if info.Database < schemaHardening {
		return
	}
	r := testRunner(d, known, "finisher")
	for n, m := range onlineByNumber {
		if m.kind == kindContract && n <= info.Database {
			_, _ = (&Inspected{d: d}).ReleaseContract(n, "test", "released by the test") // an error says it was released already
		}
	}
	if err := r.ensureJobs(context.Background(), info.Database); err != nil {
		t.Fatal(err)
	}
	if open, _, err := r.runPending(context.Background()); err != nil || open != 0 {
		t.Fatalf("online steps left open: %d %v", open, err)
	}
}

// A database brought up one migration at a time, with every online step run in between, holds exactly the catalog of one migrated at
// once and run to the end: the online route and the step-by-step route leave the same schema, on each database. (The catalog of
// the whole build is checked in; this one is of the migrations that have online steps, which no shipped migration has yet.)
func TestCatalogOfASteppedDatabaseWithOnlineStepsEqualsAFreshOne(t *testing.T) {
	withOnline(t, fxOnline(), fxContract())
	fresh := openFixture(t, testdb.Empty(t), 98)
	finishOnline(t, fresh, 98)
	want, err := catalogLines(fresh)
	if err != nil {
		t.Fatal(err)
	}
	addr := testdb.Empty(t)
	for n := 94; n <= 98; n++ {
		d, _, err := openDB(addr, 0, n, quiet())
		if err != nil {
			t.Fatalf("migrating to %d: %v", n, err)
		}
		finishOnline(t, d, n)
		d.Close()
	}
	stepped := openFixture(t, addr, 98)
	got, err := catalogLines(stepped)
	if err != nil {
		t.Fatal(err)
	}
	missing, extra := compareCatalog(got, want)
	if len(missing) > 0 || len(extra) > 0 {
		t.Fatalf("stepped through the online migrations: missing %v, extra %v", missing, extra)
	}
	has := func(prefix string) bool {
		for _, l := range got {
			if strings.HasPrefix(l, prefix) {
				return true
			}
		}
		return false
	}
	if !has("I fx_items.fx_items_base_id_idx") || !has("T fx_items") {
		t.Fatalf("the online steps' index is not in the catalog of the stepped database: %v", got[len(got)-8:])
	}
	if fresh.pg && !has("K fx_items.fx_items_pkey PRIMARY KEY (base_id, id)") {
		t.Fatalf("the contract's key is not in the catalog on PostgreSQL")
	}
	// The catalog comparison at start is skipped until the steps are done and made after.
	info := SchemaInfo{Code: 98, Database: 98}
	if st, err := catalogStatus(stepped, info); err != nil || st.State == "skipped" && strings.Contains(st.Reason, "online migration step") {
		t.Fatalf("after the steps: %+v %v", st, err)
	}
}

// What a server that is not the owner of the tables does with an online migration: it refuses at start, whole, before applying
// anything, and says what to do; started as the owner, it applies the transaction part and runs the steps. In a server that applied
// the migration as the owner and now runs as the application role, an owner step waits with its reason in the job row and the
// application role's own steps (batches) run.
func TestOnlineMigrationRefusesAServerThatIsNotTheOwner(t *testing.T) {
	if !testdb.Template() {
		t.Skip("the roles exist in template mode (LAUNCHWAY_TEST_DB=template)")
	}
	owner := testdb.Empty(t)
	asApp := func(addr string) string {
		u, err := url.Parse(addr)
		if err != nil {
			t.Fatal(err)
		}
		u.User = url.UserPassword(testdb.AppRole, testdb.AppRole)
		return u.String()
	}
	if err := Migrate(owner, nil); err != nil {
		t.Fatal(err)
	}
	o, err := sql.Open("pgx", owner)
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	if _, err := o.Exec(`CREATE TABLE fx_items (id TEXT PRIMARY KEY, base_id TEXT, n INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Exec(`GRANT SELECT, INSERT, UPDATE, DELETE ON fx_items TO ` + testdb.AppRole); err != nil {
		t.Fatal(err)
	}
	m := fxOnline()
	m.m.sql = "" // the table exists, made by the owner
	withOnline(t, m)
	// As the application role: refused whole.
	_, _, err = openDB(asApp(owner), 0, 97, quiet())
	if err == nil || !strings.Contains(err.Error(), "does not own") || !strings.Contains(err.Error(), "fx_items") || !strings.Contains(err.Error(), "nothing of it was applied") {
		t.Fatalf("the application role was not refused clearly: %v", err)
	}
	var v string
	if err := o.QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&v); err != nil || v != "96" {
		t.Fatalf("the refused start changed the schema version: %s %v", v, err)
	}
	// As the owner: the transaction part is applied and every step runs.
	if err := MigrateAll(context.Background(), owner, quiet()); err != nil {
		t.Fatalf("the owner: %v", err)
	}
	var open int
	if err := o.QueryRow(`SELECT COUNT(*) FROM migration_jobs WHERE state <> 'done'`).Scan(&open); err != nil || open != 0 {
		t.Fatalf("open jobs after the owner's run: %d %v", open, err)
	}
	// A second migration queued by the owner, whose steps the application role finds waiting.
	withOnline(t, m, listedOnline{98, onlineMigration{kind: kindOnline, compat: additive, steps: []onlineStep{
		indexStep("n-idx", online.IndexSpec{Table: "fx_items", Name: "fx_items_n_idx", Columns: []string{"n"}}, ""),
		backfillStep("again", fxBackfill, ""),
	}}})
	od := openFixture(t, owner, 98) // the owner applies the transaction part and queues the steps; it does not run them here
	_ = od
	app := openFixture(t, asApp(owner), 98)
	r := testRunner(app, 98, "app")
	if open, _, err := r.runPending(context.Background()); err != nil || open != 2 {
		t.Fatalf("the application role's runner: open %d %v", open, err)
	}
	jobs := jobsOf(t, app)
	if j := jobs["98:n-idx"]; j.State != "waiting" || !strings.Contains(j.LastError, "does not own") || j.Holder != "" {
		t.Fatalf("the owner step as the application role: %+v", j)
	}
	if j := jobs["98:again"]; j.State != "waiting" {
		t.Fatalf("a later step does not run before an earlier one is done: %+v", j)
	}
	if _, err := (&Engine{db: app, schema: 98}).schemaInfo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if info, _ := (&Engine{db: app, schema: 98}).schemaInfo(context.Background()); info.Online != "attention" {
		t.Fatalf("readiness while a step waits for the owner: %q", info.Online)
	}
}

// The steps the constructors derive are what the lint reads: the fixtures' own steps (a bounded backfill, a concurrent unique index,
// a key swap) pass it on a table that grows, and a step written by hand without its bound does not.
func TestLintReadsTheStepsTheConstructorsDerive(t *testing.T) {
	withOnline(t, fxOnline(), fxContract())
	grows := func(string) (store.Growth, bool) { return store.GrowthGrows, true }
	known := func(string) bool { return true }
	var findings []lintFinding
	for _, f := range lintMigrations(registeredMigrations(), grows, known) {
		if f.Migration >= 97 {
			findings = append(findings, f)
		}
	}
	// The transaction part of fxOnline makes the table, so nothing in it is a finding; the steps change it later and must be clean too.
	if len(findings) != 0 {
		t.Fatalf("the fixtures' own steps were refused: %v", findings)
	}
	// A step written by hand is refused when the migration is registered; the lint, which reads text, is shown one here directly.
	ms := registeredMigrations()
	ms[96].Steps = []lintStep{{Name: "fill", RunsAs: online.RunsAsApp, Backfill: true, Batch: 0, SQL: "UPDATE fx_items SET base_id = 'b' WHERE id > <cursor> AND id <= <batch end>"},
		{Name: "by-hand", RunsAs: online.RunsAsApp, SQL: "UPDATE fx_items SET base_id = 'b'"}}
	got := map[string]bool{}
	for _, f := range lintMigrations(ms, grows, known) {
		if f.Migration == 97 {
			got[f.Rule] = true
		}
	}
	if !got[ruleBackfillUnbounded] || len(got) != 1 {
		t.Fatalf("a backfill with no batch and an UPDATE by hand: %v", got)
	}
}

func TestLintMessagesOfTheOnlineRulesSayWhatToDo(t *testing.T) {
	for _, r := range []string{ruleBackfillUnbounded, ruleContractNoTerms, ruleOnlineNoSteps} {
		msg := lintFinding{Migration: 97, Rule: r, Table: "t", Statement: "s"}.Message()
		if !strings.Contains(msg, "["+r+"]") || len(lintAdvice[r]) < 60 {
			t.Errorf("rule %s has no usable message: %q", r, msg)
		}
	}
	for _, r := range []string{ruleConcurrentInMig, ruleLargeIndex} {
		if !strings.Contains(lintAdvice[r], "online") {
			t.Errorf("the advice of %s does not point at online steps: %q", r, lintAdvice[r])
		}
	}
}

// `launchway doctor migrations` reads the jobs: what is still to run, and a step that failed or waits makes the report unhealthy.
func TestLedgerReportShowsTheOnlineJobs(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, fxOnline())
	d := openFixture(t, testdb.Empty(t), 97)
	ctx := context.Background()
	rep, err := (&Inspected{d: d}).Ledger(ctx)
	if err != nil || rep.Online != "running" || len(rep.Jobs) != 2 || !rep.Healthy() {
		t.Fatalf("online %q, %d jobs, healthy %v, catalog %s: %v", rep.Online, len(rep.Jobs), rep.Healthy(), rep.Catalog.State, err)
	}
	if err := (online.Jobs{Q: d.DB, PG: true}).Note(ctx, 97, "fill-base", "waits for the owner"); err != nil {
		t.Fatal(err)
	}
	if rep, _ = (&Inspected{d: d}).Ledger(ctx); rep.Online != "attention" || rep.Healthy() {
		t.Fatalf("a step with an error: online %q healthy %v", rep.Online, rep.Healthy())
	}
	finishOnline(t, d, 97)
	// (The fixture's table is not in the build's catalog, so the comparison then says drift; the jobs are what is read here.)
	if rep, _ = (&Inspected{d: d}).Ledger(ctx); rep.Online != "complete" || len(rep.Problems) != 0 {
		t.Fatalf("after: online %q, problems %v", rep.Online, rep.Problems)
	}
}

// The server starts and serves while an online step is still to run, says so, and the step finishes in the background.
func TestServerStartsAndServesWhileAnOnlineStepRuns(t *testing.T) {
	needOnlinePG(t)
	release := make(chan struct{})
	gate := onlineStep{made: true, Name: "gate", RunsAs: online.RunsAsApp, Text: []string{"gate"}, run: func(ctx context.Context, r *online.Env) error {
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	withOnline(t, listedOnline{97, onlineMigration{kind: kindOnline, compat: additive, steps: []onlineStep{gate}}})
	started := time.Now()
	e := mustOpenAs(t, testdb.Empty(t), newClock(), 0, &syncBuffer{})
	if time.Since(started) > 20*time.Second {
		t.Fatalf("the server took %s to start", time.Since(started))
	}
	ctx := context.Background()
	if err := e.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	info, err := e.Schema(ctx)
	if err != nil || info.Database != 97 || info.Code != 97 || info.Online != "running" || !info.Compatible() {
		t.Fatalf("while the step runs: database %d, code %d, online %q, %v", info.Database, info.Code, info.Online, err)
	}
	if done, _ := e.OnlineDone(ctx, 97); done {
		t.Fatal("OnlineDone before the step finished")
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for i := 0; i < 400; i++ {
			if ok() {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", what)
	}
	waitFor("the runner to take the lease", func() bool {
		j, _ := jobsFor(e)["97:gate"], 0
		return j.State == online.StateRunning && j.Holder != ""
	})
	close(release)
	waitFor("the step to finish", func() bool { done, _ := e.OnlineDone(ctx, 97); return done })
	if info, _ = e.Schema(ctx); info.Online != "complete" {
		t.Fatalf("after: %q", info.Online)
	}
}

func jobsFor(e *Engine) map[string]online.Job {
	all, _ := e.OnlineJobs(context.Background())
	out := map[string]online.Job{}
	for _, j := range all {
		out[j.Job] = j
	}
	return out
}
