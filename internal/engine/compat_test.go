package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// Upgrades that can be rolled back. A database written by this build must
// still serve a build that knows one schema less, as long as every
// migration since is additive: that is what lets a canary, or a rolling
// upgrade, go back to the old version after the new one has migrated.
//
// The "older build" here is this code limited to the migrations and events
// of schema N-1 (Options.schema), as a release built with schemaLimit is.
// When a new migration is added, these tests then check the previous
// release's behaviour against it.

// openAs opens an engine that knows only schemas 1..schema (0: all), with
// its log in buf.
func openAs(t *testing.T, addr string, clk *clock, schema int, buf *syncBuffer) (*Engine, error) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(buf, nil))
	return Open(Options{Database: addr, LeaseTTL: ttl, Now: clk.Now, Logger: log, schema: schema})
}

// retrofitWallColumns (called by the tests that lease with an older build and never upgrade the database afterwards) gives a database that a test limits to an old schema the columns and keys the wall brought to the
// roster (schema 82) and the caches (schema 90), so that the build under test, which is the current code with an older
// schema number, can lease and cache. The roster and the caches are the current build's, as the engine's own statements
// are: what these tests prove (an older build leaves what it does not understand alone, history is kept) is about the runs.
func retrofitWallColumns(t *testing.T, e *Engine) {
	t.Helper()
	for _, c := range []struct{ table, index string }{
		{"runners", "CREATE UNIQUE INDEX IF NOT EXISTS runners_base_id ON runners(base_id, id)"},
		{"runner_identities", ""},
		{"caches", "CREATE UNIQUE INDEX IF NOT EXISTS caches_base_id ON caches(base_id, id)"},
		{"cache_usage", "CREATE UNIQUE INDEX IF NOT EXISTS cache_usage_base_project ON cache_usage(base_id, project)"},
		{"cache_policy", "CREATE UNIQUE INDEX IF NOT EXISTS cache_policy_base_project ON cache_policy(base_id, project)"},
	} {
		if _, err := e.db.Exec(`SELECT 1 FROM ` + c.table + ` LIMIT 0`); err != nil {
			continue // the table does not exist at this schema
		}
		if _, err := e.db.Exec(`SELECT base_id FROM ` + c.table + ` LIMIT 0`); err == nil {
			continue
		}
		if _, err := e.db.Exec(`ALTER TABLE ` + c.table + ` ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default'`); err != nil {
			t.Fatal(err)
		}
		if c.index != "" {
			if _, err := e.db.Exec(c.index); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func mustOpenAs(t *testing.T, addr string, clk *clock, schema int, buf *syncBuffer) *Engine {
	t.Helper()
	e, err := openAs(t, addr, clk, schema, buf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

func TestMigrationsDeclareTheirCompatibility(t *testing.T) {
	for i, m := range migrations {
		if m.compat != additive && m.compat != breaking {
			t.Errorf("migration %d has no compatibility class", i+1)
		}
	}
	if migrations[0].compat != breaking {
		t.Error("migration 1 is breaking: there is no older schema")
	}
	// Every event type belongs to a schema this build knows.
	for typ, since := range eventSince {
		if since < 1 || since > len(migrations) {
			t.Errorf("event %s is from schema %d, which is not a migration", typ, since)
		}
	}
	if got := minimumFor(len(migrations)); got != 7 {
		t.Errorf("minimum for the current schema is %d, want 7 (the newest breaking migration)", got)
	}
}

// The heart of it: a database at schema N, written by this build, is
// opened by a build that knows N-1. It starts, says once that the database
// is newer, runs a run end to end, and leaves alone a run whose pipeline
// declares test reports, which it does not know, while a server of schema N
// finishes it and stores its results. A run of its own that a newer server
// cancelled by superseding it reads as an ordinary cancelled run.
// It checks schema 10 (test reports) against a build of schema 9;
// TestOlderBuildLeavesTriggerRunsAlone checks schema 13 against 12.
// TestOlderBuildLeavesDeployRunsAlone checks schema 11 against 10.
func TestOlderBuildRunsAgainstNewerAdditiveSchema(t *testing.T) {
	n := schemaTests
	if migrations[n-1].compat != additive {
		t.Skipf("migration %d is breaking: no older build may run against it", n)
	}
	clk := &clock{t: time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)}
	addr := testdb.New(t)

	// This build creates the database and a finished run with test
	// results, and starts a run whose pipeline declares test reports.
	var newLog syncBuffer
	cur := mustOpenAs(t, addr, clk, n, &newLog)
	retrofitWallColumns(t, cur)
	orig := create(t, cur, reportsLinear, Trigger{Event: "manual"})
	for range 3 {
		finishTests(t, cur, take(t, cur), "succeeded", junitFile("reports/unit.xml", "pass", "fail"))
	}
	re := struct{ ID string }{create(t, cur, reportsLinear, Trigger{Event: "manual"})}
	if info, _ := cur.Schema(context.Background()); info.Database != n || info.Minimum > n-1 {
		t.Fatalf("schema after migrating: %+v", info)
	}

	// The older build starts against it, and says so once.
	var oldLog syncBuffer
	old := mustOpenAs(t, addr, clk, n-1, &oldLog)
	info, err := old.Schema(context.Background())
	if err != nil || info.Code != n-1 || info.Database != n || !info.Compatible() {
		t.Fatalf("older build's view of the schema: %+v, %v", info, err)
	}
	if c := strings.Count(oldLog.String(), "running against a database written by a newer version"); c != 1 {
		t.Fatalf("the older build said %d times that the database is newer:\n%s", c, oldLog.String())
	}

	// It sees both runs with reports but does not understand them, and
	// leaves them alone: it would not collect the reports.
	for _, id := range []string{orig, re.ID} {
		d, err := old.GetRun(id)
		if err != nil {
			t.Fatal(err)
		}
		if !d.NeedsNewerServer || len(d.NotUnderstood) == 0 || !strings.Contains(d.NotUnderstood[0], "reports") {
			t.Fatalf("older build's view of a run with reports: needs newer %v, not understood %v", d.NeedsNewerServer, d.NotUnderstood)
		}
		if d.Tests != nil {
			t.Fatalf("older build read test totals it does not know: %+v", d.Tests)
		}
	}
	if err := old.Cancel(re.ID, "ann"); !errors.Is(err, ErrNeedsNewer) {
		t.Fatalf("older build canceled a run it does not understand: %v", err)
	}
	if _, err := old.CreateRun(NewRun{Project: "demo", Pipeline: parse(t, reportsLinear), Trigger: Trigger{Event: "manual"},
		Source: Source{Kind: "dir", Path: "/tmp"}}); !errors.Is(err, ErrConflict) {
		t.Fatalf("older build made a run with reports, which it does not know: %v", err)
	}

	// A push run the older build made is superseded by the newer build;
	// the older build reads it as cancelled, and lists every run.
	pushed := create(t, old, linear, Trigger{Event: "push", Ref: "refs/heads/dev", Branch: "dev", SHA: "d1"})
	create(t, cur, "supersede: true\n"+reportsLinear, Trigger{Event: "push", Ref: "refs/heads/dev", Branch: "dev", SHA: "d2"})
	want(t, statuses(t, old, pushed), "run", "canceled", "a", "canceled")
	if runs, err := old.ListRuns(RunFilter{}); err != nil || len(runs) != 4 {
		t.Fatalf("older build's list: %d runs, %v", len(runs), err)
	}

	// A normal run, end to end, on the older build alone: created, every
	// step leased, started, logged and finished, outputs passed on. It
	// never gets the queued steps of the runs it does not understand.
	id := create(t, old, linear, Trigger{Event: "manual"})
	for _, step := range []string{"a", "b", "c"} {
		j := take(t, old)
		if j.RunID != id || j.StepID != step {
			t.Fatalf("older build leased %s/%s, want %s/%s", j.RunID, j.StepID, id, step)
		}
		if j.Reports != nil {
			t.Fatalf("older build asked a runner to collect reports: %+v", j.Reports)
		}
		if step == "b" && j.Env["LAUNCHWAY_NEEDS_A_OUT"] != "from a" {
			t.Fatalf("b did not receive a's output: %v", j.Env)
		}
		if err := old.AppendLogs(j.LeaseID, []LogLine{{Text: "working on " + step}}); err != nil {
			t.Fatal(err)
		}
		// A runner that knows reports sends none for a job that asks for
		// none; if one did, the older build would ignore them.
		res := Result{Outcome: "succeeded", Outputs: map[string]string{"out": "from " + step},
			Tests: &CollectedReports{Files: []ReportFile{junitFile("x.xml", "pass")}}}
		if err := old.Finish(j.LeaseID, res); err != nil {
			t.Fatal(err)
		}
	}
	none(t, old)
	want(t, statuses(t, old, id), "run", "succeeded", "a", "succeeded", "b", "succeeded", "c", "succeeded")
	if lines, _, _ := old.Logs(id, "c", 0, 0, 0); len(lines) != 1 {
		t.Fatalf("logs on the older build: %+v", lines)
	}
	if evs, _ := old.Events(id); hasTests(evs) {
		t.Fatal("the older build recorded test results")
	}
	// Why a run was cancelled is a schema-9 column, which both read.
	if sum, _ := cur.Summary(pushed); sum.CancelReason == "" || sum.SupersededBy == "" {
		t.Fatalf("newer build's view of the superseded run: %+v", sum)
	}

	// Meanwhile the newer build carries the run with reports on (and the
	// run that superseded the push), storing its results, and reads the
	// older build's run as it would its own.
	for range 6 {
		j := take(t, cur)
		if j.RunID == re.ID {
			if j.Reports == nil || j.Reports.Tests[0] != "reports/*.xml" {
				t.Fatalf("the newer build's job for a step with reports: %+v", j.Reports)
			}
			finishTests(t, cur, j, "succeeded", junitFile("reports/unit.xml", "pass", "pass", "skip"))
			continue
		}
		ok(t, cur, j, nil)
	}
	none(t, cur)
	want(t, statuses(t, cur, re.ID), "run", "succeeded", "a", "succeeded", "b", "succeeded", "c", "succeeded")
	want(t, statuses(t, cur, id), "run", "succeeded")
	if sum, _ := cur.Summary(re.ID); sum.Tests == nil || sum.Tests.Total != 9 || sum.Tests.Skipped != 3 {
		t.Fatalf("newer build's totals for the run with reports: %+v", sum.Tests)
	}
	// The older build still lists everything, results and all.
	if runs, err := old.ListRuns(RunFilter{}); err != nil || len(runs) != 5 {
		t.Fatalf("older build's list at the end: %d runs, %v", len(runs), err)
	}

	// Restarting the older build: it starts again, and says so again.
	old.Close()
	var again syncBuffer
	mustOpenAs(t, addr, clk, n-1, &again)
	if !strings.Contains(again.String(), "running against a database written by a newer version") {
		t.Fatalf("restarted older build: %s", again.String())
	}
}

// A step.finished event with a test summary, as a newer server writes it,
// on a run whose pipeline an older build understands: the older build
// ignores the summary and carries the run on.
func TestOlderBuildIgnoresTestSummaries(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)}
	addr := testdb.New(t)
	var buf syncBuffer
	cur := mustOpenAs(t, addr, clk, 0, &buf)
	id := create(t, cur, linear, Trigger{Event: "manual"})
	j := take(t, cur)
	if err := cur.Finish(j.LeaseID, Result{Outcome: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	// As a newer server would record it, summary and all.
	if _, err := cur.db.Exec(`UPDATE events SET data = ? WHERE run_id = ? AND type = 'step.finished'`,
		`{"step":"a","attempt":1,"outcome":"succeeded","tests":{"total":2,"passed":2,"files":[{"path":"r.xml","cases":2}],"stored":2}}`, id); err != nil {
		t.Fatal(err)
	}
	old := mustOpenAs(t, addr, clk, schemaTests-1, &buf)
	d, err := old.GetRun(id)
	if err != nil || d.NeedsNewerServer || len(d.NotUnderstood) > 0 {
		t.Fatalf("older build's view: %+v, %v", d, err)
	}
	for range 2 {
		ok(t, old, take(t, old), nil)
	}
	want(t, statuses(t, old, id), "run", "succeeded")
}

// A build older than the database's minimum refuses to start, and says
// which schema it needs.
func TestBuildBelowTheMinimumRefuses(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)}
	addr := testdb.New(t)
	var buf syncBuffer
	cur := mustOpenAs(t, addr, clk, 0, &buf)
	n := len(migrations)
	minimum := minimumFor(n)

	_, err := openAs(t, addr, clk, minimum-1, &buf)
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("needs a Launchway build that knows schema %d or newer; this build knows schema %d", minimum, minimum-1)) {
		t.Fatalf("a build below the minimum: %v", err)
	}

	// A future release applies a breaking migration N+1: this build now
	// refuses too, and a running one reports that it cannot carry on.
	if _, err := cur.db.Exec(`UPDATE meta SET value = ? WHERE key = 'schema_version'`, fmt.Sprint(n+1)); err != nil {
		t.Fatal(err)
	}
	if _, err := cur.db.Exec(`UPDATE meta SET value = ? WHERE key = 'schema_min'`, fmt.Sprint(n+1)); err != nil {
		t.Fatal(err)
	}
	_, err = openAs(t, addr, clk, 0, &buf)
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("schema %d or newer", n+1)) {
		t.Fatalf("this build against a breaking schema %d: %v", n+1, err)
	}
	info, err := cur.Schema(context.Background())
	if err != nil || info.Compatible() || !strings.Contains(info.Refusal(), "Run a newer version") {
		t.Fatalf("a running server's view after a breaking migration: %+v, %v", info, err)
	}
}

