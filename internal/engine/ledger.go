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
	"encoding/hex"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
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
	originAccepted   = "accepted" // an operator re-recorded the checksum: launchway doctor migrations --accept
)

// kindStartup is the kind of every migration that is not online or contract (online_kinds.go): its statements run where migrations
// run, before servers serve.
const kindStartup = "startup"

// migrationChecksum is the checksum of migration number (1-based) as it is run on the database in use.
func migrationChecksum(pg bool, number int) string {
	if m := onlineOf(number); m != nil {
		return onlineChecksum(pg, number, m)
	}
	sum := sha256.Sum256([]byte(render(pg, migrations[number-1].sql)))
	return hex.EncodeToString(sum[:])
}

// emptyChecksum is the checksum of a migration with no statements: what a stand-in recorded.
var emptyChecksum = func() string { s := sha256.Sum256(nil); return hex.EncodeToString(s[:]) }()

// LedgerRow is one applied migration.
type LedgerRow = store.LedgerRow

// recordMigration writes the ledger row of a migration this build just applied, and mirrors the version into schema_state.
func recordMigration(tx *txx, number int, took time.Duration, version, minimum int) error {
	now := time.Now().UnixMilli()
	q := txConn{tx}
	row := LedgerRow{Number: number, Kind: kindOf(number), Compat: migrations[number-1].compat.String(), SHA256: migrationChecksum(tx.pg, number),
		Origin: originApplied, Build: buildName(), AppliedAt: now, DurationMs: took.Milliseconds()}
	if err := store.InsertLedgerRow(q, row, false); err != nil {
		return fmt.Errorf("recording migration %d in the ledger (the ledger and the recorded version disagree): %w", number, err)
	}
	return store.MirrorSchemaState(q, version, minimum, now)
}

// backfillLedger writes the rows of migrations 1 to upTo that the database applied before it had a ledger: the checksum of
// what this build would have run, the origin "backfilled". A migration that the stand-in repair rebuilt (meta lists it) gets
// its repair time. Rows that exist are left as they are.
func backfillLedger(tx *txx, upTo int) error {
	q := txConn{tx}
	listed, err := store.MetaValue(q, schemaRepairedKey)
	if err != nil {
		return err
	}
	repaired := map[int]bool{}
	for _, f := range strings.Split(listed, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			repaired[n] = true
		}
	}
	now := time.Now().UnixMilli()
	for n := 1; n <= upTo; n++ {
		row := LedgerRow{Number: n, Kind: kindOf(n), Compat: migrations[n-1].compat.String(), SHA256: migrationChecksum(tx.pg, n),
			Origin: originBackfilled, Build: buildName(), AppliedAt: now}
		if repaired[n] {
			row.RepairedAt = now
		}
		if err := store.InsertLedgerRow(q, row, true); err != nil {
			return err
		}
	}
	return nil
}

// LedgerProblem is one thing wrong with the ledger.
type LedgerProblem struct {
	Number int    `json:"number,omitempty"`
	Kind   string `json:"kind"` // edited, class, kind, missing or version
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
				"migration %d %s with checksum %s and this build's text of it has checksum %s, so the migration was changed after the database recorded it",
				r.Number, recordedAs(r), r.SHA256, want)})
		} else if want := migrations[r.Number-1].compat.String(); r.Compat != want {
			out = append(out, LedgerProblem{r.Number, "class", fmt.Sprintf(
				"migration %d was applied as %s and this build declares it %s", r.Number, r.Compat, want)})
		} else if want := kindOf(r.Number); r.Kind != want {
			out = append(out, LedgerProblem{r.Number, "kind", fmt.Sprintf(
				"migration %d was applied as a %s migration and this build declares it %s", r.Number, r.Kind, want)})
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

// recordedAs says how a row came to be, in words that do not claim more than the ledger knows: a backfilled row was written
// from the build's own text of a migration that ran before the ledger existed.
func recordedAs(r LedgerRow) string {
	at := time.UnixMilli(r.AppliedAt).UTC().Format("2006-01-02")
	switch r.Origin {
	case originBackfilled:
		return fmt.Sprintf("was recorded by backfill (build %s, %s)", r.Build, at)
	case originAccepted:
		return fmt.Sprintf("was accepted by %s on %s (build %s)", r.AcceptedBy, time.UnixMilli(r.AcceptedAt).UTC().Format("2006-01-02"), r.Build)
	}
	return fmt.Sprintf("was applied by build %s on %s", r.Build, at)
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
		"`launchway doctor migrations` prints the ledger and what is wrong with it. Only if the two texts are known to be equivalent " +
		"(a comment, a change that renders the same), stop the servers and run `launchway doctor migrations --accept N --reason \"...\"` " +
		"with the number of the migration: it records this build's checksum, who accepted it and why (docs/development/migrations.md)")
	return b.String()
}

