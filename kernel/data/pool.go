package data

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data/internal/dbq"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data/setup"
)

// Defaults of the limits every connection of a pool carries.
const (
	DefaultStatementTimeout = 30 * time.Second
	DefaultLockTimeout      = 5 * time.Second
	DefaultIdleInTxTimeout  = 30 * time.Second
	DefaultMaxConns         = 10
	// DefaultAcquireTimeout is how long a transaction waits for a free connection before it fails with ErrPoolExhausted.
	DefaultAcquireTimeout = 5 * time.Second
)

// Config says how a Pool connects. The zero value of every field but URL means the default.
type Config struct {
	// URL is the address of the database, with the login and its password. The application connects as the
	// application login.
	URL string
	// MaxConns is the most connections the pool opens.
	MaxConns int32
	// StatementTimeout ends any statement that runs longer.
	StatementTimeout time.Duration
	// LockTimeout ends any statement that waits longer for a lock.
	LockTimeout time.Duration
	// IdleInTxTimeout ends a transaction that sits idle longer.
	IdleInTxTimeout time.Duration
	// Name is shown in the database's list of sessions, to tell programs apart.
	Name string
	// AcquireTimeout is the longest a transaction waits for a free connection. When every connection is held (by callers that
	// wait for one another, say) it fails with ErrPoolExhausted after this long instead of waiting for ever.
	AcquireTimeout time.Duration
	// AbandonGrace is how long the connection of a transaction that was given up on while a statement was going waits for the
	// statement to end before it is closed whatever is going (a row that was never scanned never ends); zero is the default.
	AbandonGrace time.Duration
}

// ErrNoURL means a Config has no address.
var ErrNoURL = errors.New("data: no database address")

func orDefault(d, def time.Duration) time.Duration {
	if d <= 0 {
		return def
	}
	return d
}

// poolConfig turns a Config into the driver's, with the three timeouts set as parameters of every session, so the
// limits hold for a statement however it was started.
func (c Config) poolConfig() (*pgxpool.Config, error) {
	if c.URL == "" {
		return nil, ErrNoURL
	}
	pc, err := pgxpool.ParseConfig(c.URL)
	if err != nil {
		return nil, fmt.Errorf("data: database address: %w", err)
	}
	pc.ConnConfig.DialFunc = keepLastWords(pc.ConnConfig.DialFunc)
	pc.MaxConns = DefaultMaxConns
	if c.MaxConns > 0 {
		pc.MaxConns = c.MaxConns
	}
	if err := refuseOrgSetting(pc.ConnConfig.RuntimeParams); err != nil {
		return nil, err
	}
	l := c.limits()
	pc.ConnConfig.RuntimeParams["statement_timeout"] = l.statement
	pc.ConnConfig.RuntimeParams["lock_timeout"] = l.lock
	pc.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = l.idle
	if c.Name != "" {
		pc.ConnConfig.RuntimeParams["application_name"] = c.Name
	}
	return pc, nil
}

func (c Config) limits() limits {
	ms := func(d time.Duration) string { return strconv.FormatInt(d.Milliseconds(), 10) }
	return limits{statement: ms(orDefault(c.StatementTimeout, DefaultStatementTimeout)), lock: ms(orDefault(c.LockTimeout, DefaultLockTimeout)),
		idle: ms(orDefault(c.IdleInTxTimeout, DefaultIdleInTxTimeout))}
}

// Pool is a set of connections to the database. Run work through InTx; there is no way to take a connection out.
type Pool struct {
	pool *pgxpool.Pool
	// erase is true for a pool on the erase login (OpenErase).
	erase   bool
	limits  limits
	idle    time.Duration
	acquire time.Duration
	grace   time.Duration
	life    context.Context
	stop    context.CancelFunc
}

// limits are the three timeouts, in milliseconds, as set at the start of every transaction, and the longest a transaction may
// last: the limit stored on the pool's login, read when the pool opened (checkLongestTransaction).
type limits struct {
	statement, lock, idle string
	longest               time.Duration
}

// OrgSetting is the name of the session setting the row-level policy of every walled table reads: the Organization a
// transaction is bound to. The wall function of the ledger migration, the catalogue check of the migration gate and
// the tenancy part all use this one name; a test ties the migration text to it.
const OrgSetting = "launchway.org"

// UnitWrittenSetting is the name of the transaction-local setting the triggers of the wall set when a statement writes a table
// behind the wall: the names of the tables written, which the end of a unit of work reads (kernel/work). The migration that
// makes the triggers, the query of the end of a unit and the migration check use this one name; a test ties them to it.
const UnitWrittenSetting = "launchway.unit_written"

// The other transaction-local settings of the check of a unit at its commit (migration 0033): the tables written that need an
// entry, whether an entry was recorded, whether the check is queued, whether the transaction is the kernel's own unrecorded work
// ("off") and the bookkeeping of its unit of work. Only the functions of that migration and the binding of an Organization set
// them.
const (
	UnitUnrecordedSetting = "launchway.unit_unrecorded"
	UnitRecordedSetting   = "launchway.unit_recorded"
	UnitQueuedSetting     = "launchway.unit_queued"
	UnitSetting           = "launchway.unit"
	UnitKeptSetting       = "launchway.unit_kept"
)