// A database migrated by builds before schema 8 has no minimum stored; it
// is worked out from the migrations' classes, and stored by the next
// migration.
func TestMinimumOfADatabaseFromBeforeSchema8(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)}
	addr := testdb.New(t)
	var buf syncBuffer
	old := mustOpenAs(t, addr, clk, 7, &buf)
	if _, err := old.db.Exec(`DELETE FROM meta WHERE key = 'schema_min'`); err != nil {
		t.Fatal(err)
	}
	if info, err := old.Schema(context.Background()); err != nil || info.Database != 7 || info.Minimum != 7 {
		t.Fatalf("schema 7 without a stored minimum: %+v, %v", info, err)
	}
	old.Close()
	cur := mustOpenAs(t, addr, clk, 0, &buf)
	var v string
	if err := cur.db.QueryRow(`SELECT value FROM meta WHERE key = 'schema_min'`).Scan(&v); err != nil || v != "7" {
		t.Fatalf("stored minimum %q, %v", v, err)
	}
}

// Servers starting at the same moment, on an empty database and on one an
// older release left: each migration is applied by exactly one of them,
// while the others wait, and all of them start.
func TestConcurrentStartupsMigrateOnce(t *testing.T) {
	for _, from := range []int{0, 5, len(migrations) - 1} {
		t.Run(fmt.Sprintf("from schema %d", from), func(t *testing.T) {
			clk := &clock{t: time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)}
			addr := testdb.New(t)
			var buf syncBuffer
			switch {
			case from == len(migrations)-1:
				// The previous release, with a run in flight.
				e := mustOpenAs(t, addr, clk, from, &buf)
				create(t, e, linear, Trigger{Event: "manual"})
				e.Close()
			case from > 0:
				// An older release's schema (this code cannot act as one).
				d, _, err := openDB(addr, 0, from, slog.New(slog.NewTextHandler(&buf, nil)))
				if err != nil {
					t.Fatal(err)
				}
				d.Close()
			}
			const servers = 4
			logs := make([]syncBuffer, servers)
			engines := make([]*Engine, servers)
			errs := make([]error, servers)
			var wg sync.WaitGroup
			start := make(chan struct{})
			for i := range servers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					engines[i], errs[i] = openAs(t, addr, clk, 0, &logs[i])
				}()
			}
			close(start)
			wg.Wait()
			applied := map[string]int{}
			re := regexp.MustCompile(`applied a database migration" schema=(\d+)`)
			for i := range servers {
				if errs[i] != nil {
					t.Fatalf("server %d did not start: %v", i, errs[i])
				}
				defer engines[i].Close()
				for _, m := range re.FindAllStringSubmatch(logs[i].String(), -1) {
					applied[m[1]]++
				}
			}
			for v := from + 1; v <= len(migrations); v++ {
				if applied[fmt.Sprint(v)] != 1 {
					t.Errorf("migration %d was applied %d times, want once (all: %v)", v, applied[fmt.Sprint(v)], applied)
				}
			}
			if len(applied) != len(migrations)-from {
				t.Errorf("migrations applied: %v", applied)
			}
			// They all work: one creates a run, another runs it, and the
			// run left in flight by the older release, if any.
			id := create(t, engines[0], linear, Trigger{Event: "manual"})
			last := engines[servers-1]
			for j := leaseAs(t, last, runner); j != nil; j = leaseAs(t, last, runner) {
				ok(t, last, j, nil)
			}
			runs, err := engines[1].ListRuns(RunFilter{})
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range runs {
				want(t, statuses(t, engines[1], r.ID), "run", "succeeded")
			}
			if len(runs) == 0 || runs[0].ID != id {
				t.Fatalf("runs: %+v", runs)
			}
		})
	}
}

