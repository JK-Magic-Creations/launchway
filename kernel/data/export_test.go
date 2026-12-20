package data

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data/internal/dbq"
)

// ChildIndexName is the name the runner gives a partition's index.
var ChildIndexName = childIndexName

// WithSteps is the configuration with a hook called after each statement the runner makes for a .partitioned.sql file: an
// error from it stops the run there.
func WithSteps(cfg MigrateConfig, step func(what string) error) MigrateConfig {
	cfg.step = step
	return cfg
}

// Concurrently runs sql as the runner runs a step built CONCURRENTLY, on conn, whose lock timeout (in milliseconds) is
// lockTimeout; step is called after the statement, as WithSteps's hook is.
func Concurrently(ctx context.Context, conn *pgx.Conn, lockTimeout, sql string, step func(what string) error) error {
	p := &partitioned{conn: conn, q: dbq.New(conn), step: step, lockTimeout: lockTimeout}
	return p.concurrently(ctx, "step", sql)
}

// CreatedTriggers is the triggers the SQL of a migration creates, as the start-up check reads them.
func CreatedTriggers(sql string) []string { return createdTriggers(sql) }

// FunctionBody is the body the SQL of a migration gives kernel.name, as the start-up check reads it.
func FunctionBody(sql, name string) (string, bool) { return functionBody(sql, name) }

// LendWithGrace is Lend with the grace of its detached rollback given.
func LendWithGrace(ctx context.Context, tx DBTX, timeout, grace time.Duration, call func(context.Context, DBTX) error) error {
	return lend(ctx, tx, timeout, grace, call)
}
