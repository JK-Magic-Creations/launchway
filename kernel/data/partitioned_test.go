package data_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// The table the files below index: three months, no default partition, as the ledger's tables are.
const eventsTable = `CREATE TABLE %s.events (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    at timestamptz NOT NULL,
    name text NOT NULL
) PARTITION BY RANGE (at);
CREATE TABLE %[1]s.events_2026_01 PARTITION OF %[1]s.events FOR VALUES FROM ('2026-01-01 00:00:00+00') TO ('2026-02-01 00:00:00+00');
CREATE TABLE %[1]s.events_2026_02 PARTITION OF %[1]s.events FOR VALUES FROM ('2026-02-01 00:00:00+00') TO ('2026-03-01 00:00:00+00');
CREATE TABLE %[1]s.events_2026_03 PARTITION OF %[1]s.events FOR VALUES FROM ('2026-03-01 00:00:00+00') TO ('2026-04-01 00:00:00+00');
`

// The file under test: one index on the partitioned table.
const eventsIndex = "-- the events of an Organization by name\nCREATE INDEX events_name_idx ON %s.events (org_id, name, at, id);\n"

// partSource is a source of the given name holding the table and, when indexed, the index file after it.
func partSource(name string, indexed bool) data.Source {
	files := fstest.MapFS{"migrations/0001_create_events.sql": {Data: fmt.Appendf(nil, eventsTable, name)}}
	if indexed {
		files["migrations/0002_events_name.partitioned.sql"] = &fstest.MapFile{Data: fmt.Appendf(nil, eventsIndex, name)}
	}
	return data.Source{Name: name, FS: files}
}

