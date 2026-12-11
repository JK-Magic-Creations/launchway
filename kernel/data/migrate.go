package data

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data/internal/dbq"
	"github.com/jk-magic-creations/launchway-kernel/kernel/internal/wait"
)

// ErrNotOwner means migrations were started under a login that is not the owner login.
var ErrNotOwner = errors.New("data: migrations run only as the owner login")

// ErrInvalidIndex means a concurrent index build failed and left an invalid index behind. Drop the index and run the
// migrations again.
var ErrInvalidIndex = errors.New("data: a concurrent index build left an invalid index")

// migrateLockKey is the advisory lock that lets one runner at a time migrate a database.
const migrateLockKey = 0x6c77_6d69_6772_6174

// lockPoll is how often a runner that is waiting for another asks for the lock.
const lockPoll = 200 * time.Millisecond

// Defaults of the runner.
const (
	DefaultMigrateLockTimeout = 2 * time.Second
	DefaultMigrateLockRetries = 10
)

// MigrateConfig says how to migrate.
type MigrateConfig struct {
	// URL is the address of the database, with the OWNER login and its password.
	URL string
	// Owner is the name of the owner login the runner insists on; empty means OwnerLogin.
	Owner string
	// LockTimeout is how long a statement of a migration waits for a lock before it gives up and is tried again,
	// so a migration never queues behind a long transaction and, queued, blocks every query behind it. Zero means
	// DefaultMigrateLockTimeout.
	LockTimeout time.Duration
	// LockRetries is how many times a migration that gave up on a lock is tried again, after a growing wait. Zero
	// means DefaultMigrateLockRetries.
	LockRetries int
}

func (c MigrateConfig) owner() string {
	if c.Owner == "" {
		return OwnerLogin
	}
	return c.Owner
}

func (c MigrateConfig) retries() int {
	if c.LockRetries <= 0 {
		return DefaultMigrateLockRetries
	}
	return c.LockRetries
}

// Migrate applies the migrations the ledger does not hold yet: first the kernel's, then each source in the order
// given, each file in the order of its number, each in a transaction of its own together with its row in the
// ledger (a file named .notx.sql runs outside one, and its row follows). It returns the migrations it applied.
//
// It refuses, before it changes anything, to run as a login other than the owner (ErrNotOwner), when an applied
// migration was edited (ErrChanged) or has gone missing (ErrMissing), and when a new migration has a lower number
// than one applied (ErrOutOfOrder). One runner at a time migrates a database: another waits for the first.
func Migrate(ctx context.Context, cfg MigrateConfig, sources ...Source) (done []Migration, err error) {
	files, err := Load(append([]Source{KernelSource()}, sources...)...)
	if err != nil {
		return nil, err
	}
	pc, err := Config{URL: cfg.URL, Name: "launchway-migrate"}.poolConfig()
	if err != nil {
		return nil, err
	}
	cc := pc.ConnConfig
	// A migration may run for a long time: only the wait for a lock is bounded, and the idle limit does not apply.
	cc.RuntimeParams["statement_timeout"] = "0"
	cc.RuntimeParams["idle_in_transaction_session_timeout"] = "0"
	lockTimeout := cfg.LockTimeout
	if lockTimeout <= 0 {
		lockTimeout = DefaultMigrateLockTimeout
	}
	cc.RuntimeParams["lock_timeout"] = strconv.FormatInt(lockTimeout.Milliseconds(), 10)
	conn, err := pgx.ConnectConfig(ctx, cc)
	if err != nil {
		return nil, classify(ctx, fmt.Errorf("data: connect to migrate: %w", err))
	}
	defer finish(&err, func() error { return conn.Close(context.WithoutCancel(ctx)) })
	q := dbq.New(conn)
	if err = requireOwner(ctx, q, cfg.owner()); err != nil {
		return nil, err
	}
	if err = lockMigrations(ctx, q); err != nil {
		return nil, err
	}
	defer finish(&err, func() error { return q.UnlockMigrations(context.WithoutCancel(ctx), migrateLockKey) })
	rows, err := readLedger(ctx, q)
	if err != nil {
		return nil, err
	}
	pending, err := plan(files, rows, true)
	if err != nil {
		return nil, err
	}
	for _, m := range pending {
		if err = applyMigration(ctx, conn, m, cfg.retries()); err != nil {
			return done, fmt.Errorf("migration %s %s: %w", m.Source, m.File(), err)
		}
		done = append(done, m)
	}
	return done, nil
}

// lockMigrations takes the runner lock, asking again every so often until it is free or the context ends.
func lockMigrations(ctx context.Context, q *dbq.Queries) error {
	for {
		locked, err := q.TryLockMigrations(ctx, migrateLockKey)
		if err != nil {
			return classify(ctx, err)
		}
		if locked {
			return nil
		}
		if err := wait.Sleep(ctx, wait.Jitter(lockPoll)); err != nil {
			return classify(ctx, err)
		}
	}
}

