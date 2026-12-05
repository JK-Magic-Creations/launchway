package engine

// The constructors of online steps: each takes a spec of the helpers in internal/store/online, derives from it the text that is
// hashed into the migration's checksum, and runs the helper. A migration lists steps; it does not write their SQL by hand.

import (
	"context"
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/store/online"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic("internal/engine: online step: " + err.Error())
	}
	return v
}

// indexStep builds an index concurrently.
func indexStep(name string, spec online.IndexSpec, sqlite string) onlineStep {
	return onlineStep{made: true, Name: name, RunsAs: online.RunsAsOwner, Tables: []string{spec.Table}, Text: []string{must(spec.Statement())}, SQLite: sqlite,
		run: func(ctx context.Context, r *online.Env) error {
			res, err := online.BuildIndex(ctx, r.DB, spec)
			if err == nil && res.DroppedInvalid {
				r.Log.Warn("an interrupted index build had left an invalid index; it was dropped and built again", "index", spec.Name)
			}
			return err
		}}
}

// swapKeyStep builds the unique index on the new key and switches the primary key (or the unique constraint) to it.
func swapKeyStep(name string, spec online.SwapSpec, sqlite string) onlineStep {
	return onlineStep{made: true, Name: name, RunsAs: online.RunsAsOwner, Tables: []string{spec.Table}, Text: must(spec.Statements()), SQLite: sqlite,
		run: func(ctx context.Context, r *online.Env) error {
			res, err := online.SwapKey(ctx, r.DB, spec)
			if err == nil {
				r.Log.Info("a key was switched", "table", spec.Table, "columns", strings.Join(spec.Columns, ","), "already", res.AlreadyDone,
					"index_ms", res.Index.Took.Milliseconds(), "swap_ms", res.Swap.Milliseconds(), "tries", res.Tries)
			}
			return err
		}}
}

// addConstraintStep adds a CHECK or FOREIGN KEY constraint NOT VALID.
func addConstraintStep(name, table, constraint, definition, sqlite string) onlineStep {
	return onlineStep{made: true, Name: name, RunsAs: online.RunsAsOwner, Tables: []string{table}, SQLite: sqlite,
		Text: []string{fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s %s NOT VALID", table, constraint, definition)},
		run: func(ctx context.Context, r *online.Env) error {
			return online.AddConstraintNotValid(ctx, r.DB, table, constraint, definition, online.LockPolicy{})
		}}
}

// validateStep validates a constraint that was added NOT VALID. It waits until no server older than the migration is running (the
// servers must write what the constraint checks), as a contract does.
func validateStep(name, table, constraint string) onlineStep {
	return onlineStep{made: true, Name: name, RunsAs: online.RunsAsOwner, Tables: []string{table}, NeedsNoOlder: true,
		Text: []string{fmt.Sprintf("ALTER TABLE %s VALIDATE CONSTRAINT %s", table, constraint)},
		run: func(ctx context.Context, r *online.Env) error {
			_, err := online.ValidateConstraint(ctx, r.DB, table, constraint)
			return err
		}}
}

// notNullStep makes a column NOT NULL through a validated check.
func notNullStep(name, table, column, sqlite string) onlineStep {
	check := table + "_" + column + "_nn_chk"
	return onlineStep{made: true, Name: name, RunsAs: online.RunsAsOwner, Tables: []string{table}, SQLite: sqlite,
		Text: []string{
			fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s CHECK (%s IS NOT NULL) NOT VALID", table, check, column),
			fmt.Sprintf("ALTER TABLE %s VALIDATE CONSTRAINT %s", table, check),
			fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET NOT NULL", table, column),
			fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT %s", table, check),
		},
		run: func(ctx context.Context, r *online.Env) error {
			_, err := online.SetNotNull(ctx, r.DB, table, column, online.LockPolicy{})
			return err
		}}
}

// backfillStep fills a column in batches. It is the one step that runs as the server's own role: it only writes rows. It walks the
// table again after the cursor reaches the end, until a whole pass finds nothing left to do, because servers that do not know the
// column keep inserting rows behind the cursor; running servers of the migration's build write the column themselves, and the step
// that checks the result (validateStep) waits until no older server is running.
func backfillStep(name string, spec online.BackfillSpec, sqlite string) onlineStep {
	n := spec.BatchRows
	if n <= 0 {
		n = 1000
	}
	return onlineStep{made: true, Name: name, RunsAs: online.RunsAsApp, Tables: nil, SQLite: sqlite, Backfill: true, Batch: n,
		Text:    []string{must(spec.Statement()), fmt.Sprintf("batch of at most %d rows", n)},
		Version: fmt.Sprintf("backfill/1 key=%s type=%s", spec.KeyColumn, spec.KeyType),
		run: func(ctx context.Context, r *online.Env) error {
			s := spec
			s.Cursor, s.RowsDone, s.Checkpoint = r.Job.Cursor, r.Job.RowsDone, r.Checkpoint
			_, err := online.BackfillComplete(ctx, r.DB, s)
			return err
		}}
}
