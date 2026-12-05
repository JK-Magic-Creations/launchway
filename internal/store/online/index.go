package online

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// IndexSpec is an index to build without blocking writes.
type IndexSpec struct {
	Table   string
	Name    string
	Columns []string
	Unique  bool
	Where   string // a partial index's predicate (source text); empty for none
	// Attempts is how many times a failed build is cleaned up and tried again (default 3). A unique violation is not tried again:
	// the data has to be fixed first.
	Attempts int
	Backoff  time.Duration // between attempts (default 2 seconds, doubling)
}

// Statement is the text the build runs: the one thing that is hashed into the migration's checksum.
func (s IndexSpec) Statement() (string, error) {
	t, err := ident(s.Table)
	if err != nil {
		return "", err
	}
	n, err := ident(s.Name)
	if err != nil {
		return "", err
	}
	cols, err := idents(s.Columns)
	if err != nil {
		return "", err
	}
	u := ""
	if s.Unique {
		u = "UNIQUE "
	}
	w := ""
	if s.Where != "" {
		w = " WHERE " + s.Where
	}
	return fmt.Sprintf("CREATE %sINDEX CONCURRENTLY %s ON %s (%s)%s", u, n, t, cols, w), nil
}

// IndexResult says what BuildIndex did.
type IndexResult struct {
	Built          bool          // the index was built now (false: it was there and valid)
	DroppedInvalid bool          // an invalid index left by an interrupted build was dropped first
	Attempts       int           // builds started
	Took           time.Duration // the time of the successful build
}

// IndexState reports whether an index exists and is valid (usable, and complete).
func IndexState(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, name string) (exists, valid bool, err error) {
	err = q.QueryRowContext(ctx, `SELECT i.indisvalid AND i.indisready FROM pg_index i WHERE i.indexrelid = to_regclass($1)`, name).Scan(&valid)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	return err == nil, valid, err
}

// BuildIndex builds the index with CREATE INDEX CONCURRENTLY, which lets writes go on. A build that is interrupted (the server
// stopped, the statement was cancelled, the data had a duplicate) leaves an INVALID index behind; this finds it, drops it, and
// builds again, so running it again after any failure is the way to finish. An index that is there and valid is left alone.
func BuildIndex(ctx context.Context, db *sql.DB, s IndexSpec) (IndexResult, error) {
	var res IndexResult
	stmt, err := s.Statement()
	if err != nil {
		return res, err
	}
	attempts, backoff := s.Attempts, s.Backoff
	if attempts <= 0 {
		attempts = 3
	}
	if backoff <= 0 {
		backoff = 2 * time.Second
	}
	err = session(ctx, db, func(c *sql.Conn) error {
		var last error
		for i := 0; i < attempts; i++ {
			exists, valid, err := IndexState(ctx, c, s.Name)
			if err != nil {
				return err
			}
			if exists && valid {
				return nil
			}
			if exists && !valid {
				// An invalid index is either left by a build that did not finish, or the build of another session that is running
				// now (the index is invalid until it ends). Dropping the second would fail that build: wait for it.
				busy, err := BuildInProgress(ctx, c, s.Name)
				if err != nil {
					return err
				}
				if busy {
					if err := pause(ctx, 250*time.Millisecond); err != nil {
						return err
					}
					i--
					continue
				}
			}
			if exists { // invalid: left by a build that did not finish
				n, _ := ident(s.Name)
				if _, err := c.ExecContext(ctx, `DROP INDEX CONCURRENTLY IF EXISTS `+n); err != nil {
					return fmt.Errorf("dropping the invalid index %s left by an interrupted build: %w", s.Name, err)
				}
				res.DroppedInvalid = true
			}
			res.Attempts++
			started := time.Now()
			if _, last = c.ExecContext(ctx, stmt); last == nil {
				res.Built, res.Took = true, time.Since(started)
				return nil
			}
			if ctx.Err() != nil || sqlState(last) == stateUniqueViolation {
				break
			}
			if err := pause(ctx, backoff<<i); err != nil {
				return err
			}
		}
		return fmt.Errorf("building index %s: %w", s.Name, last)
	})
	if err != nil && ctx.Err() != nil {
		return res, fmt.Errorf("%w (an invalid index may be left; the next run drops it)", err)
	}
	return res, err
}

// BuildInProgress says whether some session is building the index now (pg_stat_progress_create_index).
func BuildInProgress(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, name string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_progress_create_index WHERE index_relid = to_regclass($1)`, name).Scan(&n)
	return n > 0, err
}

// DropInvalidIndex drops an index that is there and invalid; it reports whether it dropped one.
func DropInvalidIndex(ctx context.Context, db *sql.DB, name string) (bool, error) {
	n, err := ident(name)
	if err != nil {
		return false, err
	}
	dropped := false
	err = session(ctx, db, func(c *sql.Conn) error {
		exists, valid, err := IndexState(ctx, c, name)
		if err != nil || !exists || valid {
			return err
		}
		_, err = c.ExecContext(ctx, `DROP INDEX CONCURRENTLY IF EXISTS `+n)
		dropped = err == nil
		return err
	})
	return dropped, err
}

// joinCols names columns for an index or constraint name.
func joinCols(cols []string) string { return strings.Join(cols, "_") }
