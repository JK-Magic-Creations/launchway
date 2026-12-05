package online

// The jobs table (migration_jobs): one row for each online step of each online or contract migration, which says where the step
// stands. A step is run by one server at a time, the one that holds its lease; the lease has a fence number that grows each time
// the step changes hands, and every write the holder makes to the row (progress, done, failed) names its fence, so a server that
// was too slow and lost the lease cannot overwrite what the server that took over has done. A batch's progress is written in the
// same transaction as the batch itself (Checkpoint), so the cursor and the rows it covers commit together or not at all.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// States of a job.
const (
	StateWaiting = "waiting"
	StateRunning = "running"
	StateDone    = "done"
	StateFailed  = "failed"
	// StateParked is a step that failed MaxAttempts times: it is not tried again until a person says so (Retry).
	StateParked = "parked"
)

// Who runs a step: the role that owns the tables (DDL) or the server's own role (batched writes).
const (
	RunsAsOwner = "owner"
	RunsAsApp   = "app"
)

// ErrLeaseLost means the job's lease is no longer the caller's: its time ran out and another server took the step over.
var ErrLeaseLost = errors.New("online: the lease on this job is no longer held (another server took it over)")

// Job is one row of migration_jobs.
type Job struct {
	Job         string `json:"job"` // "<migration>:<step>"
	Migration   int    `json:"migration"`
	Step        string `json:"step"`
	Ordinal     int    `json:"ordinal"`
	RunsAs      string `json:"runs_as"`
	State       string `json:"state"`
	Cursor      string `json:"cursor,omitempty"`
	RowsDone    int64  `json:"rows_done"`
	Holder      string `json:"holder,omitempty"`
	Fence       int64  `json:"fence"`
	LeaseUntil  int64  `json:"lease_until_ms,omitempty"`
	HeartbeatAt int64  `json:"heartbeat_at_ms,omitempty"`
	StartedAt   int64  `json:"started_at_ms,omitempty"`
	FinishedAt  int64  `json:"finished_at_ms,omitempty"`
	LastError   string `json:"last_error,omitempty"`
	Attempts    int    `json:"attempts,omitempty"`
}

// JobName is the key of a step's row.
func JobName(migration int, step string) string { return fmt.Sprintf("%d:%s", migration, step) }

// Execer is a database or a transaction.
type Execer interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// Jobs is the jobs table on one database.
type Jobs struct {
	Q  Execer
	PG bool
}

func (j Jobs) rb(q string) string { return store.Rebind(j.PG, q) }

const jobCols = `job, migration, step, ordinal, runs_as, state, cursor, rows_done, holder, fence, lease_until, heartbeat_at, started_at, finished_at, last_error, attempts`

func scanJob(r interface{ Scan(...any) error }) (Job, error) {
	var x Job
	err := r.Scan(&x.Job, &x.Migration, &x.Step, &x.Ordinal, &x.RunsAs, &x.State, &x.Cursor, &x.RowsDone, &x.Holder, &x.Fence,
		&x.LeaseUntil, &x.HeartbeatAt, &x.StartedAt, &x.FinishedAt, &x.LastError, &x.Attempts)
	return x, err
}

// The clock of every lease, heartbeat and time in the table is the database's, computed in the statement, never the server's: two
// servers whose clocks differ by a minute still agree on whose lease has run out.
const (
	nowPG     = `(extract(epoch from clock_timestamp()) * 1000)::bigint`
	nowSQLite = `CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)`
)

// NowSQL is the expression for the database's clock in milliseconds, for a statement written elsewhere.
func NowSQL(pg bool) string {
	if pg {
		return nowPG
	}
	return nowSQLite
}

func (j Jobs) now() string { return NowSQL(j.PG) }

// Now reads the database's clock in milliseconds.
func (j Jobs) Now(ctx context.Context) (int64, error) {
	var n int64
	err := j.Q.QueryRowContext(ctx, `SELECT `+j.now()).Scan(&n)
	return n, err
}

// Declare writes the row of a step that is there to be run (state waiting), or already done (SQLite does the step in the
// migration itself); a row that exists is left as it is.
func (j Jobs) Declare(ctx context.Context, migration int, step string, ordinal int, runsAs, state string) error {
	fin := "0"
	if state == StateDone {
		fin = j.now()
	}
	_, err := j.Q.ExecContext(ctx, j.rb(`INSERT INTO migration_jobs(job, migration, step, ordinal, runs_as, state, started_at, finished_at)
		VALUES(?, ?, ?, ?, ?, ?, `+fin+`, `+fin+`) ON CONFLICT(job) DO NOTHING`), JobName(migration, step), migration, step, ordinal, runsAs, state)
	return err
}