func pgPoolOf(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// indexOf is what the catalogue says of an index of a schema: whether it exists, is valid, and the table it is on.
type indexState struct {
	exists, valid bool
	table         string
	parent        string
}

func indexOf(t *testing.T, pool *pgxpool.Pool, schema, name string) indexState {
	t.Helper()
	var s indexState
	err := pool.QueryRow(t.Context(), `SELECT i.indisvalid, t.relname::text,
	        COALESCE((SELECT p.relname::text FROM pg_inherits h JOIN pg_class p ON p.oid = h.inhparent WHERE h.inhrelid = c.oid), '')
	    FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid JOIN pg_namespace n ON n.oid = c.relnamespace
	    JOIN pg_class t ON t.oid = i.indrelid
	    WHERE n.nspname = $1 AND c.relname = $2`, schema, name).Scan(&s.valid, &s.table, &s.parent)
	if errors.Is(err, pgx.ErrNoRows) {
		return s
	}
	if err != nil {
		t.Fatal(err)
	}
	s.exists = true
	return s
}

// covered lists, for each partition of the schema's events table, the index on it attached to the parent index ("" for none).
func covered(t *testing.T, pool *pgxpool.Pool, schema string) map[string]string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT p.relname::text,
	        COALESCE((SELECT ci.relname::text FROM pg_inherits ih JOIN pg_index ix ON ix.indexrelid = ih.inhrelid
	                  JOIN pg_class ci ON ci.oid = ih.inhrelid JOIN pg_class pi ON pi.oid = ih.inhparent
	                  WHERE pi.relname = 'events_name_idx' AND ix.indrelid = p.oid), '')
	    FROM pg_inherits h JOIN pg_class p ON p.oid = h.inhrelid JOIN pg_class t ON t.oid = h.inhparent
	    JOIN pg_namespace n ON n.oid = t.relnamespace WHERE n.nspname = $1 AND t.relname = 'events'`, schema)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for rows.Next() {
		var part, index string
		if err := rows.Scan(&part, &index); err != nil {
			t.Fatal(err)
		}
		out[part] = index
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// requireComplete fails unless the parent index is valid, the file is in the ledger and every partition carries an index
// attached to the parent.
func requireComplete(t *testing.T, pool *pgxpool.Pool, url, schema string) {
	t.Helper()
	if s := indexOf(t, pool, schema, "events_name_idx"); !s.exists || !s.valid || s.table != "events" {
		t.Fatalf("the parent index: %+v", s)
	}
	for part, index := range covered(t, pool, schema) {
		if index == "" {
			t.Fatalf("partition %s carries no index of the parent", part)
		}
		if s := indexOf(t, pool, schema, index); !s.valid {
			t.Fatalf("the index %s on %s is not valid", index, part)
		}
	}
	found := false
	for _, f := range ledger(t, url) {
		found = found || f == schema+"/events_name"
	}
	if !found {
		t.Fatalf("the file is not in the ledger: %v", ledger(t, url))
	}
}

func TestAnIndexOnAPartitionedTableIsBuiltOnEveryPartitionAndAttached(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", false)); err != nil {
		t.Fatal(err)
	}
	pool := pgPoolOf(t, url)
	// Rows in a partition, a partition that was detached, and one whose name needs quoting.
	exec(t, pool, `INSERT INTO probe.events SELECT gen_random_uuid(), gen_random_uuid(), '2026-02-03'::timestamptz + n * interval '1 minute', 'n' || n FROM generate_series(1, 500) n`)
	exec(t, pool, `ALTER TABLE probe.events DETACH PARTITION probe.events_2026_03`)
	exec(t, pool, `CREATE TABLE probe."Events April" PARTITION OF probe.events FOR VALUES FROM ('2026-04-01 00:00:00+00') TO ('2026-05-01 00:00:00+00')`)
	done, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", true))
	if err != nil || len(done) != 1 || !done[0].Partitioned || done[0].File() != "0002_events_name.partitioned.sql" {
		t.Fatalf("applied %v, %v", done, err)
	}
	requireComplete(t, pool, url, "probe")
	for part, index := range covered(t, pool, "probe") {
		if index != data.ChildIndexName(part, "events_name_idx") {
			t.Fatalf("partition %s carries %s, not the name the runner derives", part, index)
		}
	}
	var detached int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_index WHERE indrelid = 'probe.events_2026_03'::regclass`).Scan(&detached); err != nil || detached != 0 {
		t.Fatalf("the detached partition got %d indexes, %v", detached, err)
	}
	// A partition made later carries the index without any migration.
	exec(t, pool, `CREATE TABLE probe.events_2026_06 PARTITION OF probe.events FOR VALUES FROM ('2026-06-01 00:00:00+00') TO ('2026-07-01 00:00:00+00')`)
	if got := covered(t, pool, "probe")["events_2026_06"]; got == "" {
		t.Fatal("a partition made after the index does not carry it")
	}
	if again, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", true)); err != nil || len(again) != 0 {
		t.Fatalf("a second run applied %v, %v", again, err)
	}
}

// A run stopped after any one of its steps leaves no row in the ledger, and the next run finishes the index: the parent
// made with ONLY is kept and completed, a partition's index already built is checked and attached, one attached is left.
func TestARunStoppedAfterAnyStepIsFinishedByTheNextRun(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	pool := pgPoolOf(t, url)
	stop := errors.New("stopped")
	var before []data.Source // the sources of the earlier steps, finished: the runner is given every source each time
	for step := 1; ; step++ {
		schema := "probe_" + strings.Repeat("s", step)
		if _, err := data.Migrate(t.Context(), ownerConfig(url), append(before, partSource(schema, false))...); err != nil {
			t.Fatal(err)
		}
		exec(t, pool, `INSERT INTO `+schema+`.events VALUES (gen_random_uuid(), gen_random_uuid(), '2026-01-05', 'a')`)
		var steps []string
		cfg := data.WithSteps(ownerConfig(url), func(what string) error {
			steps = append(steps, what)
			if len(steps) == step {
				return stop
			}
			return nil
		})
		sources := append(before, partSource(schema, true))
		_, err := data.Migrate(t.Context(), cfg, sources...)
		if err == nil {
			// The parent, then a build and an attachment for each of the three partitions: a stop after each of the seven.
			if step != 8 {
				t.Fatalf("the whole build took %d steps: %v", step-1, steps)
			}
			requireComplete(t, pool, url, schema)
			return
		}
		if !errors.Is(err, stop) {
			t.Fatalf("step %d: %v", step, err)
		}
		for _, f := range ledger(t, url) {
			if f == schema+"/events_name" {
				t.Fatalf("a run stopped after %s is in the ledger", steps[len(steps)-1])
			}
		}
		if _, err := data.Migrate(t.Context(), ownerConfig(url), sources...); err != nil {
			t.Fatalf("the run after a stop at %s: %v", steps[len(steps)-1], err)
		}
		requireComplete(t, pool, url, schema)
		before = sources
	}
}

