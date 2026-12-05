package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/store/online"
)

// migrateOne applies the next migration, if this build knows one the
// database lacks, and returns its number; 0 if there was none to apply.
//
// A new database has no meta table yet: the first migration makes it, in its own transaction, as the role that migrates. A
// server that finds the database whole creates nothing here.
//
// From schema 94 the migration is also written to the ledger, and the version mirrored into schema_state. A database that
// had no ledger gets the rows of everything before schema 94 from migration 94 itself (backfillLedger).
func migrateOne(d *dbx, known int) (int, error) {
	tx, err := beginMigration(d)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	q := txConn{tx}
	haveMeta, err := store.TableExists(q, d.pg, "meta")
	if err != nil {
		return 0, err
	}
	var info SchemaInfo
	if haveMeta {
		if info, err = readSchema(tx); err != nil {
			return 0, err
		}
	} else if known > 0 {
		if err := store.CreateMeta(q); err != nil {
			return 0, fmt.Errorf("creating the tables of a new database: %w", err)
		}
	}
	if info.Database >= known {
		return 0, nil
	}
	i := info.Database
	om := onlineOf(i + 1)
	if om != nil && d.pg {
		// Before anything is applied: a server that does not own the tables the steps will change refuses here, whole, and not
		// half way (the steps run later, outside this transaction, and need the owner).
		if err := refuseUnlessOwner(tx, i+1, om); err != nil {
			return 0, err
		}
	}
	started := time.Now()
	for _, stmt := range strings.Split(render(d.pg, migrations[i].sql), ";\n") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := tx.Exec(stmt); err != nil {
			return 0, fmt.Errorf("migration %d: %w\n%s", i+1, lockTimeoutHint(err), strings.TrimSpace(stmt))
		}
	}
	if om != nil && !d.pg {
		// SQLite has no concurrent builds and its tables are small: the steps' simple form runs in this transaction.
		for _, st := range om.steps {
			for _, stmt := range strings.Split(render(false, st.SQLite), ";\n") {
				if strings.TrimSpace(stmt) == "" {
					continue
				}
				if _, err := tx.Exec(stmt); err != nil {
					return 0, fmt.Errorf("migration %d, step %s: %w\n%s", i+1, st.Name, err, strings.TrimSpace(stmt))
				}
			}
		}
	}
	took := time.Since(started)
	minimum := max(info.Minimum, minimumFor(i+1))
	if om != nil && om.kind == kindContract && !d.pg {
		minimum = max(minimum, i+1) // nothing runs later on SQLite, and one process is connected: the contract is complete
	}
	if err := store.SetSchemaMeta(q, i+1, minimum); err != nil {
		return 0, err
	}
	if haveLedger, err := store.TableExists(q, d.pg, "schema_migrations"); err != nil {
		return 0, err
	} else if haveLedger {
		if i+1 == schemaLedger {
			if err := backfillLedger(tx, i); err != nil {
				return 0, fmt.Errorf("writing the ledger of the migrations before %d: %w", schemaLedger, err)
			}
		}
		if err := recordMigration(tx, i+1, took, i+1, minimum); err != nil {
			return 0, err
		}
		if om != nil {
			if err := queueSteps(tx, d.pg, i+1, om); err != nil {
				return 0, fmt.Errorf("queueing the online steps of migration %d: %w", i+1, err)
			}
		}
	}
	return i + 1, tx.Commit()
}

// queueSteps writes the job row of each step of an online migration, in the transaction that applied its own part: waiting on
// PostgreSQL, where the runner will run them, and done on SQLite, where the transaction did.
func queueSteps(tx *txx, pg bool, number int, m *onlineMigration) error {
	state := online.StateWaiting
	if !pg {
		state = online.StateDone
	}
	jobs := online.Jobs{Q: tx, PG: pg}
	for i, s := range m.steps {
		if err := jobs.Declare(context.Background(), number, s.Name, i, s.RunsAs, state, time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// refuseUnlessOwner stops a migration whose online steps change tables the connection's role does not own, before it applies
// anything: the steps run outside the transaction, as the owner, and a server that cannot run them must not apply the part that
// queues them.
func refuseUnlessOwner(tx *txx, number int, m *onlineMigration) error {
	var tables []string
	for _, s := range m.steps {
		if s.RunsAs == online.RunsAsOwner {
			tables = append(tables, s.Tables...)
		}
	}
	role, not, err := online.Owns(context.Background(), tx, tables)
	if err != nil {
		return err
	}
	if len(not) > 0 {
		return fmt.Errorf("migration %d has online steps that change %s, which the database role %q does not own, so nothing of it was applied. "+
			"Start this server once with the database address of the role that owns the tables (the migration owner); it queues the steps and runs them, "+
			"and servers that connect as the application role serve while it does. A separate migrate command is planned and does not exist yet",
			number, strings.Join(not, ", "), role)
	}
	return nil
}