// apply sets the timeouts for the rest of the transaction and, in the same round trip, reads the Organization setting: it must be
// empty, or the connection carries a binding from outside a transaction. transaction_timeout is always set, for the transaction
// only: the login's limit (LongestTransaction at most), or the transaction's most when that is shorter; so a session setting left
// on the connection (raw SQL that lifted the limit for the session) never carries into a transaction of the pool. The same
// statement puts the session's own value back to the login's limit, at no cost of its own; the limit of the transaction does
// not rest on it. The database keeps a running limit when a shorter one is set inside the transaction, so the running one is
// first turned off: the limit counts from this, the transaction's first statement.
func (l limits) apply(ctx context.Context, tx pgx.Tx, most time.Duration) error {
	var bound string
	longest := l.longest
	if longest <= 0 || longest > LongestTransaction {
		longest = LongestTransaction
	}
	limit := longest
	if most > 0 && most < limit {
		limit = most
	}
	ms := func(d time.Duration) string { return strconv.FormatInt(max(d.Milliseconds(), 1), 10) }
	err := tx.QueryRow(ctx, "SELECT set_config('statement_timeout', $1, true) || set_config('lock_timeout', $2, true) || set_config('idle_in_transaction_session_timeout', $3, true) || set_config('transaction_timeout', $6, false) || set_config('transaction_timeout', '0', true) || set_config('transaction_timeout', $5, true), coalesce(current_setting($4, true), '')",
		l.statement, l.lock, l.idle, OrgSetting, ms(limit), ms(longest)).Scan(new(string), &bound)
	if err != nil {
		return err
	}
	if bound != "" {
		return ErrStaleBinding
	}
	return nil
}

// BoundOrganization returns the Organization the transaction is bound to, or the empty string when it is bound to none.
func BoundOrganization(ctx context.Context, tx DBTX) (string, error) {
	var bound string
	err := tx.QueryRow(ctx, "SELECT coalesce(current_setting($1, true), '')", OrgSetting).Scan(&bound)
	return bound, err
}

// Open connects a Pool, checks that the database answers and that the login is one the application may run as
// (CheckApplicationLogin): it refuses to start under a login that owns tables, is a superuser or can run DDL.
func Open(ctx context.Context, cfg Config) (*Pool, error) {
	WarmKernelSchema() // the start-up check reads it inside a transaction; see kernelFiles
	return open(ctx, cfg, false, false, func(ctx context.Context, db DBTX) error { return CheckApplicationLogin(ctx, db) })
}

// ErrNotSchemaOwner means a pool for the host's owner-only commands was opened on a login that does not own the kernel's schema.
var ErrNotSchemaOwner = errors.New("data: the pool for the host's owner-only commands runs only as the login that owns the kernel's schema")

// OpenOwner connects a Pool as the owner login, named by owner, for the few host commands that make what the application login
// must never make (the token of the host's command for an Organization's Owner: the database refuses a token made by the host
// to any other login). It refuses a session on any other login (ErrNotOwner), an owner login that is a superuser, bypasses row
// security, replicates or reaches a role that does (ErrOwnerTooPowerful), and a login that does not own the schema of the kernel
// (ErrNotSchemaOwner). Row security still applies to it: its transactions are bound to one Organization as any are. The server
// never opens it: Open refuses this login.
func OpenOwner(ctx context.Context, cfg Config, owner string) (*Pool, error) {
	return open(ctx, cfg, false, true, func(ctx context.Context, db DBTX) error { return requireSchemaOwner(ctx, db, owner) })
}

// requireSchemaOwner holds a session to the owner login's checks and to owning the kernel's schema.
func requireSchemaOwner(ctx context.Context, db DBTX, owner string) error {
	q := dbq.New(db)
	if err := requireOwner(ctx, q, owner); err != nil {
		return err
	}
	owns, err := q.OwnsKernelSchema(ctx)
	if err != nil {
		return classify(ctx, err)
	}
	if !owns {
		return fmt.Errorf("%w: %s", ErrNotSchemaOwner, owner)
	}
	return nil
}

// OpenErase connects a Pool as the erase login, named by erase: the login that deletes the ledger of an Organization that is
// being deleted and nothing else (see setup.Logins). It refuses a session on any other login, the owner, the application and
// the read login included (ErrNotErase), and an erase login that fails the application login's check (ErrLoginTooPowerful).
// Erase tells such a pool apart.
func OpenErase(ctx context.Context, cfg Config, erase string) (*Pool, error) {
	return open(ctx, cfg, true, false, func(ctx context.Context, db DBTX) error { return requireErase(ctx, db, erase) })
}

