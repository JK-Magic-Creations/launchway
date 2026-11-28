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

// schemasToRepair returns the schemas, in order, that the database records
// and whose marked objects are missing.
func schemasToRepair(d *dbx, recorded int) ([]int, error) {
	set := map[int]bool{}
	for _, m := range schemaMarkers {
		if m.schema < schemaRepairFrom || !m.dueAt(recorded) || m.schema > len(migrations) {
			continue
		}
		missing := false
		for _, t := range m.tables {
			ok, err := schemaTableExists(d, t)
			if err != nil {
				return nil, err
			}
			missing = missing || !ok
		}
		for _, c := range m.columns {
			table, column, _ := strings.Cut(c, ".")
			ok, err := schemaColumnExists(d, table, column)
			if err != nil {
				return nil, err
			}
			missing = missing || !ok
		}
		if missing {
			set[m.schema] = true
		}
	}
	var out []int
	for n := range set {
		out = append(out, n)
	}
	sort.Ints(out)
	return out, nil
}

// repairStandIns completes the migrations a stand-in left out. It returns
// the schemas it rebuilt (none for a database that is whole). The statements
// are applied by store.RepairMigrations.
func repairStandIns(d *dbx, recorded int, log *slog.Logger) ([]int, error) {
	todo, err := schemasToRepair(d, recorded)
	if err != nil || len(todo) == 0 {
		return nil, err
	}
	var reps []store.MigrationRepair
	for _, n := range todo {
		reps = append(reps, store.MigrationRepair{Schema: n, SQL: migrations[n-1].sql})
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

// repairAndCheck completes any migration an earlier build recorded without
// running (a stand-in) before the check refuses the database for lacking it.
func repairAndCheck(d *dbx, recorded int, log *slog.Logger) error {
	if _, err := repairStandIns(d, recorded, log); err != nil {
		return fmt.Errorf("repairing migrations an earlier build left empty: %w", err)
	}
	return checkSchemaMarkers(d, recorded, log)
}
