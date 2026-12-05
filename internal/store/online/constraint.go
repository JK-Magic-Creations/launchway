package online

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand"
	"time"
)

// LockPolicy is how a short exclusive step waits for its lock. Asking for ACCESS EXCLUSIVE on a table queues every new reader and
// writer behind the request until it is granted or gives up, so a long transaction that holds even a read lock (a dump does) would
// stall the table for the whole lock timeout of each try. The timeout is therefore short, the tries are many, with a pause that
// grows and is jittered between them, and the whole is bounded by a budget; when the budget is spent the step fails with a reason a
// person can read (ErrGaveUp) and the runner shows it as needing attention.
type LockPolicy struct {
	Timeout  time.Duration // lock_timeout of each try: the longest any other session waits behind one try (default 150 ms)
	Budget   time.Duration // total time for all tries (default 2 minutes)
	Attempts int           // a cap on tries, for tests (default none: the budget decides)
	Backoff  time.Duration // pause after the first failed try, doubling with jitter to at most Max (default 50 ms)
	Max      time.Duration // default 1 second
}

func (p LockPolicy) norm() LockPolicy {
	if p.Timeout <= 0 {
		p.Timeout = 150 * time.Millisecond
	}
	if p.Budget <= 0 {
		p.Budget = 2 * time.Minute
	}
	if p.Backoff <= 0 {
		p.Backoff = 50 * time.Millisecond
	}
	if p.Max <= 0 {
		p.Max = time.Second
	}
	return p
}

// ErrGaveUp is wrapped by the error of a step that could not get its lock within its budget.
var ErrGaveUp = errors.New("online: could not get the lock within the budget")

// withLock runs f in a short transaction on its own connection under the policy; a try that times out waiting for a lock is
// retried after a jittered, growing pause. It returns the number of tries and the time of the one that succeeded.
func withLock(ctx context.Context, db *sql.DB, p LockPolicy, what string, f func(tx *sql.Tx) error) (tries int, took time.Duration, err error) {
	p = p.norm()
	begun := time.Now()
	err = session(ctx, db, func(c *sql.Conn) error {
		wait := p.Backoff
		for tries = 1; ; tries++ {
			started := time.Now()
			err := inTx(ctx, c, p.Timeout, f)
			if err == nil {
				took = time.Since(started)
				return nil
			}
			if !retryable(err) {
				return err
			}
			if (p.Attempts > 0 && tries >= p.Attempts) || time.Since(begun)+wait > p.Budget {
				return fmt.Errorf("%s: %w: %d tries in %s, each waiting %s for a lock another session kept (a long transaction, a dump?): %v",
					what, ErrGaveUp, tries, time.Since(begun).Round(time.Millisecond), p.Timeout, err)
			}
			if err := pause(ctx, wait/2+time.Duration(rand.Int63n(int64(wait/2)+1))); err != nil {
				return err
			}
			wait = min(wait*2, p.Max)
		}
	})
	return tries, took, err
}

// ConstraintState reports whether a constraint of the table exists, and whether it is validated.
func ConstraintState(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, table, name string) (exists, validated bool, err error) {
	err = q.QueryRowContext(ctx, `SELECT convalidated FROM pg_constraint WHERE conrelid = to_regclass($1) AND conname = $2`, table, name).Scan(&validated)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	return err == nil, validated, err
}

// AddConstraintNotValid adds a CHECK or FOREIGN KEY constraint without checking the rows that are there: the lock it takes is
// short, and new writes are checked from then on. definition is the constraint's text after its name (CHECK (...), FOREIGN KEY
// (...) REFERENCES ...); NOT VALID is added here. A constraint that exists is left alone.
func AddConstraintNotValid(ctx context.Context, db *sql.DB, table, name, definition string, p LockPolicy) error {
	t, err := ident(table)
	if err != nil {
		return err
	}
	n, err := ident(name)
	if err != nil {
		return err
	}
	if exists, _, err := ConstraintState(ctx, db, table, name); err != nil || exists {
		return err
	}
	_, _, err = withLock(ctx, db, p, "adding constraint "+name, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s ADD CONSTRAINT %s %s NOT VALID`, t, n, definition))
		return err
	})
	return err
}

// ValidateConstraint checks the rows that were there before a NOT VALID constraint was added. It takes a lock that lets reads and
// writes go on, so it needs no timeout, and it is the long step. A constraint that is validated already is left alone.
func ValidateConstraint(ctx context.Context, db *sql.DB, table, name string) (time.Duration, error) {
	t, err := ident(table)
	if err != nil {
		return 0, err
	}
	n, err := ident(name)
	if err != nil {
		return 0, err
	}
	exists, validated, err := ConstraintState(ctx, db, table, name)
	if err != nil {
		return 0, err
	}
	if !exists {
		return 0, fmt.Errorf("online: table %s has no constraint %s to validate", table, name)
	}
	if validated {
		return 0, nil
	}
	started := time.Now()
	err = session(ctx, db, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s VALIDATE CONSTRAINT %s`, t, n))
		return err
	})
	return time.Since(started), err
}

// NotNullResult says what SetNotNull did and how long each part took.
type NotNullResult struct {
	Already  bool // the column was NOT NULL
	Validate time.Duration
	Lock     time.Duration // the exclusive step
}

// SetNotNull makes a column NOT NULL without the scan under an exclusive lock: a CHECK (column IS NOT NULL) is added NOT VALID and
// validated (the long part, with writes going on), then SET NOT NULL uses it as its proof and does not scan, then the check is
// dropped. Each part looks first at what is done, so it can be run again after a crash.
func SetNotNull(ctx context.Context, db *sql.DB, table, column string, p LockPolicy) (NotNullResult, error) {
	var res NotNullResult
	t, err := ident(table)
	if err != nil {
		return res, err
	}
	col, err := ident(column)
	if err != nil {
		return res, err
	}
	var notNull bool
	err = db.QueryRowContext(ctx, `SELECT a.attnotnull FROM pg_attribute a WHERE a.attrelid = to_regclass($1) AND a.attname = $2 AND NOT a.attisdropped`, table, column).Scan(&notNull)
	if errors.Is(err, sql.ErrNoRows) {
		return res, fmt.Errorf("online: table %s has no column %s", table, column)
	}
	if err != nil {
		return res, err
	}
	if notNull {
		res.Already = true
		return res, nil
	}
	check := shortName(table, column, "nn_chk")
	if err := AddConstraintNotValid(ctx, db, table, check, "CHECK ("+col+" IS NOT NULL)", p); err != nil {
		return res, err
	}
	if res.Validate, err = ValidateConstraint(ctx, db, table, check); err != nil {
		return res, err
	}
	_, res.Lock, err = withLock(ctx, db, p, "setting "+column+" NOT NULL", func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s ALTER COLUMN %s SET NOT NULL`, t, col)); err != nil {
			return err
		}
		c, _ := ident(check)
		_, err := tx.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s`, t, c))
		return err
	})
	return res, err
}