// Events and pipelines a newer server wrote that this one does not
// understand: the run is marked as needing a newer server and left alone,
// and every other run carries on. Each case changes one run's log the way
// a newer server might.
func TestRunsThisServerDoesNotUnderstandAreLeftAlone(t *testing.T) {
	cases := []struct {
		name, want string
		change     func(t *testing.T, e *Engine, runID string)
	}{
		{"an unknown event type", "event type step.teleported", func(t *testing.T, e *Engine, runID string) {
			appendRaw(t, e, runID, "step.teleported", `{"step":"a","to":"elsewhere"}`)
		}},
		{"an event that needs a newer schema", "needs schema 99", func(t *testing.T, e *Engine, runID string) {
			appendRaw(t, e, runID, "run.cancel_requested", `{"actor":"x","requires":99,"scope":"steps a"}`)
		}},
		{"an unknown pipeline key", `unknown field "matrix"`, func(t *testing.T, e *Engine, runID string) {
			rewriteCreated(t, e, runID, `"run":"a"`, `"run":"a","matrix":{"os":["linux","mac"]}`)
		}},
		{"an unknown step kind", `step kind "trigger"`, func(t *testing.T, e *Engine, runID string) {
			rewriteCreated(t, e, runID, `"id":"b",`, `"id":"b","kind":"trigger",`)
		}},
		{"an unknown run status", `run status "superseded"`, func(t *testing.T, e *Engine, runID string) {
			appendRaw(t, e, runID, "run.finished", `{"status":"superseded"}`)
		}},
		{"an unknown step outcome", `step outcome "flaky"`, func(t *testing.T, e *Engine, runID string) {
			appendRaw(t, e, runID, "step.finished", `{"step":"a","attempt":1,"outcome":"flaky"}`)
		}},
		{"a step the pipeline does not have", "step zz, which is not in the pipeline", func(t *testing.T, e *Engine, runID string) {
			appendRaw(t, e, runID, "step.queued", `{"step":"zz","attempt":1}`)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, clk := newEngine(t)
			strange := create(t, e, linear, Trigger{Event: "manual"}) // a is queued
			tc.change(t, e, strange)
			other := create(t, e, linear, Trigger{Event: "manual"})

			d, err := e.GetRun(strange)
			if err != nil {
				t.Fatal(err)
			}
			if !d.NeedsNewerServer || !strings.Contains(strings.Join(d.NotUnderstood, "; "), tc.want) {
				t.Fatalf("not understood: %v, want %q", d.NotUnderstood, tc.want)
			}
			// Nothing changes it...
			for name, err := range map[string]error{
				"cancel": e.Cancel(strange, "x"),
				"resume": e.Resume(strange, "x"),
			} {
				if !errors.Is(err, ErrNeedsNewer) {
					t.Fatalf("%s: %v", name, err)
				}
			}
			if _, err := e.Rerun(RerunRequest{Run: strange, From: "a", Actor: "x"}); !errors.Is(err, ErrNeedsNewer) {
				t.Fatalf("re-run: %v", err)
			}
			before, _ := e.Events(strange)
			// ...while the other run goes from start to end.
			for _, step := range []string{"a", "b", "c"} {
				j := take(t, e)
				if j.RunID != other || j.StepID != step {
					t.Fatalf("leased %s/%s, want %s/%s", j.RunID, j.StepID, other, step)
				}
				ok(t, e, j, nil)
			}
			none(t, e)
			clk.Add(time.Hour)
			e.reap()
			e.expireWaits()
			want(t, statuses(t, e, other), "run", "succeeded")
			after, _ := e.Events(strange)
			if len(after) != len(before) {
				t.Fatalf("the run was changed: %d events, then %d", len(before), len(after))
			}
		})
	}
}

