package engine

// The migration ledger (schema_migrations) and the schema state (schema_state), written by schema 94 and after.
//
// The checksum of a migration is the SHA-256 of the statements as they are run on the database in use: the migration's SQL
// after render (db.go) has filled in the dialect placeholders. It has no clock, no build and no map order in it, so the same
// build gives the same checksum on every start. The two databases render differently and their checksums are not comparable
// with each other; a ledger is only ever compared with the build that reads it, on its own database.
//
// At start, before this build migrates, it compares the checksum stored for every migration it also knows with the checksum of
// that migration in this build. A difference means a shipped migration was edited after it ran: the server refuses to start
// (verifyLedger). A build older than the database is untouched by this: it knows nothing of the ledger, and the compatibility
// rules (SchemaInfo) are what apply to it.

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

// BuildVersion names this build in the ledger. The command sets it from its version; a test build leaves the revision the Go
// toolchain recorded, or "dev".
var BuildVersion = ""

// buildName is what the ledger records as the build that applied a migration.
func buildName() string {
	if BuildVersion != "" {
		return BuildVersion
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 12 {
				return s.Value[:12]
			}
		}
	}
	return "dev"
}

// Ledger origins: a migration applied by a build that wrote its row, or one that had been applied before the ledger existed.
const (
	originApplied    = "applied"
	originBackfilled = "backfilled"
)

// kindStartup is the only kind of migration there is: its statements run where migrations run, before servers serve.
const kindStartup = "startup"

// migrationChecksum is the checksum of migration number (1-based) as it is run on the database in use.
func migrationChecksum(pg bool, number int) string {
	sum := sha256.Sum256([]byte(render(pg, migrations[number-1].sql)))
	return hex.EncodeToString(sum[:])
}

// emptyChecksum is the checksum of a migration with no statements: what a stand-in recorded.
var emptyChecksum = func() string { s := sha256.Sum256(nil); return hex.EncodeToString(s[:]) }()

// LedgerRow is one applied migration.
type LedgerRow struct {
	Number     int    `json:"number"`
	Kind       string `json:"kind"`
	Compat     string `json:"compat"`
	SHA256     string `json:"sql_sha256"`
	Origin     string `json:"origin"`
	Build      string `json:"build"`
	AppliedAt  int64  `json:"applied_at_ms"`
	DurationMs int64  `json:"duration_ms"`
	RepairedAt int64  `json:"repaired_at_ms,omitempty"`
}

// rower is what a database or a transaction offers for reading one row.
type rower interface {
	QueryRow(string, ...any) *rowx
}