// finish keeps the error of a closing step when the work itself had none.
func finish(err *error, step func() error) {
	if e := step(); e != nil && *err == nil {
		*err = e
	}
}

func requireOwner(ctx context.Context, q *dbq.Queries, owner string) error {
	who, err := q.SessionLogin(ctx)
	if err != nil {
		return classify(ctx, err)
	}
	if who.Login != owner || who.IsSuperuser {
		return fmt.Errorf("%w: connected as %s (superuser: %t), want %s", ErrNotOwner, who.Login, who.IsSuperuser, owner)
	}
	return nil
}

// readLedger reads the ledger, which does not exist before the first migration.
func readLedger(ctx context.Context, q *dbq.Queries) ([]applied, error) {
	has, err := q.LedgerExists(ctx)
	if err != nil {
		return nil, classify(ctx, err)
	}
	if !has {
		return nil, nil
	}
	list, err := q.ListApplied(ctx)
	if err != nil {
		return nil, classify(ctx, err)
	}
	out := make([]applied, len(list))
	for i, r := range list {
		out[i] = applied{Source: r.Source, Version: r.Version, Name: r.Name, Checksum: r.Checksum}
	}
	return out, nil
}

// applyMigration runs one migration, and records it.
func applyMigration(ctx context.Context, conn *pgx.Conn, m Migration, retries int) error {
	if !m.Transactional {
		return applyOutsideTransaction(ctx, conn, m)
	}
	for attempt := 1; ; attempt++ {
		err := applyInTransaction(ctx, conn, m)
		if sqlState(err) != codeLockTimeout || attempt > retries {
			return classify(ctx, err)
		}
		if werr := wait.Sleep(ctx, wait.Jitter(wait.Backoff(attempt, 100*time.Millisecond, 2*time.Second))); werr != nil {
			return classify(ctx, werr)
		}
	}
}

func applyInTransaction(ctx context.Context, conn *pgx.Conn, m Migration) error {
	start := time.Now()
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, m.SQL, pgx.QueryExecModeSimpleProtocol); err != nil {
		return errors.Join(err, rollback(ctx, tx))
	}
	if err = record(ctx, tx, m, start); err != nil {
		return errors.Join(err, rollback(ctx, tx))
	}
	return tx.Commit(ctx)
}

// applyOutsideTransaction runs a file that holds one statement that cannot run in a transaction. A statement
// that failed half way (a concurrent index build) is not undone: the invalid index it leaves is found and refused.
func applyOutsideTransaction(ctx context.Context, conn *pgx.Conn, m Migration) error {
	start := time.Now()
	_, execErr := conn.Exec(ctx, m.SQL, pgx.QueryExecModeSimpleProtocol)
	invalid, err := dbq.New(conn).InvalidIndexes(ctx)
	if err != nil {
		return classify(ctx, errors.Join(execErr, err))
	}
	if len(invalid) > 0 {
		return classify(ctx, errors.Join(fmt.Errorf("%w: %s.%s", ErrInvalidIndex, invalid[0].SchemaName, invalid[0].IndexName), execErr))
	}
	if execErr != nil {
		return classify(ctx, execErr)
	}
	return classify(ctx, record(ctx, conn, m, start))
}

func record(ctx context.Context, db DBTX, m Migration, start time.Time) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return dbq.New(db).InsertApplied(ctx, dbq.InsertAppliedParams{
		ID: id, Source: m.Source, Version: m.Version, Name: m.Name, Checksum: m.Checksum,
		IsTransactional: m.Transactional, DurationMs: time.Since(start).Milliseconds(),
	})
}

// VerifySchema checks, for a server about to start, that the database holds every migration this build has, as
// it was written. A schema that is ahead of the build is fine: an older build runs on a newer schema while a
// rollout is under way, which is why a migration may only add until a later one removes what no build still reads.
func (p *Pool) VerifySchema(ctx context.Context, sources ...Source) error {
	files, err := Load(append([]Source{KernelSource()}, sources...)...)
	if err != nil {
		return err
	}
	var rows []applied
	err = p.InTx(ctx, TxOptions{ReadOnly: true}, func(ctx context.Context, tx DBTX) (err error) {
		rows, err = readLedger(ctx, dbq.New(tx))
		return err
	})
	if err != nil {
		return err
	}
	pending, err := plan(files, rows, false)
	if err != nil {
		return err
	}
	if len(pending) > 0 {
		return fmt.Errorf("%w: %s %s has not been applied (run the migrations before the server)", ErrBehind, pending[0].Source, pending[0].File())
	}
	return nil
}
