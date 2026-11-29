package engine

import (
	"context"
	"database/sql"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// The wall between Bases, as the engine hosts it (internal/store holds the
// rules; docs/development/the-wall.md explains them).

// wallState is the engine's hold on the store.
type wallState struct {
	env       *store.Env
	registry  *store.Registry
	identity  *store.Identity
	inventory *store.Inventory
	config    *store.Config
	variables *store.Variables
	keys      *store.Keys
	forge     *store.Forge
	pulls     *store.Pulls
	runners   *store.RunnerAuth
	roster    *store.Roster
	appconfig *store.AppConfig
}

// dbxConn lets the store run on the engine's database handle, so its
// statements get the same rebinding and the same wait through a failover as
// every other statement.
type dbxConn struct{ d *dbx }

func (c dbxConn) Exec(q string, a ...any) (sql.Result, error) { return c.d.Exec(q, a...) }
func (c dbxConn) Query(q string, a ...any) (*sql.Rows, error) { return c.d.Query(q, a...) }
func (c dbxConn) QueryRow(q string, a ...any) store.Row       { return c.d.QueryRow(q, a...) }
func (c dbxConn) Begin() (store.Tx, error) {
	t, err := c.d.Begin()
	if err != nil {
		return nil, err
	}
	return txConn{t}, nil
}

// BeginCtx begins a transaction bound to ctx: its statements run with the context, so the end of the context cuts them
// off and rolls the transaction back. Like Begin, it is tried again, within the stall budget, while the database is briefly
// gone, and no longer than the context lasts; a failure of the commit that may have left the change stored is marked so
// (store.OutcomeUnknown); and each statement is timed.
func (c dbxConn) BeginCtx(ctx context.Context) (store.Tx, error) {
	rt := c.d.retrier(0, true)
	for {
		t, err := c.d.DB.BeginTx(ctx, nil)
		if err == nil {
			return ctxTx{t: t, pg: c.d.pg, ctx: ctx}, nil
		}
		if ctx.Err() != nil {
			return nil, err
		}
		if e := rt.next(err); e != nil {
			return nil, e
		}
	}
}

type ctxTx struct {
	t   *sql.Tx
	pg  bool
	ctx context.Context
}

func (c ctxTx) Exec(q string, a ...any) (sql.Result, error) {
	q = rebind(c.pg, q)
	defer timeStatement(q, time.Now())
	return c.t.ExecContext(c.ctx, q, a...)
}
func (c ctxTx) Query(q string, a ...any) (*sql.Rows, error) {
	q = rebind(c.pg, q)
	defer timeStatement(q, time.Now())
	return c.t.QueryContext(c.ctx, q, a...)
}
func (c ctxTx) QueryRow(q string, a ...any) store.Row {
	q = rebind(c.pg, q)
	defer timeStatement(q, time.Now())
	return c.t.QueryRowContext(c.ctx, q, a...)
}
func (c ctxTx) Commit() error {
	err := c.t.Commit()
	if err != nil && classifyDBError(err) == classMaybeRan {
		return store.OutcomeUnknown(err)
	}
	return err
}
func (c ctxTx) Rollback() error { return c.t.Rollback() }

type txConn struct{ t *txx }

func (c txConn) Exec(q string, a ...any) (sql.Result, error) { return c.t.Exec(q, a...) }
func (c txConn) Query(q string, a ...any) (*sql.Rows, error) { return c.t.Query(q, a...) }
func (c txConn) QueryRow(q string, a ...any) store.Row       { return c.t.QueryRow(q, a...) }
func (c txConn) Commit() error                               { return c.t.Commit() }
func (c txConn) Rollback() error                             { return c.t.Rollback() }

// openWall builds the store on the engine's database. With several Bases on
// it first makes the identity keys composite (once, one-way) and, on
// PostgreSQL, puts row-level security on every Base table.
func (e *Engine) openWall(multi bool) error {
	env := &store.Env{DB: dbxConn{e.db}, PG: e.db.pg, WriteLock: e.writeLock, WriteLockCtx: e.writeLockCtx}
	reg := store.NewRegistry(env, multi)
	keys := store.NewKeys(env, reg)
	keys.Schema = func() int { return e.schema }
	e.wall = wallState{env: env, registry: reg, identity: store.NewIdentity(env), inventory: store.NewInventory(env), config: store.NewConfig(env), variables: store.NewVariables(env), keys: keys, forge: store.NewForge(env), pulls: store.NewPulls(env), runners: store.NewRunnerAuth(env), roster: store.NewRoster(env), appconfig: store.NewAppConfig(env)}
	if !multi {
		return nil
	}
	ctx := context.Background()
	if err := env.ContractKeys(ctx, schemaWall); err != nil {
		return err
	}
	if err := env.ContractSettingsKeys(ctx, schemaWallSettings); err != nil {
		return err
	}
	if err := env.ContractGitKeys(ctx, schemaWallGit); err != nil {
		return err
	}
	if err := env.ContractGitRulesKeys(ctx, schemaWallGitRules); err != nil {
		return err
	}
	if err := env.ContractPullsKeys(ctx, schemaWallPulls); err != nil {
		return err
	}
	if err := env.ContractGitRestKeys(ctx, schemaWallRestOfGit); err != nil {
		return err
	}
	if err := env.ContractRunnersCachesKeys(ctx, schemaWallRunnersCaches); err != nil {
		return err
	}
	if err := env.EnsureRLS(ctx); err != nil {
		return err
	}
	if role, err := env.CheckRole(ctx); err == nil && e.db.pg && !role.Restricted {
		e.log.Warn("several Organizations are on, but this database role is not bound by row-level security; the second lock of the wall is off until the server connects as a role that owns no tables and has no BYPASSRLS",
			"role", role.Name, "detail", role.Description)
	}
	return nil
}

// Bases is how the router, the sign-in path and the background jobs obtain
// a store.Scope. The architecture test limits who may call its doors.
func (e *Engine) Bases() *store.Registry { return e.wall.registry }

// VariableRows is the store of variables set at levels; every method takes a Scope from Bases().
func (e *Engine) VariableRows() *store.Variables { return e.wall.variables }

// ForgeRows is the store of the Git hosting core (connections, repositories, events, deliveries, hooks, old addresses,
// the trash, SSH keys); every method takes a Scope.
func (e *Engine) ForgeRows() *store.Forge { return e.wall.forge }

// PullRows is the store of pull requests, their conversation, merge queue and settings; every method takes a Scope.
func (e *Engine) PullRows() *store.Pulls { return e.wall.pulls }

// ScopeOf is the Organization the work of a context is for: the one a request was routed to (store.ScopeFrom) or, while
// there is one Organization, the default one. With several on and none resolved there is none, and the store refuses
// it: a job that has no request says whose it is with LiveContext.
func (e *Engine) ScopeOf(ctx context.Context) store.Scope {
	if sc, ok := store.ScopeFrom(ctx); ok {
		return sc
	}
	if e.wall.registry.Multi() {
		return store.Scope{}
	}
	return e.scope0()
}

// LiveContext is ctx for work that is the running server's own and not a request's (starting the Git storage,
// maintenance, mirror syncs): it acts for the Organization the server runs on, the default one, until the run engine
// and the jobs move to scopes of their own (stages S2 and S8).
func (e *Engine) LiveContext(ctx context.Context) context.Context {
	return store.WithScope(ctx, e.scope0())
}

// Identity is the store of people, sessions and tokens; every method takes a
// Scope from Bases().
func (e *Engine) Identity() *store.Identity { return e.wall.identity }

// BackgroundContext is the context for work that has no request: console commands and jobs.
func (e *Engine) BackgroundContext() context.Context { return context.Background() }

// StoreEnv returns the store's environment, for tests and the console
// commands that need a second connection under another database role.
func (e *Engine) StoreEnv() *store.Env { return e.wall.env }

// ident and scope0 are how the methods that predate Bases act: for the
// default Base, with no context of their own.
func (e *Engine) ident() *store.Identity { return e.wall.identity }
func (e *Engine) scope0() store.Scope    { return e.wall.registry.DefaultScope() }

// LiveScope is the Organization whose configuration this server runs on: the default one. The configuration that
// is applied to the running server (pools, Projects, the Runner roster, ...) is the default Organization's until the
// run engine moves (stage S2); a request for another Organization reads and writes its stored configuration through
// its own scope and never touches the running one.
func (e *Engine) LiveScope() store.Scope { return e.scope0() }

// hasNoBaseColumn says that a table has no base_id in the database this engine runs at: the build is limited to an older
// schema (tests that run an older release against a newer database), so the roster (schema 82) and the caches (schema 90)
// are as they were.
func (e *Engine) hasNoBaseColumn(table string) bool {
	switch table {
	case "runners":
		return e.schema < schemaWallGit
	case "caches":
		return e.schema < schemaWallRunnersCaches
	}
	return false
}

// rosterQ is the engine's database for the metric queries that read the roster beside the leases.
func (e *Engine) rosterQ() store.Queryer {
	if e.hasNoBaseColumn("runners") {
		return store.WithoutBase(e.db)
	}
	return e.db
}
