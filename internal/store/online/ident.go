package online

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

var identRe = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// ident checks that s is a plain lower-case identifier (a table, column, index or constraint name chosen in the source, never
// by a person) and returns it quoted.
func ident(s string) (string, error) {
	if !identRe.MatchString(s) {
		return "", fmt.Errorf("online: %q is not a plain lower-case identifier of at most 63 characters", s)
	}
	return `"` + s + `"`, nil
}

func idents(list []string) (string, error) {
	if len(list) == 0 {
		return "", errors.New("online: no columns given")
	}
	out := make([]string, len(list))
	for i, s := range list {
		q, err := ident(s)
		if err != nil {
			return "", err
		}
		out[i] = q
	}
	return strings.Join(out, ", "), nil
}

// sqlState is the SQLSTATE of a PostgreSQL error, or "".
func sqlState(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

const (
	stateLockNotAvailable = "55P03"
	stateDeadlock         = "40P01"
	stateUniqueViolation  = "23505"
	stateDependent        = "2BP01"
)

// retryable says whether the error is a lock that could not be had in time, which the next try may get.
func retryable(err error) bool {
	s := sqlState(err)
	return s == stateLockNotAvailable || s == stateDeadlock
}

// pause waits d, or until ctx ends.
func pause(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// ApplicationName is the application_name of the connections the online helpers run their statements on.
const ApplicationName = "launchway-online"

// session runs f on one connection of the pool whose statement_timeout is off (an index build is long on purpose) and whose
// settings are put back before the connection returns to the pool.
func session(ctx context.Context, db *sql.DB, f func(c *sql.Conn) error) error {
	c, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := c.ExecContext(ctx, `SET statement_timeout = 0`); err != nil {
		return err
	}
	// The helper's sessions say who they are, so that a session that waits behind one of them can be told from one that waits behind
	// the application's own sessions (pg_stat_activity, pg_blocking_pids, the server's lock-wait log).
	if _, err := c.ExecContext(ctx, `SET application_name = '`+ApplicationName+`'`); err != nil {
		return err
	}
	defer func() {
		// The context may be over; the reset must still happen so that the pooled connection is clean.
		rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = c.ExecContext(rctx, `RESET application_name`)
		_, _ = c.ExecContext(rctx, `RESET statement_timeout`)
		_, _ = c.ExecContext(rctx, `RESET lock_timeout`)
	}()
	return f(c)
}

// inTx runs f in a transaction on c whose lock timeout is lock.
func inTx(ctx context.Context, c *sql.Conn, lock time.Duration, f func(tx *sql.Tx) error) error {
	tx, err := c.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`SET LOCAL lock_timeout = '%dms'`, lock.Milliseconds())); err != nil {
		return err
	}
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// shortName makes a name of at most 63 bytes from parts, keeping it readable and, when it had to be cut, unique.
func shortName(parts ...string) string {
	s := strings.Join(parts, "_")
	if len(s) <= 63 {
		return s
	}
	var h uint32 = 2166136261
	for i := 0; i < len(s); i++ {
		h = (h ^ uint32(s[i])) * 16777619
	}
	return fmt.Sprintf("%s_%08x", s[:54], h)
}