// The partitions left without an index after a stopped run are detached before the next: every partition left is attached, and
// the runner still ends with a valid index.
func TestPartitionsDetachedAfterAStoppedRunLeaveAValidIndex(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", false)); err != nil {
		t.Fatal(err)
	}
	pool := pgPoolOf(t, url)
	var steps []string
	cfg := data.WithSteps(ownerConfig(url), func(what string) error {
		steps = append(steps, what)
		if what == "attach events_2026_01" {
			return errors.New("stopped")
		}
		return nil
	})
	if _, err := data.Migrate(t.Context(), cfg, partSource("probe", true)); err == nil {
		t.Fatalf("the stop was not seen: %v", steps)
	}
	exec(t, pool, `ALTER TABLE probe.events DETACH PARTITION probe.events_2026_02`)
	exec(t, pool, `ALTER TABLE probe.events DETACH PARTITION probe.events_2026_03`)
	if s := indexOf(t, pool, "probe", "events_name_idx"); !s.exists || s.valid {
		t.Fatalf("the case is not the one under test: %+v", s)
	}
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", true)); err != nil {
		t.Fatal(err)
	}
	requireComplete(t, pool, url, "probe")
}

// holdingRowLock keeps a transaction open that has written to a table, until release is called: a concurrent index build on
// that table, and an index made with ONLY on its parent, wait for it.
func holdingRowLock(t *testing.T, url, sql string) (release func()) {
	t.Helper()
	pool := pgPoolOf(t, url)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := tx.Rollback(context.Background()); err != nil {
			t.Error(err)
		}
	}
}

func impatient(url string) data.MigrateConfig {
	return data.MigrateConfig{URL: url, Logins: testlib.Logins(), Clock: clock.NewFake(time.Unix(0, 0)), LockTimeout: 50 * time.Millisecond, LockRetries: 1}
}

