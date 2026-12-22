package data_test

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	neturl "net/url"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data/internal/dbq"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

//go:embed testdata/hold_lock.sql testdata/hold_other_lock.sql testdata/blocked_tables.sql testdata/remove_duplicate.sql
var holdLock embed.FS

// probe is a migration source under the name "probe", from one of the directories of testdata.
func probe(dir string) data.Source {
	return data.Source{Name: "probe", FS: os.DirFS("testdata/" + dir)}
}

func ownerConfig(url string) data.MigrateConfig {
	return data.MigrateConfig{URL: url, Logins: testlib.Logins(), Clock: clock.NewFake(time.Unix(0, 0))}
}

// ledger lists what the database says was applied, as "source/number".
func ledger(t *testing.T, url string) []string {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	rows, err := dbq.New(pool).ListApplied(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		out = append(out, r.Source+"/"+r.Name)
	}
	return out
}

// hasLedger says whether the database has a ledger yet.
func hasLedger(t *testing.T, url string) bool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	has, err := dbq.New(pool).LedgerExists(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return has
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// kernelLedger is what the ledger holds for the kernel's own migrations, whatever their number grows to.
func kernelLedger(t *testing.T) []string {
	t.Helper()
	files, err := data.Load(data.KernelSource())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		out = append(out, f.Source+"/"+f.Name)
	}
	return out
}

func TestMigrateAppliesTheKernelFirstThenEachSourceInOrderAndOnlyOnce(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	k := len(kernelLedger(t))
	done, err := data.Migrate(t.Context(), ownerConfig(url), probe("ok"))
	if err != nil || len(done) != k+3 {
		t.Fatalf("applied %d, %v", len(done), err)
	}
	want := append(kernelLedger(t), "probe/create_things", "probe/add_note", "probe/index_names")
	if got := ledger(t, url); !equal(got, want) {
		t.Fatalf("ledger %v, want %v", got, want)
	}
	if done[0].Source != data.KernelName || done[k].File() != "0001_create_things.sql" || done[k+2].File() != "0003_index_names.notx.sql" {
		t.Fatalf("order of the run: %v", done)
	}
	again, err := data.Migrate(t.Context(), ownerConfig(url), probe("ok"))
	if err != nil || len(again) != 0 {
		t.Fatalf("a second run applied %d, %v", len(again), err)
	}
}

// asOwner is the migration config of a run that connects as the probe login and names it as the owner.
func asOwner(login *pgxpool.Pool) data.MigrateConfig {
	cc := login.Config().ConnConfig
	cfg := ownerConfig(cc.ConnString())
	cfg.Logins.Owner = cc.User
	return cfg
}

// An owner that can switch row-level security off is refused before anything is changed, whether the right is its own or
// reached through a role it is a member of (inheriting it or not, directly or through another role).
func TestMigrateRefusesAnOwnerThatCanBypassRowSecurity(t *testing.T) {
	db := testlib.Database(t)
	for _, script := range []testlib.Probe{testlib.OwnerBypassDirect, testlib.OwnerSuperDirect, testlib.OwnerSuperMember,
		testlib.LoginBypassMember, testlib.OwnerBypassMemberNoInherit, testlib.OwnerBypassChain,
		testlib.OwnerReplicationDirect, testlib.OwnerReplicationMember, testlib.LoginProgramMember, testlib.OwnerProgramThroughGroup,
		testlib.OwnerReadFilesMember, testlib.OwnerWriteFilesMember} {
		t.Run(string(script), func(t *testing.T) {
			owner := testlib.ProbeLogin(t, db, script)
			// Whatever the owner check refuses, the application check refuses too: the two cannot drift apart.
			if err := data.CheckApplicationLogin(t.Context(), owner); !errors.Is(err, data.ErrLoginTooPowerful) {
				t.Fatalf("the application check passed a login the owner check refuses: %v", err)
			}
			done, err := data.Migrate(t.Context(), asOwner(owner))
			if !errors.Is(err, data.ErrOwnerTooPowerful) || len(done) != 0 {
				t.Fatalf("applied %d, %v", len(done), err)
			}
			if errors.Is(err, data.ErrNotOwner) {
				t.Fatalf("refused as another login, not for its rights: %v", err)
			}
		})
	}
}

