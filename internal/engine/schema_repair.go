package engine

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// Repair of databases that recorded a migration it did not run.
//
// Builds made on feature branches (and, once, the build deployed as candidate
// 5, commit 8de9d372) held empty stand-in migrations for numbers whose real
// migration lived on a branch that had not merged: 28 and 57 in that build,
// and many numbers from 30 to 74 in branch builds. A database started by
// such a build recorded the number as applied without its tables and
// columns. When the real migration later merged into the same number, the
// migration runner never ran it again, because the database already said it
// had. The schema check then refused to start.
//
// repairStandIns runs after the migrations and before the schema check. For
// each schema from schemaRepairFrom on whose marked tables or columns are
// missing from a database that records it, it applies that migration's real
// statements again in a form that cannot hurt what is there: CREATE TABLE and
// CREATE INDEX with IF NOT EXISTS, and ADD COLUMN only when the column is
// missing. Statements that write rows (backfills) run only when the whole
// migration was absent (every table it creates was missing), so rows that
// exist are never written twice. Nothing is dropped or rewritten. It is
// one transaction, under the same advisory lock the migrations take on
// PostgreSQL, and it logs each schema it repaired and what it created. The
// numbers repaired are recorded in meta (schemaRepairedKey).
//
// It runs twice inside migrate, under the lock the migrations take: before
// them, for what the database records now (so a migration still to come that
// alters a table a stand-in left out does not fail first), and after them.
//
// A schema that cannot be repaired this way (its table is missing but an
// earlier schema's table it alters is missing too, say) is left alone and
// named by the schema check.

// schemaRepairFrom is the first number that may have been a stand-in in a
// build that was deployed. Stand-ins below it (16 to 27) were renumbered
// before any release; 28 is still a reserved empty number (see
// reservedEmptyMigrations) and has no marker.
const schemaRepairFrom = 28

// schemaRepairedKey is the meta key listing the schemas this repair rebuilt.
const schemaRepairedKey = "standin_repaired"

// repairPlan returns, in order, what must be made again for a database that
// records schema recorded: each schema (28 up, no later than this build
// knows) whose marked tables or columns are missing. Objects that a later
// migration retired are never made again.
func repairPlan(d *dbx, recorded, known int) ([]store.MigrationRepair, error) {
	limit := min(recorded, known, len(migrations))
	skip := map[string]bool{}
	for _, m := range schemaMarkers {
		if m.retired != 0 && m.retired <= recorded {
			for _, t := range m.tables {
				skip[t] = true
			}
			for _, c := range m.columns {
				skip[c] = true
			}
		}
	}
	by := map[int]*store.MigrationRepair{}
	missing := map[int]bool{}
	var order []int
	for _, m := range schemaMarkers {
		if m.schema < schemaRepairFrom || m.schema > limit || !m.dueAt(recorded) {
			continue
		}
		r := by[m.schema]
		if r == nil {
			r = &store.MigrationRepair{Schema: m.schema, SQL: migrations[m.schema-1].sql, Skip: skip}
			by[m.schema] = r
			order = append(order, m.schema)
		}
		for _, t := range m.tables {
			ok, err := schemaTableExists(d, t)
			if err != nil {
				return nil, err
			}
			r.Tables = append(r.Tables, t)
			missing[m.schema] = missing[m.schema] || !ok
		}
		for _, c := range m.columns {
			table, column, _ := strings.Cut(c, ".")
			ok, err := schemaColumnExists(d, table, column)
			if err != nil {
				return nil, err
			}
			r.Columns = append(r.Columns, c)
			missing[m.schema] = missing[m.schema] || !ok
		}
	}
	sort.Ints(order)
	var out []store.MigrationRepair
	for _, n := range order {
		if missing[n] {
			out = append(out, *by[n])
		}
	}
	return out, nil
}

// repairStandIns completes the migrations a stand-in left out, for a
// database that records schema recorded. The caller holds the migration lock.
// It returns the schemas it rebuilt (none for a database that is whole). The
// statements are applied by store.RepairMigrations.
func repairStandIns(d *dbx, recorded, known int, log *slog.Logger) ([]int, error) {
	reps, err := repairPlan(d, recorded, known)
	if err != nil || len(reps) == 0 {
		return nil, err
	}
	done, failed, err := store.RepairMigrations(d.DB, d.pg, reps, schemaRepairedKey, func(n int, created []string) {
		log.Warn("repaired a migration that an earlier build recorded without running it: created what it brings and was missing",
			"schema", n, "created", strings.Join(created, ", "))
	})
	if failed != nil {
		// Left to the schema check, which names what is missing.
		log.Warn("could not repair a migration that an earlier build left empty; the schema check will name what is missing",
			"schema", failed.Schema, "err", failed.Err)
		return nil, nil
	}
	return done, err
}

// prepareMeta repairs, for a database that already records a schema, the migrations an earlier build recorded without
// running, before this build applies any more of them, and returns the schema the database records. It creates nothing: a new
// database has no meta table yet, and the first migration makes it (migrateOne). Called by migrate with the lock held.
func prepareMeta(d *dbx, known int, log *slog.Logger) (int, error) {
	haveMeta, err := store.TableExists(dbxConn{d}, d.pg, "meta")
	if err != nil || !haveMeta {
		return 0, err
	}
	info, err := readSchema(d)
	if err != nil {
		return 0, err
	}
	if info.Database == 0 {
		return 0, nil
	}
	done, err := repairStandIns(d, info.Database, known, log)
	if err != nil {
		return info.Database, fmt.Errorf("repairing migrations an earlier build left empty: %w", err)
	}
	return info.Database, adoptRepaired(d, done, info)
}

// readSchemaRepaired reads the schema after the migrations and repairs what
// is still missing, so that the schema check that follows sees the result.
func readSchemaRepaired(d *dbx, known int, log *slog.Logger) (SchemaInfo, error) {
	info, err := readSchema(d)
	if err != nil {
		return info, err
	}
	done, err := repairStandIns(d, info.Database, known, log)
	if err != nil {
		return info, fmt.Errorf("repairing migrations an earlier build left empty: %w", err)
	}
	return info, adoptRepaired(d, done, info)
}
