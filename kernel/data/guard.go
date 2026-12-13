package data

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Gate is what a guarded handle asks before each statement. Enter says whether the statement may be sent; when it returns nil,
// Leave is called once the statement was sent (for Query, once the call returned). A gate that shuts waits for the statements it
// let in to leave, so the check and the sending are one step to whoever shuts it.
type Gate interface {
	Enter() error
	Leave()
}

// Guard returns a handle that runs every statement on tx only when gate lets it in. When it does not, the statement is not
// sent: Exec and Query return the gate's error, and the row of QueryRow returns it from Scan. The handle a piece of work hands
// on is guarded so that code which kept it cannot use the transaction after the work it was given for has ended.
func Guard(tx DBTX, gate Gate) DBTX { return &guarded{tx: tx, gate: gate} }

type guarded struct {
	tx   DBTX
	gate Gate
}

func (g *guarded) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if err := g.gate.Enter(); err != nil {
		return pgconn.CommandTag{}, err
	}
	defer g.gate.Leave()
	return g.tx.Exec(ctx, sql, args...)
}

func (g *guarded) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if err := g.gate.Enter(); err != nil {
		return nil, err
	}
	rows, err := g.tx.Query(ctx, sql, args...)
	g.gate.Leave()
	if rows == nil {
		return nil, err
	}
	return connless{rows}, err
}

// connless are the rows of a guarded statement without the connection they came on: the driver's rows hand it out (Conn), and
// through it a statement would run outside the gate, and after the transaction on whatever the pool gave the connection to next.
type connless struct{ pgx.Rows }

// Conn is no connection.
func (connless) Conn() *pgx.Conn { return nil }

// QueryRow sends its statement inside the gate: the driver sends it when QueryRow is called, and Scan only reads the answer.
func (g *guarded) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if err := g.gate.Enter(); err != nil {
		return refusedRow{err: err}
	}
	defer g.gate.Leave()
	return g.tx.QueryRow(ctx, sql, args...)
}

// refusedRow is the row of a statement the guard did not send.
type refusedRow struct{ err error }

func (r refusedRow) Scan(...any) error { return r.err }
