package data

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data/internal/dbq"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data/setup"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// ErrNotOwner means migrations were started under a login that is not the owner login.
var ErrNotOwner = errors.New("data: migrations run only as the owner login")

// ErrMissingLogin means one of the four logins the configuration names does not exist on the server: an installation made before
// a login was added, or a misspelt name. Nothing was changed; the administrator creates the login and runs the setup's access
// script on the database, then migrates again.
var ErrMissingLogin = errors.New("data: a login of the data layer does not exist")

// ErrOwnerTooPowerful means the owner login can switch row-level security off: it is a superuser or has BYPASSRLS, itself or
// through a role it is a member of. Migrations then run with the wall open, and FORCE ROW LEVEL SECURITY, which holds the
// owner of a table, does not hold such a role.
var ErrOwnerTooPowerful = errors.New("data: the owner login can bypass row-level security")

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
	// Logins names the owner, application and read logins. The runner insists on the owner, and grants the other two
	// their rights by one fixed rule after each migration.
	Logins setup.Logins
	// LockTimeout is how long a statement of a migration waits for a lock before it gives up and is tried again,
	// so a migration never queues behind a long transaction and, queued, blocks every query behind it. Zero means
	// DefaultMigrateLockTimeout.
	LockTimeout time.Duration
	// LockRetries is how many times a migration that gave up on a lock, or that the database ended to break a deadlock, is tried
	// again, after a growing wait. Zero means DefaultMigrateLockRetries.
	LockRetries int
	// Clock is where the runner reads the time, to record how long a migration took. It is required: the real clock is
	// chosen where the program is wired, and a test passes a fake one.
	Clock clock.Clock
	// HoldRemoving leaves the removing migrations (Migration.Removing) of a database that already holds migrations for a run
	// without it, and every later file of the same source with them: it is the run before a rollout, while the older build still
	// serves; the run after the rollout leaves it false. A database that holds no migration yet is new, no older build runs on
	// it, and every file is applied either way.
	HoldRemoving bool

	// step, when set, is called after each statement the runner makes for a .partitioned.sql file, with what it did; an error
	// stops the run there, as a crash would. Only the tests of this package set it.
	step func(what string) error
}

// Applied is what a run of the migrations did: the files it applied, in order, and the ones it held back (HoldRemoving).
type Applied struct {
	Done []Migration
	Held []Migration
}

func (c MigrateConfig) retries() int {
	if c.LockRetries <= 0 {
		return DefaultMigrateLockRetries
	}
	return c.LockRetries
}

// Migrate applies the migrations the ledger does not hold yet: first the kernel's, then each source in the order
// given, each file in the order of its number, each in a transaction of its own together with its row in the
// ledger (a file named .notx.sql runs outside one, and its row follows; a file named .partitioned.sql is built partition by
// partition, see applyPartitioned, and its row follows once the index is valid). It returns the migrations it applied.
//
// It refuses, before it changes anything, to run as a login other than the owner (ErrNotOwner), when one of the logins it is
// configured with does not exist (ErrMissingLogin), when an applied
// migration was edited (ErrChanged) or has gone missing (ErrMissing), and when a new migration has a lower number
// than one applied (ErrOutOfOrder). One runner at a time migrates a database: another waits for the first.
func Migrate(ctx context.Context, cfg MigrateConfig, sources ...Source) ([]Migration, error) {
	res, err := Apply(ctx, cfg, sources...)
	return res.Done, err
}

// Apply is Migrate, and also says which files it held back (MigrateConfig.HoldRemoving).
func Apply(ctx context.Context, cfg MigrateConfig, sources ...Source) (res Applied, err error) {
	files, err := Load(append([]Source{KernelSource()}, sources...)...)
	if err != nil {
		return Applied{}, err
	}
	return ApplyFiles(ctx, cfg, files)
}

// ApplyFiles is Apply for migrations already loaded (Load), which a caller may have narrowed: a test that makes the schema a
// database has in the middle of a rollout applies the files of the build up to a removing migration, and then the whole build
// with MigrateConfig.HoldRemoving, as the run before the rollout does.
func ApplyFiles(ctx context.Context, cfg MigrateConfig, files []Migration) (res Applied, err error) {
	res.Done, res.Held, err = migrate(ctx, cfg, files)
	return res, err
}

