package data

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Defaults of the limits every connection of a pool carries.
const (
	DefaultStatementTimeout = 30 * time.Second
	DefaultLockTimeout      = 5 * time.Second
	DefaultIdleInTxTimeout  = 30 * time.Second
	DefaultMaxConns         = 10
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
	pc.MaxConns = DefaultMaxConns
	if c.MaxConns > 0 {
		pc.MaxConns = c.MaxConns
	}
	ms := func(d time.Duration) string { return strconv.FormatInt(d.Milliseconds(), 10) }
	pc.ConnConfig.RuntimeParams["statement_timeout"] = ms(orDefault(c.StatementTimeout, DefaultStatementTimeout))
	pc.ConnConfig.RuntimeParams["lock_timeout"] = ms(orDefault(c.LockTimeout, DefaultLockTimeout))
	pc.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = ms(orDefault(c.IdleInTxTimeout, DefaultIdleInTxTimeout))
	if c.Name != "" {
		pc.ConnConfig.RuntimeParams["application_name"] = c.Name
	}
	return pc, nil
}

// Pool is a set of connections to the database. Run work through InTx; there is no way to take a connection out.
type Pool struct {
	pool *pgxpool.Pool
}

// Open connects a Pool, checks that the database answers and that the login is one the application may run as
// (CheckApplicationLogin): it refuses to start under a login that owns tables, is a superuser or can run DDL.
func Open(ctx context.Context, cfg Config) (*Pool, error) {
	pc, err := cfg.poolConfig()
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, classify(ctx, fmt.Errorf("data: open pool: %w", err))
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, classify(ctx, fmt.Errorf("data: database does not answer: %w", err))
	}
	if err := CheckApplicationLogin(ctx, pool); err != nil {
		pool.Close()
		return nil, classify(ctx, err)
	}
	return &Pool{pool: pool}, nil
}

// Close closes every connection once the work using them is done.
func (p *Pool) Close() { p.pool.Close() }

// Ping reports whether the database answers.
func (p *Pool) Ping(ctx context.Context) error {
	return classify(ctx, p.pool.Ping(ctx))
}