// Every statement the runner makes but a concurrent one waits for its lock only as long as the lock timeout, and is tried again;
// a concurrent build that was stopped leaves an invalid index on the partition, which the next run drops and builds again.
func TestAStepGivesUpOnALockAndTheNextRunRebuildsWhatWasLeft(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", false)); err != nil {
		t.Fatal(err)
	}
	pool := pgPoolOf(t, url)
	release := holdingRowLock(t, url, `INSERT INTO probe.events VALUES (gen_random_uuid(), gen_random_uuid(), '2026-02-05', 'a')`)
	if _, err := data.Migrate(t.Context(), impatient(url), partSource("probe", true)); !errors.Is(err, data.ErrLockTimeout) {
		t.Fatalf("got %v, want ErrLockTimeout", err)
	}
	release()
	if s := indexOf(t, pool, "probe", "events_name_idx"); s.exists {
		t.Fatalf("the parent was made while a write held the table: %+v", s)
	}
	// With the parent made, a write held on one partition stops that partition's build half way.
	cfg := data.WithSteps(ownerConfig(url), func(string) error { return errors.New("stopped") })
	if _, err := data.Migrate(t.Context(), cfg, partSource("probe", true)); err == nil {
		t.Fatal("the stop was not seen")
	}
	// A concurrent build waits for the write without a lock timeout; a run stopped while it waits leaves an invalid index.
	release = holdingRowLock(t, url, `INSERT INTO probe.events_2026_02 VALUES (gen_random_uuid(), gen_random_uuid(), '2026-02-05', 'a')`)
	ctx, stop := context.WithCancel(t.Context())
	stopper := spawn.Go(t.Context(), "stop the run while the build waits", func(c context.Context) error {
		if err := buildWaiting(c, pool); err != nil {
			return err
		}
		stop()
		return nil
	})
	if _, err := data.Migrate(ctx, impatient(url), partSource("probe", true)); err == nil {
		t.Fatal("the run that was stopped finished")
	}
	if err := stopper.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The run returns as soon as its context ends; the driver cancels the statement on the server afterwards, from another
	// connection. Until the build has ended there the write is kept: a build let go first would finish, and leave a valid index.
	if err := buildEnded(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	release()
	if s := indexOf(t, pool, "probe", data.ChildIndexName("events_2026_02", "events_name_idx")); !s.exists || s.valid {
		t.Fatalf("the build that was stopped left %+v, want an invalid index", s)
	}
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", true)); err != nil {
		t.Fatal(err)
	}
	requireComplete(t, pool, url, "probe")
}

// An index of the name the runner would make, with another definition, is an error: the runner never trusts a name alone.
func TestAnIndexOfTheSameNameAndAnotherDefinitionIsRefused(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	pool := pgPoolOf(t, url)
	cases := []struct{ schema, sql string }{
		{"probe_a", `CREATE INDEX events_name_idx ON ONLY probe_a.events (org_id, name, id, at)`},
		{"probe_b", `CREATE UNIQUE INDEX events_name_idx ON ONLY probe_b.events (org_id, name, at, id)`},
		{"probe_c", `CREATE INDEX events_name_idx ON probe_c.events_2026_01 (org_id, name, at, id)`},
		{"probe_d", `CREATE INDEX events_name_idx ON ONLY probe_d.events (org_id, name, at, id) WHERE name <> ''`},
		{"probe_e", `CREATE INDEX events_name_idx ON ONLY probe_e.events (org_id, name, at DESC, id)`},
		{"probe_f", `CREATE INDEX ` + data.ChildIndexName("events_2026_02", "events_name_idx") + ` ON probe_f.events_2026_02 (org_id, name, at)`},
		{"probe_g", `CREATE INDEX ` + data.ChildIndexName("events_2026_02", "events_name_idx") + ` ON probe_g.events_2026_03 (org_id, name, at, id)`},
		{"probe_h", `CREATE INDEX events_name_idx ON ONLY probe_h.events USING hash (name)`},
	}
	for _, c := range cases {
		t.Run(c.schema, func(t *testing.T) {
			// Each case's table is made once, beside the earlier cases' tables, whose index files are never applied.
			var tables []data.Source
			for _, o := range cases {
				tables = append(tables, partSource(o.schema, false))
				if o.schema == c.schema {
					break
				}
			}
			if _, err := data.Migrate(t.Context(), ownerConfig(url), tables...); err != nil {
				t.Fatal(err)
			}
			exec(t, pool, c.sql)
			tables[len(tables)-1] = partSource(c.schema, true)
			if _, err := data.Migrate(t.Context(), ownerConfig(url), tables...); !errors.Is(err, data.ErrIndexMismatch) {
				t.Fatalf("got %v, want ErrIndexMismatch", err)
			}
		})
	}
}