func migrate(ctx context.Context, cfg MigrateConfig, files []Migration) (done, held []Migration, err error) {
	pc, err := Config{URL: cfg.URL, Name: "launchway-migrate"}.poolConfig()
	if err != nil {
		return nil, nil, err
	}
	sc, err := newScripts(cfg.Logins, files)
	if err != nil {
		return nil, nil, err
	}
	if cfg.Clock == nil {
		return nil, nil, ErrNoClock
	}
	sc.clock = cfg.Clock
	sc.step = cfg.step
	cc := pc.ConnConfig
	// A migration may run for a long time: only the wait for a lock is bounded, and the idle limit does not apply.
	cc.RuntimeParams["statement_timeout"] = "0"
	cc.RuntimeParams["idle_in_transaction_session_timeout"] = "0"
	lockTimeout := cfg.LockTimeout
	if lockTimeout <= 0 {
		lockTimeout = DefaultMigrateLockTimeout
	}
	cc.RuntimeParams["lock_timeout"] = strconv.FormatInt(lockTimeout.Milliseconds(), 10)
	sc.lockTimeout = cc.RuntimeParams["lock_timeout"]
	conn, err := pgx.ConnectConfig(ctx, cc)
	if err != nil {
		return nil, nil, classify(ctx, fmt.Errorf("data: connect to migrate: %w", err))
	}
	defer finish(&err, func() error { return conn.Close(ctx) })
	q := dbq.New(conn)
	if err = requireOwner(ctx, q, cfg.Logins.Owner); err != nil {
		return nil, nil, err
	}
	if err = requireLogins(ctx, q, cfg.Logins); err != nil {
		return nil, nil, err
	}
	if err = lockMigrations(ctx, q); err != nil {
		return nil, nil, err
	}
	defer finish(&err, func() error { return q.UnlockMigrations(ctx, migrateLockKey) })
	rows, err := readLedger(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	pending, err := plan(files, rows, true)
	if err != nil {
		return nil, nil, err
	}
	pending, held = holdRemoving(pending, cfg.HoldRemoving && len(rows) > 0)
	for _, m := range pending {
		if err = applyMigration(ctx, conn, m, sc, cfg.retries()); err != nil {
			return done, held, fmt.Errorf("migration %s %s: %w", m.Source, m.File(), err)
		}
		done = append(done, m)
	}
	return done, held, nil
}

// holdRemoving splits the pending migrations, when hold is set, into those to apply now and those held for the run after the
// rollout: each removing migration and, in its source, every one that follows it.
func holdRemoving(pending []Migration, hold bool) (now, held []Migration) {
	if !hold {
		return pending, nil
	}
	stopped := map[string]bool{}
	for _, m := range pending {
		if stopped[m.Source] || m.Removing() {
			stopped[m.Source] = true
			held = append(held, m)
			continue
		}
		now = append(now, m)
	}
	return now, held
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
		if err := wait.For(ctx, "the migration lock to be free", wait.Jitter(lockPoll)); err != nil {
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

// requireOwner refuses a session that is not the owner login, and an owner login that is a superuser, has BYPASSRLS or the
// right to replicate, or is a member (directly or through other roles, inheriting or not) of a role that is one of those or
// a predefined role that runs programs or reads and writes files on the server. Membership counts even when the role does not
// inherit it, because SET ROLE reaches it. The application login check (CheckApplicationLogin) refuses any membership at all,
// so everything this refuses, it refuses too; the owner may be a member of roles that carry none of this power.
func requireOwner(ctx context.Context, q *dbq.Queries, owner string) error {
	who, err := q.SessionLogin(ctx, allowedOwnerRoles())
	if err != nil {
		return classify(ctx, err)
	}
	if who.Login != owner {
		return fmt.Errorf("%w: connected as %s, want %s", ErrNotOwner, who.Login, owner)
	}
	var problems []string
	for _, c := range []struct {
		bad  bool
		what string
	}{
		{who.IsSuperuser, "is a superuser"},
		{who.BypassesRowSecurity, "bypasses row-level security"},
		{who.CanReplicate, "can replicate"},
		{who.ReachesPrivilegedRole, "is a member of a role that is a superuser, bypasses row-level security, replicates, or is a predefined role that reaches the server"},
	} {
		if c.bad {
			problems = append(problems, c.what)
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s %s", ErrOwnerTooPowerful, who.Login, strings.Join(problems, ", "))
	}
	return nil
}

// requireLogins refuses a configuration that names a login the server does not have (ErrMissingLogin), naming each, before the
// runner changes anything: the setup scripts grant rights to all four, and a grant to a role that does not exist would fail the
// first migration half way through its steps.
func requireLogins(ctx context.Context, q *dbq.Queries, l setup.Logins) error {
	missing, err := q.MissingLogins(ctx, []string{l.Owner, l.App, l.Read, l.Erase})
	if err != nil {
		return classify(ctx, err)
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: %s; the administrator creates it (CREATE ROLE ... LOGIN, with none of SUPERUSER, BYPASSRLS, CREATEDB, "+
			"CREATEROLE or REPLICATION), runs the setup's access.sql on every database, and migrates again",
			ErrMissingLogin, strings.Join(missing, ", "))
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

// scripts are the statements the runner adds around the migrations of a source, rendered once.
type scripts struct {
	clock       clock.Clock
	lockTimeout string // the session's lock timeout in milliseconds
	step        func(what string) error
	logins      setup.Logins
	create      map[string]string // the statement that makes the schema of a source
	grants      map[string]string // the statements that set the rights on it
}

func newScripts(l setup.Logins, files []Migration) (*scripts, error) {
	s := &scripts{logins: l, create: map[string]string{}, grants: map[string]string{}}
	for _, m := range files {
		if _, done := s.create[m.Source]; done {
			continue
		}
		var err error
		if s.create[m.Source], err = setup.Render(setup.Schema, l, setup.Vars{Schema: m.Source}); err != nil {
			return nil, err
		}
		if s.grants[m.Source], err = setup.Render(setup.Grants, l, setup.Vars{Schema: m.Source}); err != nil {
			return nil, err
		}
		if m.Source == KernelName {
			ledger, lerr := setup.Render(setup.Ledger, l, setup.Vars{})
			if lerr != nil {
				return nil, lerr
			}
			s.grants[m.Source] += ledger
		}
	}
	return s, nil
}

// applyMigration runs one migration, and records it.
func applyMigration(ctx context.Context, conn *pgx.Conn, m Migration, sc *scripts, retries int) error {
	if m.Partitioned {
		return applyPartitioned(ctx, conn, m, sc, retries)
	}
	if !m.Transactional {
		return applyOutsideTransaction(ctx, conn, m, sc)
	}
	for attempt := 1; ; attempt++ {
		err := applyInTransaction(ctx, conn, m, sc)
		if !lockLost(err) || attempt > retries {
			return classify(ctx, err)
		}
		if werr := wait.For(ctx, "a lock held by another transaction to be released", wait.Jitter(wait.Backoff(attempt, 100*time.Millisecond, 2*time.Second))); werr != nil {
			return classify(ctx, werr)
		}
	}
}

// applyInTransaction makes the schema of the source, runs the file, sets the rights and records the migration, all or
// nothing.
func applyInTransaction(ctx context.Context, conn *pgx.Conn, m Migration, sc *scripts) error {
	start := sc.clock.Now()
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	for _, script := range []string{sc.create[m.Source], m.SQL, sc.grants[m.Source]} {
		if _, err = tx.Exec(ctx, script, pgx.QueryExecModeSimpleProtocol); err != nil {
			return errors.Join(err, rollback(ctx, tx))
		}
	}
	// A file that runs in a transaction can leave an invalid index too (CREATE INDEX ... ON ONLY on a partitioned table
	// is invalid until every partition's index is attached): none is left behind by any file.
	invalid, err := dbq.New(tx).InvalidIndexes(ctx, m.Source)
	if err == nil && len(invalid) > 0 {
		err = fmt.Errorf("%w: %s.%s", ErrInvalidIndex, m.Source, strings.Join(invalid, ", "))
	}
	if err == nil {
		err = record(ctx, tx, m, sc.clock.Now().Sub(start))
	}
	if err != nil {
		return errors.Join(err, rollback(ctx, tx))
	}
	return tx.Commit(ctx)
}

// applyOutsideTransaction runs a file that holds statements that cannot run in a transaction. A concurrent build that
// failed half way leaves an invalid index; the runner does not guess which index a file builds (reading the text would be
// fooled by a comment or a quoted name). It looks at the whole schema of the source instead: before the file runs, every
// invalid index there is dropped (concurrently), and after it runs any invalid index left there fails the migration.
func applyOutsideTransaction(ctx context.Context, conn *pgx.Conn, m Migration, sc *scripts) error {
	start := sc.clock.Now()
	q := dbq.New(conn)
	if err := dropInvalid(ctx, conn, q, sc, m.Source); err != nil {
		return classify(ctx, err)
	}
	_, execErr := conn.Exec(ctx, m.SQL, pgx.QueryExecModeSimpleProtocol)
	left, err := q.InvalidIndexes(ctx, m.Source)
	if err != nil {
		return classify(ctx, errors.Join(execErr, err))
	}
	if len(left) > 0 {
		return classify(ctx, errors.Join(fmt.Errorf("%w: %s.%s", ErrInvalidIndex, m.Source, strings.Join(left, ", ")), execErr))
	}
	if execErr != nil {
		return classify(ctx, execErr)
	}
	return classify(ctx, record(ctx, conn, m, sc.clock.Now().Sub(start)))
}

// dropInvalid drops every invalid index of the schema, which an earlier run left behind.
func dropInvalid(ctx context.Context, conn *pgx.Conn, q *dbq.Queries, sc *scripts, schema string) error {
	invalid, err := q.InvalidIndexes(ctx, schema)
	if err != nil {
		return err
	}
	for _, index := range invalid {
		drop, rerr := setup.Render(setup.DropIndex, sc.logins, setup.Vars{Schema: schema, Index: index})
		if rerr != nil {
			return rerr
		}
		if _, err = conn.Exec(ctx, drop, pgx.QueryExecModeSimpleProtocol); err != nil {
			return err
		}
	}
	return nil
}

func record(ctx context.Context, db DBTX, m Migration, took time.Duration) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return dbq.New(db).InsertApplied(ctx, dbq.InsertAppliedParams{
		ID: id, Source: m.Source, Version: m.Version, Name: m.Name, Checksum: m.Checksum,
		IsTransactional: m.Transactional, DurationMs: took.Milliseconds(),
	})
}

// allowedOwnerRoles are the predefined roles an owner may be a member of: they read and write rows, and row security still
// applies to them. Any other predefined role, including the ones PostgreSQL adds later, is refused until it is listed here.
func allowedOwnerRoles() []string {
	return []string{"pg_read_all_data", "pg_write_all_data", "pg_maintain"}
}
