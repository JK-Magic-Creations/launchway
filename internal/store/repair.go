package store

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	repairCreateRE    = regexp.MustCompile(`(?is)^\s*CREATE\s+(UNIQUE\s+)?(TABLE|INDEX)\s+(IF\s+NOT\s+EXISTS\s+)?(\w+)`)
	repairAlterRE     = regexp.MustCompile(`(?is)^\s*ALTER\s+TABLE\s+(\w+)\s+ADD\s+COLUMN\s+(\w+)`)
	repairDropRE      = regexp.MustCompile(`(?is)^\s*DROP\s`)
	repairOnRE        = regexp.MustCompile(`(?is)\bON\s+(\w+)`)
	repairDropIndexRE = regexp.MustCompile(`(?is)^\s*DROP\s+INDEX\s+(IF\s+EXISTS\s+)?(\w+)`)
)

// MigrationRepair is one migration to apply again: its number and its SQL as
// written (with {{BIG}} and the other placeholders still in it).
//
// Tables and Columns (as table.column) are what the schema's markers say the
// migration brought: when none of them is there, the whole migration is
// missing and its backfills run. Skip names tables (and table.column) that a
// later migration retired: they are not made again, nor indexed.
type MigrationRepair struct {
	Schema  int
	SQL     string
	Tables  []string
	Columns []string
	Skip    map[string]bool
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
//   - DROP INDEX runs as DROP INDEX IF EXISTS (an index holds no data);
//     DROP of a table or column is skipped;
//   - statements that write rows (backfills) run only when every marked
//     table and column of the migration was missing, so rows that exist are
//     not written twice.
//
// All of it is one transaction. The caller holds the migration advisory lock
// (on PostgreSQL), so servers starting together take turns; the transaction
// waits at most ten seconds for a table lock. The schemas repaired are
// merged into the list in meta under metaKey, and nothing is written or
// logged when nothing was created. If a statement fails, nothing is changed
// and the failure is returned as the second result (the error is nil: the
// caller decides what to do). logRepaired is called for each schema, with
// what was created.
func RepairMigrations(db *sql.DB, pg bool, reps []MigrationRepair, metaKey string, logRepaired func(schema int, created []string)) ([]int, *RepairFailure, error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	if pg {
		if _, err := tx.Exec(`SET LOCAL lock_timeout = '10s'`); err != nil {
			return nil, nil, err
		}
	}
	var done []int
	var logs []func()
	for _, r := range reps {
		created, err := repairOne(tx, pg, r)
		if err != nil {
			if strings.Contains(err.Error(), "lock timeout") || strings.Contains(err.Error(), "55P03") {
				err = fmt.Errorf("another connection holds a lock on a table this repair changes (waited 10 seconds); "+
					"stop the other servers and start this one again: %w", err)
			}
			return nil, &RepairFailure{Schema: r.Schema, Err: err}, nil
		}
		if len(created) == 0 {
			continue
		}
		r, created := r, created
		logs = append(logs, func() { logRepaired(r.Schema, created) })
		done = append(done, r.Schema)
	}
	if len(done) == 0 {
		return nil, nil, nil
	}
	// Merge with the schemas an earlier repair recorded.
	have := map[int]bool{}
	var stored string
	switch err := tx.QueryRow(Rebind(pg, `SELECT value FROM meta WHERE key = ?`), metaKey).Scan(&stored); {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return nil, nil, err
	}
	for _, f := range strings.Split(stored, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			have[n] = true
		}
	}
	for _, n := range done {
		have[n] = true
	}
	var all []int
	for n := range have {
		all = append(all, n)
	}
	sort.Ints(all)
	var nums []string
	for _, n := range all {
		nums = append(nums, strconv.Itoa(n))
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

func repairIndexExists(tx *sql.Tx, pg bool, name string) (bool, error) {
	q := `SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = ?`
	if pg {
		q = `SELECT count(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = $1`
	}
	var c int
	err := tx.QueryRow(q, name).Scan(&c)
	return c > 0, err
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
	// Is the whole migration missing: none of its marked objects is there?
	marked, present := 0, 0
	for _, name := range append(append([]string{}, r.Tables...), r.Columns...) {
		table, column, _ := strings.Cut(name, ".")
		ok, err := repairExists(tx, pg, table, column)
		if err != nil {
			return nil, err
		}
		marked++
		if ok {
			present++
		}
	}
	whole := marked > 0 && present == 0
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
			if strings.EqualFold(m[2], "TABLE") && r.Skip[m[4]] {
				continue
			}
			if strings.EqualFold(m[2], "INDEX") {
				if on := repairOnRE.FindStringSubmatch(s); on != nil && r.Skip[on[1]] {
					continue
				}
			}
			if m[3] == "" {
				loc := repairCreateRE.FindStringSubmatchIndex(s)
				s = s[:loc[8]] + "IF NOT EXISTS " + s[loc[8]:]
			}
			var ok bool
			var err error
			kind := "table "
			if strings.EqualFold(m[2], "TABLE") {
				ok, err = repairExists(tx, pg, m[4], "")
			} else {
				kind = "index "
				ok, err = repairIndexExists(tx, pg, m[4])
			}
			if err != nil {
				return nil, err
			}
			if !ok {
				created = append(created, kind+m[4])
			}
			if err := exec(s); err != nil {
				return nil, err
			}
		case repairAlterRE.MatchString(s):
			m := repairAlterRE.FindStringSubmatch(s)
			if r.Skip[m[1]] || r.Skip[m[1]+"."+m[2]] {
				continue
			}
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
		case repairDropIndexRE.MatchString(s):
			// An index holds no data: a leftover of the earlier migration goes.
			m := repairDropIndexRE.FindStringSubmatch(s)
			if err := exec("DROP INDEX IF EXISTS " + m[2]); err != nil {
				return nil, err
			}
		case repairDropRE.MatchString(s):
			// Never drop a table or a column on a repair.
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