// verifyLedger refuses a ledger that disagrees with this build: a shipped migration whose checksum changed, a class that
// changed, a row missing, or a ledger and a recorded version that disagree. A database without a ledger passes (it is about to
// get one). It runs once per start, with the migration lock held where there is one.
func verifyLedger(d *dbx, known int, log *slog.Logger) error {
	// The version and the ledger are read in one transaction, so that a server migrating at the same moment (SQLite has no lock
	// to take turns on) cannot be seen half done: the version of one moment against the ledger of the next. PostgreSQL reads one
	// snapshot; SQLite begins as a writer.
	tx, err := beginMigration(d)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if d.pg {
		if _, err := tx.Exec(`SET TRANSACTION ISOLATION LEVEL REPEATABLE READ`); err != nil {
			return err
		}
	}
	q := txConn{tx}
	haveMeta, err := store.TableExists(q, d.pg, "meta")
	if err != nil || !haveMeta {
		return err
	}
	info, err := readSchema(tx)
	if err != nil {
		return err
	}
	ok, err := store.TableExists(q, d.pg, "schema_migrations")
	if err != nil || !ok {
		return err
	}
	rows, err := store.ReadLedger(q)
	if err != nil {
		return err
	}
	if p := ledgerProblems(d.pg, rows, info.Database, known); len(p) > 0 {
		return &LedgerError{p}
	}
	// A checksum an operator accepted is never forgotten: it is said at every start, with who, when and why.
	for _, r := range rows {
		if r.Origin == originAccepted && r.Number <= known {
			log.Warn("a migration's checksum was accepted by an operator, not applied by a build: the ledger holds this build's checksum for it",
				"migration", r.Number, "accepted_by", r.AcceptedBy, "accepted_at", time.UnixMilli(r.AcceptedAt).UTC().Format(time.RFC3339),
				"reason", r.AcceptedReason, "checksum_before", r.AcceptedFrom)
		}
	}
	return nil
}

// auditAcceptedMigrations writes to the audit log one entry for each accepted checksum that has not been written there yet: the
// acceptance was made offline, with no audit log to write to. A row is claimed before its entry is written, so that servers
// starting together write it once; if the entry cannot be written the claim is released and the next start tries again.
func (e *Engine) auditAcceptedMigrations() {
	q := dbxConn{e.db}
	ok, err := store.TableExists(q, e.db.pg, "schema_migrations")
	if err != nil || !ok {
		return
	}
	rows, err := store.ReadLedger(q)
	if err != nil {
		return
	}
	for _, r := range rows {
		if r.Origin != originAccepted || r.AuditedAt != 0 || r.Number > e.schema {
			continue
		}
		if claimed, err := store.ClaimAcceptedAudit(q, r.Number, time.Now().UnixMilli()); err != nil || !claimed {
			continue
		}
		err := e.Audit(AuditEntry{At: r.AcceptedAt, User: r.AcceptedBy, Source: "launchway doctor migrations", Action: "migration.accept",
			Target: fmt.Sprintf("migration/%d", r.Number), Outcome: "ok",
			Detail: fmt.Sprintf("checksum %s accepted as %s: %s", r.AcceptedFrom, r.SHA256, r.AcceptedReason)})
		if err != nil {
			_ = store.ReleaseAcceptedAudit(q, r.Number)
			e.log.Warn("could not write the acceptance of a migration's checksum to the audit log; it will be tried at the next start", "migration", r.Number, "err", err)
		}
	}
}

// adoptRepaired records, for the stand-in migrations the repair has just rebuilt, that the ledger row written for the empty
// stand-in now describes the real migration: the checksum becomes this build's, and repaired_at says when. It is the only way
// a row's checksum changes. A row whose checksum is neither this build's nor the empty one is left to verifyLedger.
func adoptRepaired(d *dbx, done []int, info SchemaInfo) error {
	if len(done) == 0 {
		return nil
	}
	q := dbxConn{d}
	ok, err := store.TableExists(q, d.pg, "schema_migrations")
	if err != nil || !ok {
		return err
	}
	// The ledger's own migration was recorded without running and has just been rebuilt: its rows were never written.
	for _, n := range done {
		if n == schemaLedger {
			if err := rewriteLedgerAfterRepair(d, info); err != nil {
				return err
			}
		}
	}
	now := time.Now().UnixMilli()
	for _, n := range done {
		if n < 1 || n > len(migrations) {
			continue
		}
		sum := migrationChecksum(d.pg, n)
		if err := store.AdoptLedgerRow(q, n, sum, []string{emptyChecksum, sum}, now); err != nil {
			return err
		}
	}
	return nil
}

// rewriteLedgerAfterRepair writes the rows of a ledger whose own migration was a stand-in and has just been rebuilt.
func rewriteLedgerAfterRepair(d *dbx, info SchemaInfo) error {
	tx, err := beginMigration(d)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := backfillLedger(tx, min(info.Database, len(migrations))); err != nil {
		return err
	}
	if err := store.MirrorSchemaState(txConn{tx}, info.Database, info.Minimum, time.Now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}