// A login that is none of those is accepted: one that is a member of a role with no such right passes the check, and the
// owner of the setup passes and has nothing left to apply on a migrated database.
func TestMigrateAcceptsAnOwnerThatCannotBypassRowSecurity(t *testing.T) {
	db := testlib.Database(t)
	// Predefined roles that read and write rows stay allowed: row security still applies to them.
	for _, script := range []testlib.Probe{testlib.LoginPlain, testlib.OwnerPlainGroupMember, testlib.OwnerReadAllDataMember,
		testlib.OwnerWriteAllDataMember, testlib.OwnerMaintainMember} {
		t.Run(string(script), func(t *testing.T) {
			owner := testlib.ProbeLogin(t, db, script)
			// It passes the owner check; what it cannot do later (it owns nothing) is another error.
			if _, err := data.Migrate(t.Context(), asOwner(owner)); errors.Is(err, data.ErrOwnerTooPowerful) || errors.Is(err, data.ErrNotOwner) {
				t.Fatalf("refused as an owner: %v", err)
			}
		})
	}
	done, err := data.Migrate(t.Context(), ownerConfig(testlib.OwnerURL(t, testlib.DatabaseURL(t))))
	if err != nil || len(done) != 0 {
		t.Fatalf("the owner login: applied %d, %v", len(done), err)
	}
}

func TestMigrateRunsOnlyAsTheOwnerLogin(t *testing.T) {
	app := testlib.DatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(app)); !errors.Is(err, data.ErrNotOwner) {
		t.Errorf("the application login: %v", err)
	}
	if _, err := data.Migrate(t.Context(), ownerConfig(testlib.NeedPostgres(t))); !errors.Is(err, data.ErrNotOwner) {
		t.Errorf("a superuser: %v", err)
	}
	if _, err := data.Migrate(t.Context(), data.MigrateConfig{Clock: clock.NewFake(time.Unix(0, 0))}); !errors.Is(err, data.ErrNoURL) {
		t.Errorf("no address: %v", err)
	}
	if _, err := data.Migrate(t.Context(), data.MigrateConfig{URL: "postgres://nobody@127.0.0.1:1/none?connect_timeout=1&sslmode=disable", Clock: clock.NewFake(time.Unix(0, 0))}); err == nil {
		t.Error("an unreachable server")
	}
}

// An installation that lacks one of the four logins (one made before the erase login existed) is refused before anything is
// changed, with an error of its own that names the login; once the configuration names logins that exist, every migration runs.
func TestMigrateRefusesALoginThatDoesNotExistBeforeChangingAnything(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	cfg := ownerConfig(url)
	cfg.Logins.Erase = "lw_never_made"
	done, err := data.Migrate(t.Context(), cfg)
	if !errors.Is(err, data.ErrMissingLogin) || len(done) != 0 {
		t.Fatalf("a missing erase login: applied %d, %v", len(done), err)
	}
	all, err := data.Load(data.KernelSource())
	if err != nil {
		t.Fatal(err)
	}
	if done, err = data.Migrate(t.Context(), ownerConfig(url)); err != nil || len(done) != len(all) {
		t.Fatalf("after the refusal: applied %d of %d, %v", len(done), len(all), err)
	}
}

func TestMigrateRefusesAChangedPastMigration(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), probe("ok")); err != nil {
		t.Fatal(err)
	}
	if _, err := data.Migrate(t.Context(), ownerConfig(url), probe("changed")); !errors.Is(err, data.ErrChanged) {
		t.Fatalf("an edited migration: %v", err)
	}
	if _, err := data.Migrate(t.Context(), ownerConfig(url), probe("renamed")); !errors.Is(err, data.ErrChanged) {
		t.Fatalf("a renamed migration: %v", err)
	}
}