// requireErase refuses a session that is not the erase login, then holds it to the check of the application login.
func requireErase(ctx context.Context, db DBTX, erase string) error {
	who, err := dbq.New(db).SessionLogin(ctx, allowedOwnerRoles())
	if err != nil {
		return err
	}
	if who.Login != erase {
		return fmt.Errorf("%w: connected as %s, want %s", ErrNotErase, who.Login, erase)
	}
	return CheckApplicationLogin(ctx, db)
}

// open checks that the database answers and holds the login to check, then connects a Pool.
func open(ctx context.Context, cfg Config, erase, owner bool, check func(ctx context.Context, db DBTX) error) (*Pool, error) {
	pc, err := cfg.poolConfig()
	if err != nil {
		return nil, err
	}
	longest, err := startupChecks(ctx, pc.ConnConfig, startupBudget(cfg), owner, check)
	if err != nil {
		return nil, classify(ctx, err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, classify(ctx, fmt.Errorf("data: open pool: %w", err))
	}
	l := cfg.limits()
	l.longest = longest
	life, stop := context.WithCancel(ctx)
	return &Pool{pool: pool, erase: erase, limits: l, idle: orDefault(cfg.IdleInTxTimeout, DefaultIdleInTxTimeout), acquire: orDefault(cfg.AcquireTimeout, DefaultAcquireTimeout), grace: orDefault(cfg.AbandonGrace, abandonGrace), life: life, stop: stop}, nil
}

// minStartupBudget is the least statement timeout of the start-up checks.
const minStartupBudget = DefaultStatementTimeout

// startupBudget is the statement timeout of the start-up checks: the configured timeout of the application's statements when
// that is longer than the least, and the least otherwise. The checks are catalog queries whose time grows with the load of the
// server, so a short timeout meant for application statements must not decide whether the application starts.
func startupBudget(cfg Config) time.Duration { return max(minStartupBudget, cfg.StatementTimeout) }

// startupChecks runs the checks of the database and the login on one connection of its own, opened with the start-up budget as
// its statement timeout, so that no statement of the start (the connection's setup and the ping included) runs under the
// application's timeout. The connection is closed afterwards; the pool's connections never carry the budget.
func startupChecks(ctx context.Context, base *pgx.ConnConfig, budget time.Duration, owner bool, check func(ctx context.Context, db DBTX) error) (longest time.Duration, err error) {
	cc := base.Copy()
	params := make(map[string]string, len(cc.RuntimeParams)+1)
	maps.Copy(params, cc.RuntimeParams)
	params["statement_timeout"] = strconv.FormatInt(budget.Milliseconds(), 10)
	cc.RuntimeParams = params
	conn, err := pgx.ConnectConfig(ctx, cc)
	if err != nil {
		return 0, fmt.Errorf("data: database does not answer: %w", err)
	}
	defer func() {
		if cerr := conn.Close(ctx); cerr != nil {
			err = errors.Join(err, fmt.Errorf("data: close the start-up connection: %w", cerr))
		}
	}()
	if err = conn.Ping(ctx); err != nil {
		return 0, fmt.Errorf("data: database does not answer: %w", err)
	}
	if owner {
		// The owner login stores no transaction limit of its own (the setup stores it on the logins the server connects as), so its
		// transactions take the longest the pool allows.
		return LongestTransaction, check(ctx, conn)
	}
	longest, lerr := checkLongestTransaction(ctx, conn)
	if err = errors.Join(check(ctx, conn), lerr); err != nil {
		return 0, err
	}
	return longest, nil
}

// Erase reports whether the pool connects as the erase login (OpenErase).
func (p *Pool) Erase() bool { return p.erase }

// Close closes every connection once the work using them is done.
func (p *Pool) Close() {
	p.stop()
	p.pool.Close()
}

// IdleInTxTimeout is how long a transaction of the pool may sit idle before the database ends it and closes its connection:
// work that holds a transaction open while it waits on something else must end its wait well before.
func (p *Pool) IdleInTxTimeout() time.Duration { return p.idle }

// Ping reports whether the database answers.
func (p *Pool) Ping(ctx context.Context) error {
	return classify(ctx, p.pool.Ping(ctx))
}

// refuseOrgSetting refuses a database address that sets a setting of the kernel's own namespace for every connection
// (a parameter of that name, or one inside the options parameter): a binding set at connection time would hold for
// every transaction on the connection.
func refuseOrgSetting(params map[string]string) error {
	for name, value := range params {
		if strings.HasPrefix(strings.ToLower(name), "launchway.") || (name == "options" && strings.Contains(strings.ToLower(value), "launchway.")) {
			return fmt.Errorf("data: database address sets %q: settings of the launchway namespace are bound per transaction, never per connection", name)
		}
	}
	return nil
}

// AppendOnlyTable is one of the tables that only ever grow; see setup.AppendOnlyTable.
type AppendOnlyTable = setup.AppendOnlyTable

// AppendOnly is the pinned list of the tables that only ever grow, the one the setup of the kernel's schema holds the database to.
func AppendOnly() []AppendOnlyTable { return setup.AppendOnly() }
