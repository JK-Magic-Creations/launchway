package store

import (
	"database/sql"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	repairCreateRE = regexp.MustCompile(`(?is)^\s*CREATE\s+(UNIQUE\s+)?(TABLE|INDEX)\s+(IF\s+NOT\s+EXISTS\s+)?(\w+)`)
	repairAlterRE  = regexp.MustCompile(`(?is)^\s*ALTER\s+TABLE\s+(\w+)\s+ADD\s+COLUMN\s+(\w+)`)
	repairDropRE   = regexp.MustCompile(`(?is)^\s*DROP\s`)
)

// MigrationRepair is one migration to apply again: its number and its SQL as
// written (with {{BIG}} and the other placeholders still in it).
type MigrationRepair struct {
	Schema int
	SQL    string
}

// RepairFailure is the migration a repair could not complete and why.
type RepairFailure struct {
	Schema int
	Err    error
}

// RepairMigrations applies each migration's statements again to a database
// that records them but lacks what they bring (an earlier build recorded an
// empty stand-in for the number). It never drops or rewrites data:
//
//   - CREATE TABLE and CREATE INDEX run with IF NOT EXISTS;
//   - ADD COLUMN runs only when the column is missing (SQLite has no
//     ADD COLUMN IF NOT EXISTS, so the catalog is read);
//   - DROP statements are skipped;
//   - statements that write rows (backfills) run only when every table the
//     migration creates was missing, so rows that exist are not written twice.
//
// All of it is one transaction, under the migration advisory lock on
// PostgreSQL, and the schemas repaired are recorded in meta under metaKey.
// If a statement fails, nothing is changed and the failure is returned
// as the second result (the error is nil: the caller decides what to do).
// logRepaired is called for each schema, with what was created.
func RepairMigrations(db *sql.DB, pg bool, reps []MigrationRepair, metaKey string, logRepaired func(schema int, created []string)) ([]int, *RepairFailure, error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	if pg {
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(7123401)`); err != nil {
			return nil, nil, err
		}
	}
	var done []int
	var nums []string
	var logs []func()
	for _, r := range reps {
		created, err := repairOne(tx, pg, r)
		if err != nil {
			return nil, &RepairFailure{Schema: r.Schema, Err: err}, nil
		}
		r, created := r, created
		logs = append(logs, func() { logRepaired(r.Schema, created) })
		done = append(done, r.Schema)
		nums = append(nums, strconv.Itoa(r.Schema))
	}
	if _, err := tx.Exec(Rebind(pg, `INSERT INTO meta(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`), metaKey, strings.Join(nums, ",")); err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	for _, l := range logs {
		l()
	}
	return done, nil, nil
}

func repairExists(tx *sql.Tx, pg bool, table, column string) (bool, error) {
	var q string
	var args []any
	switch {
	case column == "" && pg:
		q, args = `SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = $1`, []any{table}
	case column == "":
		q, args = `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, []any{table}
	case pg:
		q, args = `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2`, []any{table, column}
	default:
		q, args = `SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, []any{table, column}
	}
	var c int
	err := tx.QueryRow(q, args...).Scan(&c)
	return c > 0, err
}

// repairOne applies one migration's statements, each only if it still has
// something to do, and returns what it created.
func repairOne(tx *sql.Tx, pg bool, r MigrationRepair) ([]string, error) {
	stmts := strings.Split(Render(pg, r.SQL), ";\n")
	tables, absent := 0, 0
	for _, s := range stmts {
		if m := repairCreateRE.FindStringSubmatch(s); m != nil && strings.EqualFold(m[2], "TABLE") {
			tables++
			ok, err := repairExists(tx, pg, m[4], "")
			if err != nil {
				return nil, err
			}
			if !ok {
				absent++
			}
		}
	}
	whole := tables > 0 && absent == tables
	var created []string
	exec := func(s string) error {
		if _, err := tx.Exec(s); err != nil {
			return fmt.Errorf("migration %d: %w\n%s", r.Schema, err, s)
		}
		return nil
	}
	for _, s := range stmts {
		s = strings.TrimSpace(s)
		switch {
		case s == "":
		case repairCreateRE.MatchString(s):
			m := repairCreateRE.FindStringSubmatch(s)
			if m[3] == "" {
				loc := repairCreateRE.FindStringSubmatchIndex(s)
				s = s[:loc[8]] + "IF NOT EXISTS " + s[loc[8]:]
			}
			if strings.EqualFold(m[2], "TABLE") {
				ok, err := repairExists(tx, pg, m[4], "")
				if err != nil {
					return nil, err
				}
				if !ok {
					created = append(created, "table "+m[4])
				}
			}
			if err := exec(s); err != nil {
				return nil, err
			}
		case repairAlterRE.MatchString(s):
			m := repairAlterRE.FindStringSubmatch(s)
			ok, err := repairExists(tx, pg, m[1], m[2])
			if err != nil {
				return nil, err
			}
			if ok {
				continue
			}
			if err := exec(s); err != nil {
				return nil, err
			}
			created = append(created, "column "+m[1]+"."+m[2])
		case repairDropRE.MatchString(s):
			// Never drop anything on a repair.
		default: // INSERT or UPDATE: a backfill, only if the whole migration was missing
			if !whole {
				continue
			}
			if err := exec(s); err != nil {
				return nil, err
			}
		}
	}
	return created, nil
}
