package online

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// MaxBatchRows is the largest batch a backfill may ask for. The lint refuses a declared backfill above it.
const MaxBatchRows = 10000

// BackfillSpec is a column (or columns) to fill in bounded batches, walking the table by its key.
type BackfillSpec struct {
	Table     string
	KeyColumn string // a single-column key to walk by, unique in the table
	KeyType   string // "text" (default) or "bigint"
	// Set is what the UPDATE sets, source text such as `base_id = 'default'`. Where limits the rows to the ones that still need it
	// (`base_id IS NULL`), so that running a batch again changes nothing that is done. Both are written in the source and are never
	// built from what a person typed.
	Set   string
	Where string
	// BatchRows is the most rows one batch takes (default 1000, at most MaxBatchRows). The batch is made smaller when it takes
	// longer than TargetBatch, and larger again when it takes much less, never above BatchRows.
	BatchRows   int
	TargetBatch time.Duration // default 200 ms
	LockTimeout time.Duration // how long a batch waits for a row another transaction holds (default 200 ms)
	Pause       time.Duration // between batches (default 20 ms)
	Retries     int           // batches that timed out on a lock, in a row, before giving up (default 50)
	// Cursor and RowsDone are where to start (a resumed job); Checkpoint is called inside each batch's transaction, before it
	// commits, with the key the batch ended at and the rows walked so far, so that the cursor and the batch commit together or not
	// at all. If it returns an error the batch is rolled back and the backfill stops with that error.
	Cursor     string
	RowsDone   int64
	Checkpoint func(ctx context.Context, tx *sql.Tx, cursor string, rowsDone int64) error
}

// Statement is the text a batch runs, with the bounds as placeholders; it is hashed into the migration's checksum with the batch size.
func (s BackfillSpec) Statement() (string, error) {
	t, err := ident(s.Table)
	if err != nil {
		return "", err
	}
	k, err := ident(s.KeyColumn)
	if err != nil {
		return "", err
	}
	if s.Set == "" {
		return "", errors.New("online: a backfill has nothing to set")
	}
	w := ""
	if s.Where != "" {
		w = " AND (" + s.Where + ")"
	}
	return fmt.Sprintf("UPDATE %s SET %s WHERE %s > <cursor> AND %s <= <batch end>%s", t, s.Set, k, k, w), nil
}

// BackfillResult says what a backfill did.
type BackfillResult struct {
	Batches     int
	RowsWalked  int64 // keys walked, in all runs (RowsDone at the start included)
	LongestTx   time.Duration
	LockRetries int
	Updated     int64 // rows the batches changed (the keys walked that still needed it)
	Sweeps      int   // passes made over the table after the first (BackfillComplete)
}

func (s BackfillSpec) norm() BackfillSpec {
	if s.KeyType == "" {
		s.KeyType = "text"
	}
	if s.BatchRows <= 0 {
		s.BatchRows = 1000
	}
	s.BatchRows = min(s.BatchRows, MaxBatchRows)
	if s.TargetBatch <= 0 {
		s.TargetBatch = 200 * time.Millisecond
	}
	if s.LockTimeout <= 0 {
		s.LockTimeout = 200 * time.Millisecond
	}
	if s.Pause < 0 {
		s.Pause = 0
	} else if s.Pause == 0 {
		s.Pause = 20 * time.Millisecond
	}
	if s.Retries <= 0 {
		s.Retries = 50
	}
	return s
}