func TestMigrateRefusesAMissingPastMigration(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), probe("ok")); err != nil {
		t.Fatal(err)
	}
	if _, err := data.Migrate(t.Context(), ownerConfig(url), probe("missing")); !errors.Is(err, data.ErrMissing) {
		t.Fatalf("a deleted migration: %v", err)
	}
	if _, err := data.Migrate(t.Context(), ownerConfig(url)); !errors.Is(err, data.ErrMissing) {
		t.Fatalf("a whole source that is gone: %v", err)
	}
}

func TestMigrateRefusesFilesThatBreakTheRules(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	for _, dir := range []string{"gap", "repeat", "badname", "emptyfile", "no_such_directory"} {
		if _, err := data.Migrate(t.Context(), ownerConfig(url), probe(dir)); !errors.Is(err, data.ErrInvalidMigration) {
			t.Errorf("%s: %v", dir, err)
		}
	}
	dup := []data.Source{probe("ok"), probe("ok")}
	if _, err := data.Migrate(t.Context(), ownerConfig(url), dup...); !errors.Is(err, data.ErrInvalidMigration) {
		t.Errorf("a source registered twice: %v", err)
	}
	kernel := data.Source{Name: data.KernelName, FS: os.DirFS("testdata/ok")}
	if _, err := data.Migrate(t.Context(), ownerConfig(url), kernel); !errors.Is(err, data.ErrInvalidMigration) {
		t.Errorf("a second kernel: %v", err)
	}
	if hasLedger(t, url) {
		t.Error("a refused run changed the database")
	}
}

func TestAFailedMigrationLeavesNothingOfItselfBehind(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	done, err := data.Migrate(t.Context(), ownerConfig(url), probe("failing"))
	if err == nil || len(done) != len(kernelLedger(t))+1 {
		t.Fatalf("applied %d before the failure, %v", len(done), err)
	}
	if got := ledger(t, url); !equal(got, append(kernelLedger(t), "probe/create_things")) {
		t.Fatalf("ledger %v", got)
	}
	// The half-done table was rolled back with the migration: running the fixed one starts from the same place.
	if _, err := data.Migrate(t.Context(), ownerConfig(url), probe("failing")); err == nil {
		t.Fatal("the failing migration passed the second time")
	}
}

func TestTwoRunnersMigrateOnceBetweenThem(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	var wg sync.WaitGroup
	counts := make([]int, 2)
	errs := make([]error, 2)
	for i := range counts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var done []data.Migration
			done, errs[i] = data.Migrate(t.Context(), ownerConfig(url), probe("ok"))
			counts[i] = len(done)
		}()
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || counts[0]+counts[1] != len(kernelLedger(t))+3 {
		t.Fatalf("applied %v, errors %v", counts, errs)
	}
}

// holdingLock takes an exclusive lock on the probe table in a transaction and keeps it until release is called.
func holdingLock(t *testing.T, url string) (release func()) {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	body, err := fs.ReadFile(holdLock, "testdata/hold_lock.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), string(body)); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			if err := tx.Rollback(context.Background()); err != nil {
				t.Error(err)
			}
			pool.Close()
		})
	}
}

func TestAMigrationWaitsForALockAndTriesAgain(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), probe("lockwait_a")); err != nil {
		t.Fatal(err)
	}
	release := holdingLock(t, url)
	defer release()
	releaser := spawn.Go(t.Context(), "release the lock", func(ctx context.Context) error {
		if err := wait.For(ctx, "the migration to wait for the lock", 600*time.Millisecond); err != nil {
			return err
		}
		release()
		return nil
	})
	cfg := data.MigrateConfig{URL: url, Logins: testlib.Logins(), Clock: clock.NewFake(time.Unix(0, 0)), LockTimeout: 100 * time.Millisecond, LockRetries: 50}
	done, err := data.Migrate(t.Context(), cfg, probe("lockwait_b"))
	if err != nil || len(done) != 1 {
		t.Fatalf("applied %d, %v", len(done), err)
	}
	if err = releaser.Wait(t.Context()); err != nil {
		t.Fatalf("the releaser: %v", err)
	}
}