// A partition made while the file runs is covered before the file is recorded: the runner reads the partitions again after it
// has attached the ones it found.
func TestAPartitionMadeDuringTheRunIsCovered(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", false)); err != nil {
		t.Fatal(err)
	}
	pool := pgPoolOf(t, url)
	exec(t, pool, `CREATE TABLE probe.events_spare (LIKE probe.events)`)
	made := false
	cfg := data.WithSteps(ownerConfig(url), func(what string) error {
		if made || !strings.HasPrefix(what, "attach") {
			return nil
		}
		made = true
		exec(t, pool, `CREATE TABLE probe.events_2026_05 PARTITION OF probe.events FOR VALUES FROM ('2026-05-01 00:00:00+00') TO ('2026-06-01 00:00:00+00')`)
		exec(t, pool, `ALTER TABLE probe.events ATTACH PARTITION probe.events_spare FOR VALUES FROM ('2026-06-01 00:00:00+00') TO ('2026-07-01 00:00:00+00')`)
		return nil
	})
	if _, err := data.Migrate(t.Context(), cfg, partSource("probe", true)); err != nil || !made {
		t.Fatalf("made %v, %v", made, err)
	}
	requireComplete(t, pool, url, "probe")
	if parts := covered(t, pool, "probe"); len(parts) != 5 {
		t.Fatalf("partitions %v", parts)
	}
}

func TestAnIndexOnATableThatIsNotPartitionedIsRefused(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	src := data.Source{Name: "probe", FS: fstest.MapFS{
		"migrations/0001_create_events.sql":           {Data: []byte("CREATE TABLE probe.events (org_id uuid NOT NULL, name text NOT NULL);\n")},
		"migrations/0002_events_name.partitioned.sql": {Data: []byte("CREATE INDEX events_name_idx ON probe.events (org_id, name);\n")},
	}}
	if _, err := data.Migrate(t.Context(), ownerConfig(url), src); !errors.Is(err, data.ErrNotPartitioned) {
		t.Fatalf("got %v, want ErrNotPartitioned", err)
	}
}

// The file holds one index in one form; anything else is refused when the files are read, before anything runs.
func TestAPartitionedFileHoldsOneIndexOfPlainColumns(t *testing.T) {
	ok := []string{
		"CREATE INDEX events_name_idx ON probe.events (org_id, name)",
		"-- a note\ncreate index events_name_idx on probe.events(org_id,name);\n-- after\n",
		"CREATE INDEX events_name_idx -- the name\n ON probe.events (org_id, name);",
	}
	refused := []string{
		"CREATE INDEX events_name_idx ON probe.events (org_id, name); CREATE INDEX b ON probe.events (name);",
		"CREATE UNIQUE INDEX events_name_idx ON probe.events (org_id, name)",
		"CREATE INDEX CONCURRENTLY events_name_idx ON probe.events (org_id, name)",
		"CREATE INDEX IF NOT EXISTS events_name_idx ON probe.events (org_id, name)",
		"CREATE INDEX events_name_idx ON ONLY probe.events (org_id, name)",
		"CREATE INDEX events_name_idx ON probe.events USING btree (org_id, name)",
		"CREATE INDEX events_name_idx ON probe.events (org_id, name) WHERE name <> ''",
		"CREATE INDEX events_name_idx ON probe.events (org_id, lower(name))",
		"CREATE INDEX events_name_idx ON probe.events (org_id, name DESC)",
		"CREATE INDEX events_name_idx ON probe.events (org_id) INCLUDE (name)",
		`CREATE INDEX "events_name_idx" ON probe.events (org_id, name)`,
		"CREATE INDEX events_name_idx ON events (org_id, name)",
		"CREATE INDEX ON probe.events (org_id, name)",
		"CREATE INDEX events_name_idx ON probe.events ()",
		"CREATE INDEX events_name_idx ON probe.events (org_id, name) /* a note */",
		"CREATE INDEX Events_Name_Idx ON probe.events (org_id, name)",
		"CREATE INDEX " + strings.Repeat("x", 64) + " ON probe.events (org_id, name)",
		"ALTER INDEX probe.events_name_idx ATTACH PARTITION probe.x",
	}
	load := func(text string) error {
		_, err := data.Load(data.Source{Name: "probe", FS: fstest.MapFS{"migrations/0001_events_name.partitioned.sql": {Data: []byte(text)}}})
		return err
	}
	for _, text := range ok {
		if err := load(text); err != nil {
			t.Errorf("refused %q: %v", text, err)
		}
	}
	for _, text := range refused {
		if err := load(text); !errors.Is(err, data.ErrInvalidMigration) {
			t.Errorf("read %q: %v", text, err)
		}
	}
}

