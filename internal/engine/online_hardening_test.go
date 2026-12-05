package engine

import (
	"context"
	"database/sql"
	"errors"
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

// stubStep is a step written for a test: it is not from a constructor, so a test says so by marking it made.
func stubStep(name string, run func(context.Context, *online.Env) error) onlineStep {
	return onlineStep{made: true, Name: name, RunsAs: online.RunsAsApp, Text: []string{"stub " + name}, run: run}
}

func stubMigration(n int, steps ...onlineStep) listedOnline {
	return listedOnline{n, onlineMigration{kind: kindOnline, compat: additive, steps: steps}}
}

// The lease, the heartbeat and the take-over are computed by the database on its clock. A connection whose clock function reads an
// hour ahead (a stand-in for a clock that is not the others') puts lease_until an hour ahead, whatever the server's own clock says.
func TestLeaseIsComputedOnTheDatabasesClock(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, fxOnline())
	d := openFixture(t, testdb.Empty(t), 97)
	ctx := context.Background()
	var schema string
	if err := d.QueryRow(`SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	fake := schema + "_clk"
	if _, err := d.Exec(`CREATE SCHEMA ` + fake); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Exec(`DROP SCHEMA ` + fake + ` CASCADE`) })
	if _, err := d.Exec(`CREATE FUNCTION ` + fake + `.clock_timestamp() RETURNS timestamptz LANGUAGE sql AS 'SELECT pg_catalog.clock_timestamp() + interval ''1 hour'''`); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(d.dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", fake+",pg_catalog,"+schema)
	u.RawQuery = q.Encode()
	skewed, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer skewed.Close()
	job, ok, err := (online.Jobs{Q: skewed, PG: true}).Acquire(ctx, 97, "fill-base", "a", 10_000)
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	var ahead int64
	if err := d.QueryRow(`SELECT lease_until - (extract(epoch from clock_timestamp()) * 1000)::bigint FROM migration_jobs WHERE job = '97:fill-base'`).Scan(&ahead); err != nil {
		t.Fatal(err)
	}
	if ahead < 3_590_000 || ahead > 3_620_000 || job.LeaseUntil != job.HeartbeatAt+10_000 {
		t.Fatalf("lease_until is %d ms ahead of the real clock: it was not computed by the database's clock function (want one hour and the lease)", ahead)
	}
}

// A second server that takes the lease while the first still runs the step does not start it beside the first: the step's session
// advisory lock is what says who is running it.
func TestAStepIsNotRunTwiceEvenWithAStolenLease(t *testing.T) {
	needOnlinePG(t)
	var runs atomic.Int64
	entered, release := make(chan struct{}), make(chan struct{})
	gate := stubStep("gate", func(ctx context.Context, r *online.Env) error {
		if runs.Add(1) == 1 {
			close(entered)
		}
		select {
		case <-release:
		case <-ctx.Done():
		case <-time.After(3 * time.Second): // a second copy of the step would end here, and the test says so
		}
		return nil
	})
	withOnline(t, stubMigration(97, gate))
	d := openFixture(t, testdb.Empty(t), 97)
	ctx := context.Background()
	a := testRunner(d, 97, "a")
	finished := make(chan struct{})
	go func() { defer close(finished); _, _, _ = a.runPending(ctx) }()
	select {
	case <-entered:
	case <-time.After(20 * time.Second):
		t.Fatal("the step never started")
	}
	expireLeases(t, d) // the first server paused for longer than its lease
	b := testRunner(d, 97, "b")
	if _, _, err := b.runPending(ctx); err != nil {
		t.Fatal(err)
	}
	if n := runs.Load(); n != 1 {
		t.Fatalf("the step ran %d times at once", n)
	}
	close(release)
	<-finished
}

// A runner that fails a read does not die: it is logged, begun again after a pause, and finishes the work.
func TestTheRunnerSurvivesAFailedRead(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, fxOnline())
	d := openFixture(t, testdb.Empty(t), 97)
	r := testRunner(d, 97, "a")
	r.retryPause = 5 * time.Millisecond
	fails := 0
	r.fault = func() error {
		if fails < 3 {
			fails++
			return errors.New("connection reset by peer")
		}
		return nil
	}
	if err := r.run(context.Background(), 97); err != nil {
		t.Fatalf("the runner ended: %v", err)
	}
	if r.restarts != 3 {
		t.Fatalf("restarts %d", r.restarts)
	}
	if open := fxCount(t, d, `SELECT COUNT(*) FROM migration_jobs WHERE state <> 'done'`); open != 0 {
		t.Fatalf("%d steps left", open)
	}
}

// A panic in a pass is a failed pass, not the end of the runner.
func TestTheRunnerSurvivesAPanic(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, fxOnline())
	d := openFixture(t, testdb.Empty(t), 97)
	r := testRunner(d, 97, "a")
	r.retryPause = 5 * time.Millisecond
	n := 0
	r.fault = func() error {
		if n++; n == 1 {
			panic("boom")
		}
		return nil
	}
	if err := r.run(context.Background(), 97); err != nil || r.restarts != 1 {
		t.Fatalf("%v, restarts %d", err, r.restarts)
	}
}

// Readiness says attention when steps are open past their grace and no runner has said it is alive, and running when one has.
func TestReadinessSaysAttentionWhenNothingRunsTheSteps(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, fxOnline())
	d := openFixture(t, testdb.Empty(t), 97)
	ctx := context.Background()
	was := onlineGrace
	onlineGrace = 60_000
	t.Cleanup(func() { onlineGrace = was })
	e := &Engine{db: d, schema: 97}
	if info, _ := e.schemaInfo(ctx); info.Online != "running" {
		t.Fatalf("just applied: %q", info.Online)
	}
	if _, err := d.Exec(`UPDATE schema_migrations SET applied_at = (extract(epoch from clock_timestamp()) * 1000)::bigint - 600000 WHERE number = 97`); err != nil {
		t.Fatal(err)
	}
	if info, _ := e.schemaInfo(ctx); info.Online != "attention" {
		t.Fatalf("open for longer than the grace with no runner: %q", info.Online)
	}
	if err := (online.Roster{Q: d.DB, PG: true}).Beat(ctx, "a/online", "dev", 97, online.RunnerRole); err != nil {
		t.Fatal(err)
	}
	if info, _ := e.schemaInfo(ctx); info.Online != "running" {
		t.Fatalf("with a runner heard from: %q", info.Online)
	}
	// A step open for longer than the stale bound is attention whoever runs.
	wasStale := onlineStale
	onlineStale = 1_000
	t.Cleanup(func() { onlineStale = wasStale })
	if info, _ := e.schemaInfo(ctx); info.Online != "attention" {
		t.Fatalf("open for longer than the stale bound: %q", info.Online)
	}
}

// A failed step waits longer each time, is parked after its attempts, and is tried again only when a person says so.
func TestAFailedStepBacksOffIsParkedAndRetriedByAPerson(t *testing.T) {
	needOnlinePG(t)
	var tries atomic.Int64
	var succeed atomic.Bool
	step := stubStep("rebuild", func(ctx context.Context, r *online.Env) error {
		tries.Add(1)
		if succeed.Load() {
			return nil
		}
		return errors.New("could not create unique index: duplicate key")
	})
	withOnline(t, stubMigration(97, step))
	d := openFixture(t, testdb.Empty(t), 97)
	ctx := context.Background()
	r := testRunner(d, 97, "a") // three attempts
	pass := func() {
		t.Helper()
		if _, _, err := r.runPending(ctx); err != nil {
			t.Fatal(err)
		}
	}
	age := func() { // the time the step waits has passed
		if _, err := d.Exec(`UPDATE migration_jobs SET finished_at = 1 WHERE state = 'failed'`); err != nil {
			t.Fatal(err)
		}
	}
	pass()
	pass() // at once: it waits
	if n := tries.Load(); n != 1 {
		t.Fatalf("the step was tried %d times in a row with no wait", n)
	}
	if j := jobsOf(t, d)["97:rebuild"]; j.State != online.StateFailed || j.Attempts != 1 || !strings.Contains(j.LastError, "duplicate key") {
		t.Fatalf("%+v", j)
	}
	age()
	pass()
	age()
	pass()
	j := jobsOf(t, d)["97:rebuild"]
	if j.State != online.StateParked || j.Attempts != 3 || tries.Load() != 3 {
		t.Fatalf("after three attempts: %+v, tries %d", j, tries.Load())
	}
	pass()
	if tries.Load() != 3 {
		t.Fatal("a parked step was tried again")
	}
	e := &Engine{db: d, schema: 97}
	if info, _ := e.schemaInfo(ctx); info.Online != "attention" {
		t.Fatalf("a parked step: %q", info.Online)
	}
	if d1, d2, d3 := online.RetryDelay(1), online.RetryDelay(2), online.RetryDelay(40); d2 != 2*d1 || d3 != 3_600_000 {
		t.Fatalf("the waits do not double to a cap: %d %d %d", d1, d2, d3)
	}
	// A person retries it, with a reason, after fixing what was wrong.
	insp := &Inspected{d: d}
	if err := insp.RetryStep(97, "rebuild", "", "x"); err == nil {
		t.Fatal("a retry with no one named")
	}
	if err := insp.RetryStep(97, "rebuild", "ada", "removed the duplicates"); err != nil {
		t.Fatal(err)
	}
	if j := jobsOf(t, d)["97:rebuild"]; j.State != online.StateWaiting || j.Attempts != 0 {
		t.Fatalf("%+v", j)
	}
	succeed.Store(true)
	pass()
	if j := jobsOf(t, d)["97:rebuild"]; j.State != online.StateDone {
		t.Fatalf("%+v", j)
	}
	acts, err := (online.Actions{Q: d.DB, PG: true}).Unaudited(ctx)
	if err != nil || len(acts) != 1 || acts[0].Action != "retry" || acts[0].Actor != "ada" || acts[0].Step != "rebuild" {
		t.Fatalf("the decision was not recorded for the audit log: %+v %v", acts, err)
	}
}

// Rows an older server writes behind the cursor, without the new column, are filled by the closing sweep, and the validate step
// then holds until no older server is running.
func TestBackfillSweepsRowsWrittenBehindTheCursorAndValidateWaitsForOlderServers(t *testing.T) {
	needOnlinePG(t)
	m := fxOnline()
	m.m.steps = []onlineStep{
		backfillStep("fill-base", fxBackfill, `UPDATE fx_items SET base_id = 'b' WHERE base_id IS NULL`),
		addConstraintStep("add-check", "fx_items", "fx_items_base_set", "CHECK (base_id IS NOT NULL)", ""),
		validateStep("validate-check", "fx_items", "fx_items_base_set"),
	}
	withOnline(t, m)
	d := openFixture(t, testdb.Empty(t), 97)
	ctx := context.Background()
	var older atomic.Int64
	older.Store(1)
	r := testRunner(d, 97, "a")
	r.serversBelow = func(context.Context, int) ([]string, error) { return make([]string, older.Load()), nil }
	inserted := false
	r.hook = func(point string, j online.Job) error {
		if point == "batch" && j.RowsDone >= 1500 && !inserted {
			inserted = true // a server that does not know the column writes a row behind the cursor
			if _, err := d.Exec(`INSERT INTO fx_items(id, n) VALUES ('k0000000', 1)`); err != nil {
				t.Error(err)
			}
		}
		return nil
	}
	open, _, err := r.runPending(ctx)
	if err != nil || open != 1 {
		t.Fatalf("with an older server running: open %d, %v", open, err)
	}
	jobs := jobsOf(t, d)
	if jobs["97:fill-base"].State != "done" || jobs["97:add-check"].State != "done" || jobs["97:validate-check"].State != "waiting" ||
		!strings.Contains(jobs["97:validate-check"].LastError, "do not know schema 97") {
		t.Fatalf("%+v", jobs)
	}
	if n := fxCount(t, d, `SELECT COUNT(*) FROM fx_items WHERE base_id IS NULL`); n != 0 {
		t.Fatalf("%d rows written behind the cursor were not filled", n)
	}
	older.Store(0)
	if open, _, err = r.runPending(ctx); err != nil || open != 0 {
		t.Fatalf("with none: open %d, %v: %+v", open, err, jobsOf(t, d)["97:validate-check"])
	}
}

// A contract migration is held until an operator releases it; the minimum code schema is raised before its first step; the roster
// shows servers whatever role they connect as.
func TestContractIsHeldUntilReleasedAndRaisesTheMinimumBeforeItsFirstStep(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, fxOnline(), fxContract())
	d := openFixture(t, testdb.Empty(t), 98)
	ctx := context.Background()
	r := testRunner(d, 98, "a")
	if open, _, err := r.runPending(ctx); err != nil || open != 1 {
		t.Fatalf("%d %v", open, err)
	}
	j := jobsOf(t, d)["98:key"]
	if j.State != "waiting" || !strings.Contains(j.LastError, "waiting for release") || !strings.Contains(j.LastError, "--release 98") {
		t.Fatalf("a contract migration with its conditions met and no release: %+v", j)
	}
	if info, _ := readSchema(d); info.Minimum >= 98 {
		t.Fatalf("minimum %d before the release", info.Minimum)
	}
	if info, _ := (&Engine{db: d, schema: 98}).schemaInfo(ctx); info.Online != "attention" {
		t.Fatalf("readiness while it waits for a release: %q", info.Online)
	}
	insp := &Inspected{d: d}
	if _, err := insp.ReleaseContract(98, "ada", ""); err == nil {
		t.Fatal("a release with no reason")
	}
	if _, err := insp.ReleaseContract(97, "ada", "x"); err == nil {
		t.Fatal("a release of a migration that is not a contract")
	}
	warn, err := insp.ReleaseContract(98, "ada", "backup taken, window open")
	if err != nil || !strings.Contains(warn, "no rollback") || !strings.Contains(warn, "before the roster") {
		t.Fatalf("%q %v", warn, err)
	}
	var minAtFirstStep int
	r.hook = func(point string, j online.Job) error {
		if point == "acquired" && j.Migration == 98 {
			info, _ := readSchema(d)
			minAtFirstStep = info.Minimum
		}
		return nil
	}
	if open, _, err := r.runPending(ctx); err != nil || open != 0 {
		t.Fatalf("after the release: %d %v", open, err)
	}
	if minAtFirstStep != 98 {
		t.Fatalf("the minimum was %d when the contract's first step began: an older build could still start in the middle of it", minAtFirstStep)
	}
}

// A server that connects as another role, or one that is down and returns, is seen through the roster; a row that has not been
// heard from for a minute is not.
func TestOlderServersAreSeenThroughTheRoster(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, fxOnline(), fxContract())
	d := openFixture(t, testdb.Empty(t), 98)
	ctx := context.Background()
	e := &Engine{db: d, schema: 98}
	roster := online.Roster{Q: d.DB, PG: true}
	if err := roster.Beat(ctx, "other-role-server", "v1", 96, "server"); err != nil {
		t.Fatal(err)
	}
	if err := roster.Beat(ctx, "current-server", "v2", 98, "server"); err != nil {
		t.Fatal(err)
	}
	// (The connections of the shared database that name an older schema are in the list too; only this row is looked at.)
	has := func(list []string, id string) string {
		for _, l := range list {
			if strings.Contains(l, id) {
				return l
			}
		}
		return ""
	}
	got, err := e.olderThan(ctx, 98)
	if l := has(got, "other-role-server"); err != nil || l == "" || !strings.Contains(l, "schema 96") || has(got, "current-server") != "" {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := d.Exec(`UPDATE cell_servers SET seen_at = 1 WHERE server_id = 'other-role-server'`); err != nil {
		t.Fatal(err)
	}
	if got, _ = e.olderThan(ctx, 98); has(got, "other-role-server") != "" {
		t.Fatalf("a server not heard from for a minute is counted: %v", got)
	}
	if err := roster.Prune(ctx, 1000); err != nil {
		t.Fatal(err)
	}
	if n := fxCount(t, d, `SELECT COUNT(*) FROM cell_servers WHERE server_id = 'other-role-server'`); n != 0 {
		t.Fatal("a silent row was not pruned")
	}
}

// The steps of an older migration are finished before a later migration's; a contract that has not started does not hold the later
// ones back.
func TestOlderMigrationsStepsAreFinishedFirst(t *testing.T) {
	needOnlinePG(t)
	var failFirst atomic.Bool
	failFirst.Store(true)
	var laterRan atomic.Int64
	first := stubStep("first", func(ctx context.Context, r *online.Env) error {
		if failFirst.Load() {
			return errors.New("not yet")
		}
		return nil
	})
	later := stubStep("later", func(ctx context.Context, r *online.Env) error { laterRan.Add(1); return nil })
	withOnline(t, stubMigration(97, first), stubMigration(98, later))
	d := openFixture(t, testdb.Empty(t), 98)
	r := testRunner(d, 98, "a")
	if _, _, err := r.runPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if laterRan.Load() != 0 {
		t.Fatal("a later migration's step ran while an older one's was not done")
	}
	failFirst.Store(false)
	expireFailed(t, d)
	if open, _, err := r.runPending(context.Background()); err != nil || open != 0 || laterRan.Load() != 1 {
		t.Fatalf("open %d, later ran %d, %v", open, laterRan.Load(), err)
	}
}

func expireFailed(t *testing.T, d *dbx) {
	t.Helper()
	if _, err := d.Exec(`UPDATE migration_jobs SET finished_at = 1 WHERE state = 'failed'`); err != nil {
		t.Fatal(err)
	}
}

// A shipped online migration whose step is changed afterwards is refused at start, as an edited statement is.
func TestAChangedStepOfAnAppliedOnlineMigrationIsRefusedAtStart(t *testing.T) {
	withOnline(t, fxOnline())
	addr := testdb.Empty(t)
	d := openFixture(t, addr, 97)
	d.Close()
	changed := fxOnline()
	changed.m.steps = append([]onlineStep(nil), changed.m.steps...)
	changed.m.steps[1].Text = []string{"CREATE UNIQUE INDEX CONCURRENTLY fx_items_other ON fx_items (id, base_id)"}
	changed.m.steps[1].SQLite = "CREATE UNIQUE INDEX fx_items_other ON fx_items (id, base_id)" // each database hashes its own form
	withOnline(t, changed)
	_, _, err := openDB(addr, 0, 97, quiet())
	if err == nil || !strings.Contains(err.Error(), "ledger does not match") || !strings.Contains(err.Error(), "migration 97") {
		t.Fatalf("a changed step was not refused: %v", err)
	}
}

// The registration refuses a contract that needs a startup migration, a step that did not come from a constructor, and a hand
// written step that merely carries the batch marker.
func TestOnlineRegistrationRefusesAHandWrittenStepAndANeedThatIsNotOnline(t *testing.T) {
	refused := func(name string, ms ...listedOnline) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s was accepted", name)
			}
		}()
		indexOnline(ms)
	}
	hand := onlineStep{Name: "fill", RunsAs: online.RunsAsApp, Backfill: true, Batch: 1000, Text: []string{"UPDATE t SET c = 1 WHERE k > <cursor> AND k <= <batch end>"}}
	refused("a step written by hand", listedOnline{97, onlineMigration{kind: kindOnline, compat: additive, steps: []onlineStep{hand}}})
	refused("a contract that needs a startup migration", listedOnline{98, onlineMigration{kind: kindContract, compat: breaking, needs: []int{95},
		steps: []onlineStep{backfillStep("s", fxBackfill, "")}}})
	refused("a contract that needs a migration that is not listed", listedOnline{98, onlineMigration{kind: kindContract, compat: breaking, needs: []int{97},
		steps: []onlineStep{backfillStep("s", fxBackfill, "")}}})
}

// A server that starts writes its row of the roster, with its build and the newest schema it knows.
func TestAServerWritesItsRowOfTheRoster(t *testing.T) {
	needOnlinePG(t)
	e := mustOpenAs(t, testdb.Empty(t), newClock(), 0, &syncBuffer{})
	var schema int
	var roles string
	if err := e.db.QueryRow(`SELECT schema_known, roles FROM cell_servers WHERE server_id = ?`, e.instance).Scan(&schema, &roles); err != nil || schema != len(migrations) || roles != "server" {
		t.Fatalf("the roster row: schema %d roles %q %v", schema, roles, err)
	}
}

// A panic inside a step is a failed step: recorded with its reason, counted toward parking, its lease let go and its lock released.
func TestAPanicInsideAStepIsAFailureNotAHang(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, stubMigration(97, stubStep("boom", func(ctx context.Context, r *online.Env) error { panic("index out of range") })))
	d := openFixture(t, testdb.Empty(t), 97)
	ctx := context.Background()
	r := testRunner(d, 97, "a")
	r.ttl = 30 * time.Millisecond // a heartbeat that kept renewing would show within a few of these
	var logs syncBuffer
	r.log = slog.New(slog.NewTextHandler(&logs, nil))
	for i := 1; i <= 3; i++ {
		if _, _, err := r.runPending(ctx); err != nil {
			t.Fatal(err)
		}
		j := jobsOf(t, d)["97:boom"]
		if j.Attempts != i || j.Holder != "" || j.LeaseUntil != 0 || !strings.Contains(j.LastError, "panicked") {
			t.Fatalf("after %d panics: %+v", i, j)
		}
		expireFailed(t, d)
	}
	if j := jobsOf(t, d)["97:boom"]; j.State != online.StateParked {
		t.Fatalf("three panics did not park the step: %+v", j)
	}
	if out := logs.String(); !strings.Contains(out, "index out of range") || !strings.Contains(out, "online_hardening_test.go") || !strings.Contains(out, "goroutine") {
		t.Fatalf("the panic was recorded without its stack:\n%s", out)
	}
	time.Sleep(100 * time.Millisecond)
	if j := jobsOf(t, d)["97:boom"]; j.LeaseUntil != 0 || j.Holder != "" {
		t.Fatalf("something still renews the lease: %+v", j)
	}
	release, got, err := online.StepLock(ctx, d.DB, 97, 0)
	if err != nil || !got {
		t.Fatalf("the step's lock was not released: %v %v", got, err)
	}
	release.Release()
	if info, _ := (&Engine{db: d, schema: 97}).schemaInfo(ctx); info.Online != "attention" {
		t.Fatalf("readiness: %q", info.Online)
	}
}

// A step whose advisory lock's connection is gone is stopped and failed: it is no longer protected from a second server.
func TestAStepWhoseLockConnectionIsGoneIsStoppedAndFailed(t *testing.T) {
	needOnlinePG(t)
	block := stubStep("block", func(ctx context.Context, r *online.Env) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(8 * time.Second):
			return errors.New("nobody noticed that the lock was gone")
		}
	})
	withOnline(t, stubMigration(97, block))
	d := openFixture(t, testdb.Empty(t), 97)
	ctx := context.Background()
	r := testRunner(d, 97, "a")
	r.ttl = 90 * time.Millisecond
	r.hook = func(point string, j online.Job) error {
		if point == "acquired" {
			go func() { // the connection that holds the lock is cut
				_, err := d.Exec(`SELECT pg_terminate_backend(pid) FROM pg_locks WHERE locktype = 'advisory' AND classid = $1::oid AND objid = 9700 AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`, store.LockClassOnline)
				if err != nil {
					t.Error(err)
				}
			}()
		}
		return nil
	}
	if _, _, err := r.runPending(ctx); err != nil {
		t.Fatal(err)
	}
	j := jobsOf(t, d)["97:block"]
	if j.State != online.StateFailed || j.Attempts != 1 || strings.Contains(j.LastError, "nobody noticed") ||
		!(strings.Contains(j.LastError, "holds the step's lock is gone") || strings.Contains(j.LastError, "not held by this connection")) {
		t.Fatalf("%+v", j)
	}
}

// The runner is alive in the roster for as long as a step runs, however long the step.
func TestTheRunnerHeartbeatsTheRosterWhileAStepRuns(t *testing.T) {
	needOnlinePG(t)
	long := stubStep("long", func(ctx context.Context, r *online.Env) error {
		for i := 0; i < 100; i++ {
			var n int
			if err := r.DB.QueryRowContext(ctx, `SELECT count(*) FROM cell_servers WHERE roles = 'online-runner'`).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return nil
			}
			time.Sleep(20 * time.Millisecond)
		}
		return errors.New("the runner said nothing to the roster while the step ran")
	})
	withOnline(t, stubMigration(97, long))
	d := openFixture(t, testdb.Empty(t), 97)
	r := testRunner(d, 97, "a")
	r.ttl = 60 * time.Millisecond
	if _, _, err := r.runPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if j := jobsOf(t, d)["97:long"]; j.State != online.StateDone {
		t.Fatalf("%+v", j)
	}
}

// A server that stops cleanly removes its row of the roster.
func TestACleanShutdownRemovesTheRowOfTheRoster(t *testing.T) {
	needOnlinePG(t)
	addr := testdb.Empty(t)
	e, err := openAs(t, addr, newClock(), 0, &syncBuffer{})
	if err != nil {
		t.Fatal(err)
	}
	id := e.instance
	if n := fxCount(t, e.db, `SELECT COUNT(*) FROM cell_servers WHERE server_id = '`+id+`'`); n != 1 {
		t.Fatalf("no row while running: %d", n)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	other := openFixture(t, addr, len(migrations))
	if n := fxCount(t, other, `SELECT COUNT(*) FROM cell_servers WHERE server_id = '`+id+`'`); n != 0 {
		t.Fatalf("the row of a server that stopped is still there: %d", n)
	}
}

// A heartbeat that cannot be written is logged when it begins, not every time.
func TestAFailingHeartbeatIsLoggedOnceNotEveryTime(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, fxOnline())
	d := openFixture(t, testdb.Empty(t), 97)
	var buf syncBuffer
	r := testRunner(d, 97, "a")
	r.log = slog.New(slog.NewTextHandler(&buf, nil))
	d.DB.Close() // every write now fails
	for i := 0; i < 5; i++ {
		r.beat(context.Background())
	}
	if n := strings.Count(buf.String(), "could not write its heartbeat"); n != 1 {
		t.Fatalf("logged %d times:\n%s", n, buf.String())
	}
}

// A retry changes the job and records the decision together: if the record cannot be written, the step is still parked.
func TestARetryAndItsRecordAreOneTransaction(t *testing.T) {
	needOnlinePG(t)
	withOnline(t, stubMigration(97, stubStep("s", func(ctx context.Context, r *online.Env) error { return errors.New("x") })))
	d := openFixture(t, testdb.Empty(t), 97)
	if _, err := d.Exec(`UPDATE migration_jobs SET state = 'parked', attempts = 6 WHERE job = '97:s'`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DROP TABLE migration_actions`); err != nil {
		t.Fatal(err)
	}
	if err := (&Inspected{d: d}).RetryStep(97, "s", "ada", "fixed"); err == nil {
		t.Fatal("a retry with no way to record it was accepted")
	}
	if j := jobsOf(t, d)["97:s"]; j.State != online.StateParked || j.Attempts != 6 {
		t.Fatalf("the retry changed the job and its record was not written: %+v", j)
	}
}