func TestAMigrationGivesUpWhenTheLockIsNeverFree(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), probe("lockwait_a")); err != nil {
		t.Fatal(err)
	}
	release := holdingLock(t, url)
	defer release()
	cfg := data.MigrateConfig{URL: url, Logins: testlib.Logins(), Clock: clock.NewFake(time.Unix(0, 0)), LockTimeout: 50 * time.Millisecond, LockRetries: 1}
	if _, err := data.Migrate(t.Context(), cfg, probe("lockwait_b")); !errors.Is(err, data.ErrLockTimeout) {
		t.Fatalf("got %v, want ErrLockTimeout", err)
	}
}

// sqlFile is the text of a file of testdata.
func sqlFile(t *testing.T, name string) string {
	t.Helper()
	body, err := fs.ReadFile(holdLock, "testdata/"+name)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// patient is the address of the database for the administrator, whose sessions look for a deadlock only after ten minutes: in a deadlock
// with one of them, the other session is the one the database ends.
func patient(t *testing.T, address string) string {
	t.Helper()
	at, err := neturl.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := neturl.Parse(testlib.NeedPostgres(t))
	if err != nil {
		t.Fatal(err)
	}
	q := admin.Query()
	q.Set("deadlock_timeout", "10min")
	admin.Path, admin.RawQuery = at.Path, q.Encode()
	return admin.String()
}

// A migration and another transaction each hold a table the other waits for. The database ends the migration, and the runner applies it
// again once the other has finished.
func TestAMigrationThatADeadlockEndedIsTriedAgain(t *testing.T) {
	address := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(address), probe("deadlock_a")); err != nil {
		t.Fatal(err)
	}
	other, err := pgx.Connect(t.Context(), patient(t, address))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := other.Close(context.Background()); cerr != nil {
			t.Error(cerr)
		}
	}()
	tx, err := other.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(t.Context(), sqlFile(t, "hold_lock.sql")); err != nil {
		t.Fatal(err)
	}
	watch := testlib.Watch(t, address)
	// The migration waits for a lock for longer than the database takes to look for a deadlock, so only a deadlock can end its wait.
	cfg := data.MigrateConfig{URL: address, Logins: testlib.Logins(), Clock: clock.NewFake(time.Unix(0, 0)), LockTimeout: time.Minute, LockRetries: 3}
	run := spawn.Go(t.Context(), "migrate", func(ctx context.Context) error {
		done, merr := data.Migrate(ctx, cfg, probe("deadlock_b"))
		if merr == nil && len(done) != 1 {
			return fmt.Errorf("applied %d files", len(done))
		}
		return merr
	})
	for !watch.LockWaiting(t.Context()) {
		runtime.Gosched()
	}
	// The migration holds the second table and waits for the first: this closes the circle, and is answered when the migration is ended.
	if _, err = tx.Exec(t.Context(), sqlFile(t, "hold_other_lock.sql")); err != nil {
		t.Fatalf("the other transaction: %v", err)
	}
	if err = tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = run.Wait(t.Context()); err != nil {
		t.Fatalf("the migration: %v", err)
	}
	if got := ledger(t, address); got[len(got)-1] != "probe/both" {
		t.Errorf("the ledger ends with %v", got[len(got)-1])
	}
}

// The migrations of signing in through a provider run while servers work, on tables a request locks in an order of its own. A file that
// blocks the writers of two of them can wait for a request that waits for it, so each blocks those of one table at most.
func TestEachMigrationOfTheProvidersBlocksOneTableAtMost(t *testing.T) {
	files := kernelFiles(t)
	first := slices.IndexFunc(files, func(m data.Migration) bool { return m.Name == "identity_providers" })
	last := slices.IndexFunc(files, func(m data.Migration) bool { return m.Name == "contract_validate_session_proof" })
	if first < 0 || last < first {
		t.Fatal("the migrations are not there")
	}
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.ApplyFiles(t.Context(), ownerConfig(url), files[:first]); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := conn.Close(context.Background()); cerr != nil {
			t.Error(cerr)
		}
	}()
	watch, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close()
	want := map[string][]string{
		"identity_providers": {"members"}, "session_proof": {"person_sessions"}, "token_connection": {"tokens"}, "person_recovered": {"people"},
		"contract_identity_connections_recorded": {"identity_connections"}, "contract_external_identities_recorded": {"external_identities"},
		"contract_session_proof": {"person_sessions"}, "contract_validate_session_proof": {},
	}
	for _, m := range files[first : last+1] {
		tx, terr := conn.Begin(t.Context())
		if terr != nil {
			t.Fatal(terr)
		}
		if _, terr = tx.Exec(t.Context(), m.SQL, pgx.QueryExecModeSimpleProtocol); terr != nil {
			t.Fatalf("%s: %v", m.File(), terr)
		}
		rows, terr := watch.Query(t.Context(), sqlFile(t, "blocked_tables.sql"))
		if terr != nil {
			t.Fatal(terr)
		}
		blocked, terr := pgx.CollectRows(rows, pgx.RowTo[string])
		if terr != nil {
			t.Fatal(terr)
		}
		if tables, listed := want[m.Name]; !listed || !slices.Equal(blocked, tables) {
			t.Errorf("%s blocks the writers of %v, want %v", m.File(), blocked, tables)
		}
		if terr = tx.Commit(t.Context()); terr != nil {
			t.Fatal(terr)
		}
	}
}