// The name of a partition's index is derived from the two names, the same every time, at most 63 bytes, and different for
// different pairs even where a plain join of the names would be the same or would be cut to the same length.
func TestTheNameOfAPartitionsIndexIsShortStableAndDistinct(t *testing.T) {
	long := strings.Repeat("p", 63)
	cases := [][2]string{
		{"events_2026_01", "events_name_idx"},
		{"a_b", "c"}, {"a", "b_c"},
		{long, "events_name_idx"}, {long[:62] + "q", "events_name_idx"},
		{long, strings.Repeat("i", 63)}, {long, strings.Repeat("i", 62) + "j"},
		{"Events April", "events_name_idx"}, {"événements", "events_name_idx"},
	}
	seen := map[string][2]string{}
	for _, c := range cases {
		name := data.ChildIndexName(c[0], c[1])
		if len(name) > 63 || name == "" || name != data.ChildIndexName(c[0], c[1]) {
			t.Fatalf("%v: %q", c, name)
		}
		if other, dup := seen[name]; dup {
			t.Fatalf("%v and %v both derive %q", c, other, name)
		}
		seen[name] = c
	}
}

// A concurrent build waits for every transaction older than it, by design, and blocks no one while it waits: a long transaction
// on another table, held for many times the lock timeout, delays the build and does not make it give up and start again.
func TestAConcurrentBuildWaitsForALongTransactionPastTheLockTimeout(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", false)); err != nil {
		t.Fatal(err)
	}
	pool := pgPoolOf(t, url)
	exec(t, pool, `CREATE TABLE probe.other (n int)`)
	tx, err := pool.BeginTx(t.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(t.Context(), `SELECT count(*) FROM probe.other`); err != nil { // the snapshot is held from here
		t.Fatal(err)
	}
	var once sync.Once
	release := func() {
		once.Do(func() {
			if rerr := tx.Rollback(context.Background()); rerr != nil {
				t.Error(rerr)
			}
		})
	}
	t.Cleanup(release) // before the pool closes, whatever the outcome
	releaser := spawn.Go(t.Context(), "end the long transaction", func(ctx context.Context) error {
		if err := buildWaiting(ctx, pool); err != nil {
			return err
		}
		if err := wait.For(ctx, "the build to wait past many lock timeouts", 800*time.Millisecond); err != nil {
			return err
		}
		release()
		return nil
	})
	if _, err := data.Migrate(t.Context(), impatient(url), partSource("probe", true)); err != nil {
		t.Fatalf("the build gave up while an older transaction ran: %v", err)
	}
	if err := releaser.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	requireComplete(t, pool, url, "probe")
}

// A partition detached while the run builds its index leaves no index behind on the table it became: the attachment finds it
// gone, and the index the run built for it is dropped.
func TestAPartitionDetachedDuringItsBuildKeepsNoIndexOfTheRun(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", false)); err != nil {
		t.Fatal(err)
	}
	pool := pgPoolOf(t, url)
	detached := false
	cfg := data.WithSteps(ownerConfig(url), func(what string) error {
		if what == "build events_2026_02" && !detached {
			detached = true
			exec(t, pool, `ALTER TABLE probe.events DETACH PARTITION probe.events_2026_02`)
		}
		return nil
	})
	if _, err := data.Migrate(t.Context(), cfg, partSource("probe", true)); err != nil || !detached {
		t.Fatalf("detached %v: %v", detached, err)
	}
	requireComplete(t, pool, url, "probe")
	if s := indexOf(t, pool, "probe", data.ChildIndexName("events_2026_02", "events_name_idx")); s.exists {
		t.Fatalf("the detached table keeps the run's index: %+v", s)
	}
}