// A lease held on a run this server does not understand is left for a
// newer server to expire, and the runner's report is refused.
func TestLeasesOfRunsNotUnderstoodAreLeftAlone(t *testing.T) {
	e, clk := newEngine(t)
	id := create(t, e, linear, Trigger{Event: "manual"})
	j := take(t, e)
	appendRaw(t, e, id, "step.teleported", `{"step":"b"}`)
	if err := e.Finish(j.LeaseID, Result{Outcome: "succeeded"}); !errors.Is(err, ErrNeedsNewer) {
		t.Fatalf("finish: %v", err)
	}
	// The derived row says the run needs schema 99, as a newer server would
	// have written; the reaper then does not even look at it.
	if _, err := e.db.Exec(`UPDATE runs SET min_schema = 99 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	clk.Add(time.Hour)
	e.reap()
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM leases WHERE id = ?`, j.LeaseID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the lease was reaped: %d, %v", n, err)
	}
	runs, _ := e.ListRuns(RunFilter{})
	if len(runs) != 1 || !runs[0].NeedsNewerServer || runs[0].MinSchema != 99 {
		t.Fatalf("listed: %+v", runs[0])
	}
}

// appendRaw appends an event as another server would have written it.
func appendRaw(t *testing.T, e *Engine, runID, typ, data string) {
	t.Helper()
	_, last, err := loadEvents(e.db, runID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO events(run_id, run_seq, type, at, data) VALUES(?,?,?,?,?)`,
		runID, last+1, typ, e.now().UnixMilli(), data); err != nil {
		t.Fatal(err)
	}
}

// rewriteCreated changes the pipeline stored in a run's run.created event,
// as if a newer server had written it.
func rewriteCreated(t *testing.T, e *Engine, runID, old, new string) {
	t.Helper()
	var data string
	if err := e.db.QueryRow(`SELECT data FROM events WHERE run_id = ? AND run_seq = 1`, runID).Scan(&data); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(data, old) {
		t.Fatalf("%s is not in %s", old, data)
	}
	if _, err := e.db.Exec(`UPDATE events SET data = ? WHERE run_id = ? AND run_seq = 1`, strings.Replace(data, old, new, 1), runID); err != nil {
		t.Fatal(err)
	}
}

// removeWallColumns undoes retrofitWallColumns, so that the database can be upgraded through the migrations that bring them.
func removeWallColumns(t *testing.T, e *Engine) {
	t.Helper()
	for _, c := range []struct{ table, index string }{
		{"runners", "runners_base_id"}, {"runner_identities", ""}, {"caches", "caches_base_id"},
		{"cache_usage", "cache_usage_base_project"}, {"cache_policy", "cache_policy_base_project"},
	} {
		if _, err := e.db.Exec(`SELECT base_id FROM ` + c.table + ` LIMIT 0`); err != nil {
			continue
		}
		if c.index != "" {
			if _, err := e.db.Exec(`DROP INDEX IF EXISTS ` + c.index); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := e.db.Exec(`ALTER TABLE ` + c.table + ` DROP COLUMN base_id`); err != nil {
			t.Fatal(err)
		}
	}
}