func TestACancelledRunStopsAtOnce(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := data.Migrate(ctx, ownerConfig(url)); !errors.Is(err, data.ErrCanceled) {
		t.Fatalf("got %v", err)
	}
}

func TestAFailedConcurrentIndexIsFoundAndRefused(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	_, err := data.Migrate(t.Context(), ownerConfig(url), probe("badindex"))
	if err == nil {
		t.Fatal("a unique index over duplicates was built")
	}
	if !errors.Is(err, data.ErrInvalidIndex) {
		t.Fatalf("the invalid index it left was not found: %v", err)
	}
}

// A build that failed half way leaves an invalid index; running the file again drops it and builds it anew.
func TestAFailedConcurrentIndexIsDroppedAndBuiltAgainOnTheNextRun(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), probe("badindex")); !errors.Is(err, data.ErrInvalidIndex) {
		t.Fatalf("first run: %v", err)
	}
	pool := pgPool(t, url)
	fix, err := holdLock.ReadFile("testdata/remove_duplicate.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(t.Context(), string(fix), pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	done, err := data.Migrate(t.Context(), ownerConfig(url), probe("badindex"))
	if err != nil || len(done) != 1 || done[0].Version != 3 {
		t.Fatalf("second run: %v, %v", done, err)
	}
}

// The runner finds a left-over invalid index by looking at the schema, not by reading the file: a comment that looks like
// the start of another index build does not hide the real one.
func TestAnInvalidIndexIsFoundWhateverTheFileSaysAboutIt(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), probe("badindex_decoy")); !errors.Is(err, data.ErrInvalidIndex) {
		t.Fatalf("got %v, want ErrInvalidIndex", err)
	}
}

// A file that runs in a transaction cannot leave an invalid index behind either: the migration is rolled back.
func TestATransactionalFileThatLeavesAnInvalidIndexIsRolledBack(t *testing.T) {
	url := testlib.EmptyDatabaseURL(t)
	if _, err := data.Migrate(t.Context(), ownerConfig(url), probe("onlyindex")); !errors.Is(err, data.ErrInvalidIndex) {
		t.Fatalf("got %v, want ErrInvalidIndex", err)
	}
	if got := ledger(t, url); !equal(got, kernelLedger(t)) {
		t.Fatalf("the ledger holds %v after the refused file", got)
	}
}

// Switching row security off does not open the wall to the owner: the database raises an error for a table that has a policy
// the owner is subject to, instead of returning rows.
func TestTheOwnerCannotSwitchRowSecurityOff(t *testing.T) {
	appURL := testlib.DatabaseURL(t, fixture.Source())
	pool := pgPool(t, testlib.OwnerURL(t, appURL))
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err = conn.Exec(t.Context(), "SET row_security = off"); err != nil {
		t.Fatalf("the setting itself is allowed: %v", err)
	}
	var n int
	err = conn.QueryRow(t.Context(), "SELECT count(*) FROM fixture.widgets").Scan(&n)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("with row_security off the owner read %d rows or failed otherwise: %v", n, err)
	}
}