// A partition whose concurrent detach stopped half way (pending) is no longer one of the table's partitions to PostgreSQL's
// index: the run builds nothing on it and the index is valid without it.
func TestAPartitionBeingDetachedIsSkipped(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", false)); err != nil {
		t.Fatal(err)
	}
	pool := pgPoolOf(t, url)
	pendingDetach(t, pool, "probe.events", "probe.events_2026_03")
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", true)); err != nil {
		t.Fatal(err)
	}
	if s := indexOf(t, pool, "probe", "events_name_idx"); !s.valid {
		t.Fatalf("the parent index: %+v", s)
	}
	if s := indexOf(t, pool, "probe", data.ChildIndexName("events_2026_03", "events_name_idx")); s.exists {
		t.Fatalf("the partition being detached got an index: %+v", s)
	}
}

// pendingDetach leaves a partition detached half way: a concurrent detach waits for a reader of the table that holds its
// snapshot, and is cancelled while it waits.
func pendingDetach(t *testing.T, pool *pgxpool.Pool, table, partition string) {
	t.Helper()
	reader, err := pool.BeginTx(t.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if rerr := reader.Rollback(context.Background()); rerr != nil {
			t.Error(rerr)
		}
	}()
	if _, err = reader.Exec(t.Context(), `SELECT count(*) FROM `+table); err != nil {
		t.Fatal(err)
	}
	detach := spawn.Go(t.Context(), "detach concurrently", func(ctx context.Context) error {
		_, derr := pool.Exec(ctx, `ALTER TABLE `+table+` DETACH PARTITION `+partition+` CONCURRENTLY`)
		return derr
	})
	for cancelled := false; !cancelled; {
		if err = pool.QueryRow(t.Context(), `SELECT count(pg_cancel_backend(pid)) > 0 FROM pg_stat_activity
		    WHERE datname = current_database() AND query LIKE 'ALTER TABLE % DETACH PARTITION % CONCURRENTLY' AND wait_event_type = 'Lock' AND pid <> pg_backend_pid()`).Scan(&cancelled); err != nil {
			t.Fatal(err)
		}
		if err = wait.For(t.Context(), "the detach to wait for the reader", 20*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if err = detach.Wait(t.Context()); err == nil {
		t.Fatal("the detach was not cancelled")
	}
}

// buildWaiting returns once a concurrent build of an index waits on a lock, in this database: others share the instance.
func buildWaiting(ctx context.Context, pool *pgxpool.Pool) error {
	for {
		var waiting bool
		if err := pool.QueryRow(ctx, `SELECT count(*) > 0 FROM pg_stat_activity
		    WHERE datname = current_database() AND query LIKE 'CREATE INDEX CONCURRENTLY%' AND wait_event_type = 'Lock' AND pid <> pg_backend_pid()`).Scan(&waiting); err != nil || waiting {
			return err
		}
		if err := wait.For(ctx, "the build to wait for the write", 20*time.Millisecond); err != nil {
			return err
		}
	}
}

// buildEnded waits until no concurrent index build is running in the database: a run whose context ended has its statement
// cancelled on the server only after it has returned.
func buildEnded(ctx context.Context, pool *pgxpool.Pool) error {
	for {
		var running bool
		if err := pool.QueryRow(ctx, `SELECT count(*) > 0 FROM pg_stat_activity
		    WHERE datname = current_database() AND query LIKE 'CREATE INDEX CONCURRENTLY%' AND state = 'active' AND pid <> pg_backend_pid()`).Scan(&running); err != nil || !running {
			return err
		}
		if err := wait.For(ctx, "the stopped build to end on the server", 20*time.Millisecond); err != nil {
			return err
		}
	}
}

// A concurrent step puts the session's lock timeout back when it ends; when the run's context ends during the step, so that it
// cannot be put back, the connection is closed, and no later statement runs on a session left without a lock timeout.
func TestAConcurrentStepPutsTheLockTimeoutBackOrClosesTheSession(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", false)); err != nil {
		t.Fatal(err)
	}
	connect := func() *pgx.Conn {
		cc, err := pgx.ParseConfig(url)
		if err != nil {
			t.Fatal(err)
		}
		cc.RuntimeParams["lock_timeout"] = "1234"
		conn, err := pgx.ConnectConfig(t.Context(), cc)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if cerr := conn.Close(context.Background()); cerr != nil {
				t.Error(cerr)
			}
		})
		return conn
	}
	conn := connect()
	if err := data.Concurrently(t.Context(), conn, "1234", `CREATE INDEX CONCURRENTLY probe_a ON probe.events_2026_01 (name)`, nil); err != nil {
		t.Fatal(err)
	}
	var lock string
	if err := conn.QueryRow(t.Context(), `SHOW lock_timeout`).Scan(&lock); err != nil || lock != "1234ms" {
		t.Fatalf("the lock timeout after the step: %q, %v", lock, err)
	}
	cut := connect()
	ctx, cancel := context.WithCancel(t.Context())
	err := data.Concurrently(ctx, cut, "1234", `CREATE INDEX CONCURRENTLY probe_b ON probe.events_2026_01 (name)`, func(string) error {
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || !cut.IsClosed() {
		t.Fatalf("a step whose context ended: %v, the session closed %t", err, cut.IsClosed())
	}
}

// An index on a partitioned table that has no partition ends valid. Made with ONLY on a table with none, it is valid at
// once, and a partition made afterwards carries it. Made with ONLY by an earlier run while the table had partitions, all gone
// since, it would stay invalid, as there is no partition's index to attach to it: it is made again whole, and is valid.
func TestAnIndexOnAPartitionedTableWithNoPartitionIsValid(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	pool := pgPoolOf(t, url)
	detachAll := func(schema string) {
		for _, month := range []string{"01", "02", "03"} {
			exec(t, pool, `ALTER TABLE `+schema+`.events DETACH PARTITION `+schema+`.events_2026_`+month)
		}
	}
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", false), partSource("probe_s", false)); err != nil {
		t.Fatal(err)
	}
	detachAll("probe")
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", true), partSource("probe_s", false)); err != nil {
		t.Fatalf("the index on a table with no partition: %v", err)
	}
	requireComplete(t, pool, url, "probe")
	exec(t, pool, `CREATE TABLE probe.events_2026_06 PARTITION OF probe.events FOR VALUES FROM ('2026-06-01 00:00:00+00') TO ('2026-07-01 00:00:00+00')`)
	if got := covered(t, pool, "probe")["events_2026_06"]; got == "" {
		t.Fatal("a partition made after the index does not carry it")
	}
	// The run stopped once the index was made with ONLY; then every partition went.
	stopped := data.WithSteps(ownerConfig(url), func(what string) error {
		if what == "parent" {
			return errors.New("stopped")
		}
		return nil
	})
	if _, err := data.Migrate(t.Context(), stopped, partSource("probe", true), partSource("probe_s", true)); err == nil {
		t.Fatal("the stop was not seen")
	}
	detachAll("probe_s")
	if s := indexOf(t, pool, "probe_s", "events_name_idx"); !s.exists || s.valid {
		t.Fatalf("the case is not the one under test: %+v", s)
	}
	if _, err := data.Migrate(t.Context(), ownerConfig(url), partSource("probe", true), partSource("probe_s", true)); err != nil {
		t.Fatalf("the index left with ONLY on a table with no partition: %v", err)
	}
	requireComplete(t, pool, url, "probe_s")
}
