package data

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Guard returns a handle that runs every statement on tx only while check returns nil. When it returns an error, the statement
// is not sent: Exec and Query return the error, and the row of QueryRow returns it from Scan. The handle a piece of work hands
// on is guarded so that code which kept it cannot use the transaction after the work it was given for has ended.
func Guard(tx DBTX, check func() error) DBTX { return &guarded{tx: tx, check: check} }

type guarded struct {
	tx    DBTX
	check func() error
}

func (g *guarded) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if err := g.check(); err != nil {
		return pgconn.CommandTag{}, err
	}
	return g.tx.Exec(ctx, sql, args...)
}

func (g *guarded) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if err := g.check(); err != nil {
		return nil, err
	}
	return g.tx.Query(ctx, sql, args...)
}

func (g *guarded) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if err := g.check(); err != nil {
		return refusedRow{err: err}
	}
	return g.tx.QueryRow(ctx, sql, args...)
}

// refusedRow is the row of a statement the guard did not send.
type refusedRow struct{ err error }

func (r refusedRow) Scan(...any) error { return r.err }
