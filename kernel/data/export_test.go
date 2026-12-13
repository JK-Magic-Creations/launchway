package data

import (
	"context"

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