// Backfill walks the table by its key in batches, each its own short transaction with a short lock timeout, with a pause between
// them, and returns when the key is past the end. It can be stopped (context) at any point and started again with the Cursor and
// RowsDone it was last given by Checkpoint.
func Backfill(ctx context.Context, db *sql.DB, s BackfillSpec) (BackfillResult, error) {
	var res BackfillResult
	if _, err := s.Statement(); err != nil {
		return res, err
	}
	s = s.norm()
	if s.KeyType != "text" && s.KeyType != "bigint" {
		return res, fmt.Errorf("online: key type %q is not text or bigint", s.KeyType)
	}
	t, _ := ident(s.Table)
	k, _ := ident(s.KeyColumn)
	cast := "::" + s.KeyType
	cursor, done, n := s.Cursor, s.RowsDone, s.BatchRows
	res.RowsWalked = done
	extra := ""
	if s.Where != "" {
		extra = " AND (" + s.Where + ")"
	}
	misses := 0
	started := cursor != "" || done > 0
	for {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		began := time.Now()
		var end sql.NullString
		var count, changed int64
		err := func() error {
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			defer tx.Rollback()
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(`SET LOCAL lock_timeout = '%dms'`, s.LockTimeout.Milliseconds())); err != nil {
				return err
			}
			lower, args := "", []any{n}
			if started {
				lower, args = fmt.Sprintf("WHERE %s > $2%s", k, cast), []any{n, cursor}
			}
			if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT max(key)::text, count(*) FROM (SELECT %s AS key FROM %s %s ORDER BY %s LIMIT $1) b`, k, t, lower, k), args...).Scan(&end, &count); err != nil {
				return err
			}
			if count == 0 {
				return nil
			}
			upd := fmt.Sprintf(`UPDATE %s SET %s WHERE %s <= $1%s%s`, t, s.Set, k, cast, extra)
			uargs := []any{end.String}
			if started {
				upd = fmt.Sprintf(`UPDATE %s SET %s WHERE %s > $2%s AND %s <= $1%s%s`, t, s.Set, k, cast, k, cast, extra)
				uargs = append(uargs, cursor)
			}
			r, err := tx.ExecContext(ctx, upd, uargs...)
			if err != nil {
				return err
			}
			changed, _ = r.RowsAffected()
			if s.Checkpoint != nil {
				if err := s.Checkpoint(ctx, tx, end.String, done+count); err != nil {
					return fmt.Errorf("%w", &checkpointError{err})
				}
			}
			return tx.Commit()
		}()
		var ce *checkpointError
		switch {
		case errors.As(err, &ce):
			return res, ce.err
		case err != nil && retryable(err):
			res.LockRetries++
			if misses++; misses > s.Retries {
				return res, fmt.Errorf("backfilling %s: a row stayed locked for %d tries of %s each: %w", s.Table, misses, s.LockTimeout, err)
			}
			n = max(n/2, 10)
			if err := pause(ctx, s.Pause*time.Duration(min(misses, 20))); err != nil {
				return res, err
			}
			continue
		case err != nil:
			return res, fmt.Errorf("backfilling %s after key %q: %w", s.Table, cursor, err)
		}
		misses = 0
		if count == 0 {
			return res, nil
		}
		took := time.Since(began)
		res.Batches++
		res.Updated += changed
		res.LongestTx = max(res.LongestTx, took)
		cursor, started = end.String, true
		done += count
		res.RowsWalked = done
		switch {
		case took > 2*s.TargetBatch:
			n = max(n/2, 10)
		case took < s.TargetBatch/2 && n < s.BatchRows:
			n = min(n*2, s.BatchRows)
		}
		if err := pause(ctx, s.Pause); err != nil {
			return res, err
		}
	}
}

type checkpointError struct{ err error }

func (e *checkpointError) Error() string { return "checkpoint: " + e.err.Error() }

// FormatKey renders an integer key as the cursor text.
func FormatKey(n int64) string { return strconv.FormatInt(n, 10) }

// BackfillComplete is Backfill followed by the closing check the batches alone cannot give: a server that does not know the new
// column keeps writing rows without it, behind the cursor, while the backfill walks on. After the cursor reaches the end it walks
// the table again from the start, on the same condition, until a whole pass finds no row that still needs the change, and only
// then returns. What must be true of the running servers for that to end is that they write the column: the pass finds the rows of
// servers that do not once, and they are written again behind it for as long as they run, which is why a step that checks the
// result (validate) waits until no server older than the migration is running.
func BackfillComplete(ctx context.Context, db *sql.DB, s BackfillSpec) (BackfillResult, error) {
	total, err := Backfill(ctx, db, s)
	if err != nil {
		return total, err
	}
	for {
		again := s
		again.Cursor, again.RowsDone = "", 0
		r, err := Backfill(ctx, db, again)
		total.Batches += r.Batches
		total.LockRetries += r.LockRetries
		total.Updated += r.Updated
		total.RowsWalked = r.RowsWalked
		total.LongestTx = max(total.LongestTx, r.LongestTx)
		total.Sweeps++
		if err != nil || r.Updated == 0 {
			return total, err
		}
	}
}
