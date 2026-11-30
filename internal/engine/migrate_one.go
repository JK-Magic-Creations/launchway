package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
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
	started := time.Now()
	for _, stmt := range strings.Split(render(d.pg, migrations[i].sql), ";\n") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := tx.Exec(stmt); err != nil {
			return 0, fmt.Errorf("migration %d: %w\n%s", i+1, lockTimeoutHint(err), strings.TrimSpace(stmt))
		}
	}
	took := time.Since(started)
	minimum := max(info.Minimum, minimumFor(i+1))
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
	}
	return i + 1, tx.Commit()
}