// tableExists reports whether the table is in the schema the connection uses.
func tableExists(q rower, pg bool, table string) (bool, error) {
	query := `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`
	if pg {
		query = `SELECT count(*) FROM pg_class c WHERE c.relname = ? AND c.relkind IN ('r', 'p') AND
			c.relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema())`
	}
	var n int
	if err := q.QueryRow(query, table).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// bootstrapMeta makes the meta table of a new database, in the transaction of its first migration and as the role that migrates.
// A server that finds the database whole never runs it, and so never needs the right to create a table to start.
func bootstrapMeta(tx *txx) error {
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
	return err
}

// recordMigration writes the ledger row of a migration this build just applied, and mirrors the version into schema_state.
func recordMigration(tx *txx, number int, took time.Duration, version, minimum int) error {
	now := time.Now().UnixMilli()
	if _, err := tx.Exec(`INSERT INTO schema_migrations(number, kind, compat, sql_sha256, origin, build, applied_at, duration_ms)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		number, kindStartup, migrations[number-1].compat.String(), migrationChecksum(tx.pg, number), originApplied, buildName(),
		now, took.Milliseconds()); err != nil {
		return fmt.Errorf("recording migration %d in the ledger (the ledger and the recorded version disagree): %w", number, err)
	}
	return mirrorSchemaState(tx, version, minimum, now)
}

// mirrorSchemaState writes the version and minimum meta holds into schema_state.
func mirrorSchemaState(tx *txx, version, minimum int, now int64) error {
	_, err := tx.Exec(`INSERT INTO schema_state(id, schema_version, schema_min, updated_at) VALUES(1, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET schema_version = excluded.schema_version, schema_min = excluded.schema_min,
		updated_at = excluded.updated_at`, version, minimum, now)
	return err
}

// backfillLedger writes the rows of migrations 1 to upTo that the database applied before it had a ledger: the checksum of
// what this build would have run, the origin "backfilled". A migration that the stand-in repair rebuilt (meta lists it) gets
// its repair time. Rows that exist are left as they are.
func backfillLedger(tx *txx, upTo int) error {
	repaired := map[int]bool{}
	var listed string
	switch err := tx.QueryRow(`SELECT value FROM meta WHERE key = ?`, schemaRepairedKey).Scan(&listed); {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	}
	for _, f := range strings.Split(listed, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			repaired[n] = true
		}
	}
	now := time.Now().UnixMilli()
	for n := 1; n <= upTo; n++ {
		var at int64
		if repaired[n] {
			at = now
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(number, kind, compat, sql_sha256, origin, build, applied_at, duration_ms, repaired_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, 0, ?) ON CONFLICT(number) DO NOTHING`,
			n, kindStartup, migrations[n-1].compat.String(), migrationChecksum(tx.pg, n), originBackfilled, buildName(), now, at); err != nil {
			return err
		}
	}
	return nil
}

// readLedger reads every row of the ledger in order of number.
func readLedger(d *dbx) ([]LedgerRow, error) {
	rows, err := d.Query(`SELECT number, kind, compat, sql_sha256, origin, build, applied_at, duration_ms, repaired_at
		FROM schema_migrations ORDER BY number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LedgerRow
	for rows.Next() {
		var r LedgerRow
		if err := rows.Scan(&r.Number, &r.Kind, &r.Compat, &r.SHA256, &r.Origin, &r.Build, &r.AppliedAt, &r.DurationMs, &r.RepairedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// LedgerProblem is one thing wrong with the ledger.
type LedgerProblem struct {
	Number int    `json:"number,omitempty"`
	Kind   string `json:"kind"` // edited, class, missing or version
	Detail string `json:"detail"`
}

// ledgerProblems compares the rows with what this build knows (known is its newest schema) and with the version meta records
// (recorded < 0: unknown). Rows for migrations this build does not know are those of a newer build, and a database newer than
// the build is judged by the compatibility rules (SchemaInfo), not by the ledger: neither is looked at.
func ledgerProblems(pg bool, rows []LedgerRow, recorded, known int) []LedgerProblem {
	known = min(known, len(migrations))
	var out []LedgerProblem
	seen := map[int]bool{}
	top := 0
	for _, r := range rows {
		if r.Number > known {
			continue
		}
		seen[r.Number] = true
		top = max(top, r.Number)
		if r.Number < 1 {
			continue
		}
		if want := migrationChecksum(pg, r.Number); r.SHA256 != want {
			out = append(out, LedgerProblem{r.Number, "edited", fmt.Sprintf(
				"migration %d was applied with checksum %s (recorded as %s by build %s on %s) and this build's text of it has checksum %s: the migration was changed after it ran",
				r.Number, short(r.SHA256), r.Origin, r.Build, time.UnixMilli(r.AppliedAt).UTC().Format("2006-01-02"), short(want))})
		} else if want := migrations[r.Number-1].compat.String(); r.Compat != want {
			out = append(out, LedgerProblem{r.Number, "class", fmt.Sprintf(
				"migration %d was applied as %s and this build declares it %s", r.Number, r.Compat, want)})
		}
	}
	for n := 1; n < top; n++ {
		if !seen[n] {
			out = append(out, LedgerProblem{n, "missing", fmt.Sprintf("the ledger has no row for migration %d although it has one for %d", n, top)})
		}
	}
	if recorded >= 0 && recorded <= known && top != recorded {
		out = append(out, LedgerProblem{0, "version", fmt.Sprintf(
			"the ledger's newest migration is %d but the database records schema %d", top, recorded)})
	}
	return out
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	if s == "" {
		return "(none)"
	}
	return s
}

// LedgerError is the refusal to start on a ledger that does not match this build.
type LedgerError struct{ Problems []LedgerProblem }

func (e *LedgerError) Error() string {
	var b strings.Builder
	b.WriteString("the migration ledger does not match this build, so the server will not start: ")
	for i, p := range e.Problems {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(p.Detail)
	}
	b.WriteString(". A migration that has been applied must never be edited: restore its text to what ran, or run the build that applied it. " +
		"To change the schema, add a new migration. If the database was restored or edited by hand, restore it from a backup taken before the change. " +
		"`launchway doctor migrations` prints the ledger and what is wrong with it (docs/development/migrations.md)")
	return b.String()
}

// verifyLedger refuses a ledger that disagrees with this build: a shipped migration whose checksum changed, a class that
// changed, a row missing, or a ledger and a recorded version that disagree. A database without a ledger passes (it is about to
// get one). recorded is the schema version meta holds. It reads the ledger once and runs once per start, with the migration
// lock held.
func verifyLedger(d *dbx, recorded, known int) error {
	ok, err := tableExists(d, d.pg, "schema_migrations")
	if err != nil || !ok {
		return err
	}
	rows, err := readLedger(d)
	if err != nil {
		return err
	}
	if p := ledgerProblems(d.pg, rows, recorded, known); len(p) > 0 {
		return &LedgerError{p}
	}
	return nil
}

// adoptRepaired records, for the stand-in migrations the repair has just rebuilt, that the ledger row written for the empty
// stand-in now describes the real migration: the checksum becomes this build's, and repaired_at says when. It is the only way
// a row's checksum changes. A row whose checksum is neither this build's nor the empty one is left to verifyLedger.
func adoptRepaired(d *dbx, done []int, info SchemaInfo) error {
	if len(done) == 0 {
		return nil
	}
	ok, err := tableExists(d, d.pg, "schema_migrations")
	if err != nil || !ok {
		return err
	}
	// The ledger's own migration was recorded without running and has just been rebuilt: its rows were never written.
	for _, n := range done {
		if n == schemaLedger {
			tx, err := beginMigration(d)
			if err != nil {
				return err
			}
			defer tx.Rollback()
			if err := backfillLedger(tx, min(info.Database, len(migrations))); err != nil {
				return err
			}
			if err := mirrorSchemaState(tx, info.Database, info.Minimum, time.Now().UnixMilli()); err != nil {
				return err
			}
			if err := tx.Commit(); err != nil {
				return err
			}
		}
	}
	now := time.Now().UnixMilli()
	for _, n := range done {
		if n < 1 || n > len(migrations) {
			continue
		}
		if _, err := d.Exec(`UPDATE schema_migrations SET sql_sha256 = ?, repaired_at = ? WHERE number = ? AND sql_sha256 IN (?, ?)`,
			migrationChecksum(d.pg, n), now, n, emptyChecksum, migrationChecksum(d.pg, n)); err != nil {
			return err
		}
	}
	return nil
}