// All lists every job in the order they run: by migration, then step.
func (j Jobs) All(ctx context.Context) ([]Job, error) {
	rows, err := j.Q.QueryContext(ctx, `SELECT `+jobCols+` FROM migration_jobs ORDER BY migration, ordinal`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		x, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Get reads one job.
func (j Jobs) Get(ctx context.Context, migration int, step string) (Job, bool, error) {
	x, err := scanJob(j.Q.QueryRowContext(ctx, j.rb(`SELECT `+jobCols+` FROM migration_jobs WHERE job = ?`), JobName(migration, step)))
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, false, nil
	}
	return x, err == nil, err
}

// Acquire takes the lease of a step for holder for ttl milliseconds, if nobody holds it or the holder's lease has run out on the
// database's clock, and returns the job as it is with the new fence. ok is false when another server holds it or it is done.
func (j Jobs) Acquire(ctx context.Context, migration int, step, holder string, ttl int64) (job Job, ok bool, err error) {
	n := j.now()
	res, err := j.Q.ExecContext(ctx, j.rb(`UPDATE migration_jobs SET holder = ?, fence = fence + 1, state = 'running', lease_until = `+n+` + ?, heartbeat_at = `+n+`,
		started_at = CASE WHEN started_at = 0 THEN `+n+` ELSE started_at END, last_error = ''
		WHERE job = ? AND state NOT IN ('done', 'parked') AND (holder = '' OR lease_until < `+n+`)`),
		holder, ttl, JobName(migration, step))
	if err != nil {
		return Job{}, false, err
	}
	if c, _ := res.RowsAffected(); c != 1 {
		return Job{}, false, nil
	}
	job, _, err = j.Get(ctx, migration, step)
	return job, err == nil, err
}

func (j Jobs) fenced(ctx context.Context, q string, args ...any) error {
	res, err := j.Q.ExecContext(ctx, j.rb(q), args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrLeaseLost
	}
	return nil
}

// Heartbeat extends the lease; ErrLeaseLost if it is no longer the caller's.
func (j Jobs) Heartbeat(ctx context.Context, held Job, ttl int64) error {
	return j.fenced(ctx, `UPDATE migration_jobs SET lease_until = `+j.now()+` + ?, heartbeat_at = `+j.now()+` WHERE job = ? AND holder = ? AND fence = ? AND state = 'running'`,
		ttl, held.Job, held.Holder, held.Fence)
}

// Checkpoint records a batch's progress. Run it with a Jobs on the batch's own transaction, so that it commits with the batch.
func (j Jobs) Checkpoint(ctx context.Context, held Job, cursor string, rowsDone int64) error {
	return j.fenced(ctx, `UPDATE migration_jobs SET cursor = ?, rows_done = ?, heartbeat_at = `+j.now()+` WHERE job = ? AND holder = ? AND fence = ? AND state = 'running'`,
		cursor, rowsDone, held.Job, held.Holder, held.Fence)
}

// Finish marks the step done.
func (j Jobs) Finish(ctx context.Context, held Job) error {
	return j.fenced(ctx, `UPDATE migration_jobs SET state = 'done', holder = '', lease_until = 0, finished_at = `+j.now()+`, last_error = '', attempts = 0 WHERE job = ? AND holder = ? AND fence = ? AND state = 'running'`,
		held.Job, held.Holder, held.Fence)
}

// Fail records that a try failed and lets go of the lease. The step waits the longer the more times it has failed in a row
// (RetryDelay); after maxAttempts it is parked, and stays so until a person retries it.
func (j Jobs) Fail(ctx context.Context, held Job, msg string, maxAttempts int) error {
	return j.fenced(ctx, `UPDATE migration_jobs SET attempts = attempts + 1, state = CASE WHEN attempts + 1 >= ? THEN 'parked' ELSE 'failed' END,
		holder = '', lease_until = 0, finished_at = `+j.now()+`, last_error = ? WHERE job = ? AND holder = ? AND fence = ? AND state = 'running'`,
		maxAttempts, msg, held.Job, held.Holder, held.Fence)
}

// RetryDelay is how long a step that has failed attempts times in a row waits before it is tried again: thirty seconds, doubling,
// at most an hour.
func RetryDelay(attempts int) int64 {
	d := int64(30_000)
	for i := 1; i < attempts && d < 3_600_000; i++ {
		d *= 2
	}
	return min(d, 3_600_000)
}

// Retry puts a failed or parked step back to waiting with no failed attempts, by an operator's decision. It reports whether a step
// was in a state to retry.
func (j Jobs) Retry(ctx context.Context, migration int, step string) (bool, error) {
	res, err := j.Q.ExecContext(ctx, j.rb(`UPDATE migration_jobs SET state = 'waiting', attempts = 0, last_error = '' WHERE job = ? AND state IN ('failed', 'parked')`), JobName(migration, step))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// Hold lets go of the lease without failing: the step has not been started (a refusal that is not the step's fault, such as a
// server that is not the table's owner) and says why in last_error.
func (j Jobs) Hold(ctx context.Context, held Job, msg string) error {
	return j.fenced(ctx, `UPDATE migration_jobs SET state = 'waiting', holder = '', lease_until = 0, last_error = ? WHERE job = ? AND holder = ? AND fence = ? AND state = 'running'`,
		msg, held.Job, held.Holder, held.Fence)
}

// Note records why an unstarted step waits, without taking the lease.
func (j Jobs) Note(ctx context.Context, migration int, step, msg string) error {
	_, err := j.Q.ExecContext(ctx, j.rb(`UPDATE migration_jobs SET last_error = ? WHERE job = ? AND state = 'waiting' AND holder = ?`), msg, JobName(migration, step), "")
	return err
}

// Owns says whether the database role of q owns (or is a member of the role that owns) each of the tables that exist; it
// returns the role's name and the tables it does not own. A table that does not exist yet is not listed: the role that creates it
// will own it.
func Owns(ctx context.Context, q Execer, tables []string) (role string, notOwned []string, err error) {
	if err := q.QueryRowContext(ctx, `SELECT current_user`).Scan(&role); err != nil {
		return "", nil, err
	}
	for _, t := range tables {
		var owns sql.NullBool
		if err := q.QueryRowContext(ctx, `SELECT pg_has_role(current_user, c.relowner, 'USAGE') FROM pg_class c WHERE c.oid = to_regclass($1)`, t).Scan(&owns); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return role, nil, err
		}
		if owns.Valid && !owns.Bool {
			notOwned = append(notOwned, t)
		}
	}
	return role, notOwned, nil
}

// Standing is where the jobs stand, for the state readiness reports.
type Standing struct {
	Total, Open, Troubled int
	// Late counts open jobs of a migration that was applied longer ago than the grace given to Summary; Stale, longer ago than the
	// stale bound. A runner that is alive heartbeats, so Late with no runner seen (Silent) means nothing is running the steps.
	Late, Stale int
	Silent      bool
}

// Summary says where the jobs stand: how many exist, how many are not done, how many of those failed, are parked or wait with an
// error, how many belong to a migration applied longer ago than grace (and than stale), and whether no server has run the runner
// loop within grace. All on the database's clock.
func (j Jobs) Summary(ctx context.Context, grace, stale int64) (Standing, error) {
	var s Standing
	n := j.now()
	err := j.Q.QueryRowContext(ctx, j.rb(`SELECT count(*), COALESCE(SUM(CASE WHEN j.state <> 'done' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN j.state <> 'done' AND (j.state IN ('failed', 'parked') OR j.last_error <> '') THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN j.state <> 'done' AND m.applied_at < `+n+` - ? THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN j.state <> 'done' AND m.applied_at < `+n+` - ? THEN 1 ELSE 0 END), 0)
		FROM migration_jobs j JOIN schema_migrations m ON m.number = j.migration`), grace, stale).Scan(&s.Total, &s.Open, &s.Troubled, &s.Late, &s.Stale)
	if err != nil || s.Late == 0 {
		return s, err
	}
	var seen int
	err = j.Q.QueryRowContext(ctx, j.rb(`SELECT count(*) FROM cell_servers WHERE roles LIKE '%online-runner%' AND seen_at > `+n+` - ?`), grace).Scan(&seen)
	s.Silent = seen == 0
	return s, err
}

// MigrationDone says whether every step of a migration is done (a migration with no rows has nothing queued: it is not done).
func (j Jobs) MigrationDone(ctx context.Context, migration int) (bool, error) {
	var total, open int
	err := j.Q.QueryRowContext(ctx, j.rb(`SELECT count(*), COALESCE(SUM(CASE WHEN state <> 'done' THEN 1 ELSE 0 END), 0) FROM migration_jobs WHERE migration = ?`), migration).Scan(&total, &open)
	return total > 0 && open == 0, err
}

// CheckpointFunc records a batch's progress inside the batch's own transaction (BackfillSpec.Checkpoint).
type CheckpointFunc = func(ctx context.Context, tx *sql.Tx, cursor string, rowsDone int64) error

// Env is what a step's Go runs with.
type Env struct {
	DB  *sql.DB
	Log *slog.Logger
	Job Job // the job as it was when the lease was taken: where to resume from
	// Checkpoint writes the job's cursor and rows inside a batch's transaction, with the job's fence: a server that lost the
	// lease cannot commit a batch.
	Checkpoint CheckpointFunc
}

// BatchCheckpoint makes the checkpoint of the holder of held: it writes the progress fenced, then calls observe (tests use it to
// stop a run at a point, as a crash would; an error from it rolls the batch back).
func BatchCheckpoint(pg bool, held Job, observe func(cursor string, rows int64) error) CheckpointFunc {
	return func(ctx context.Context, tx *sql.Tx, cursor string, rows int64) error {
		if err := (Jobs{Q: tx, PG: pg}).Checkpoint(ctx, held, cursor, rows); err != nil {
			return err
		}
		if observe != nil {
			return observe(cursor, rows)
		}
		return nil
	}
}
