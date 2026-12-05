package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/store/online"
)

// LedgerReport is what `launchway doctor migrations` prints: the ledger, what is wrong with it, and how the catalog compares
// with what this build expects. It is read from the database as it is; nothing is migrated or written.
type LedgerReport struct {
	Database   string          `json:"database"`       // postgresql or sqlite
	Build      string          `json:"build"`          // this build
	Code       int             `json:"code_schema"`    // the newest schema this build knows
	Recorded   int             `json:"recorded"`       // the schema the database records
	Minimum    int             `json:"minimum_schema"` // the oldest build that may run against it
	HasLedger  bool            `json:"has_ledger"`
	Migrations []LedgerRow     `json:"migrations,omitempty"`
	Problems   []LedgerProblem `json:"problems,omitempty"`
	// StoredCatalogSHA256 is the fingerprint a server stored at its last start; CheckedAt when (milliseconds).
	StoredCatalogSHA256 string        `json:"stored_catalog_sha256,omitempty"`
	CheckedAt           int64         `json:"catalog_checked_at_ms,omitempty"`
	Catalog             CatalogStatus `json:"catalog"`
	// Online is where the online part of the migrations stands ("" none, running, attention, complete), and Jobs each step with
	// its cursor, rows, holder and last error (migration_jobs). For the operator: the public readiness answer has the state only.
	Online string      `json:"online,omitempty"`
	Jobs   []OnlineJob `json:"online_jobs,omitempty"`
}

// OnlineJob is one row of migration_jobs, as the report lists it.
type OnlineJob = online.Job

// Healthy reports whether nothing needs attention: no problem with the ledger and no catalog drift.
// A step that failed or waits for a server that can run it needs attention too; steps that are running do not.
func (r LedgerReport) Healthy() bool {
	return len(r.Problems) == 0 && r.Catalog.State != "drift" && r.Online != "attention"
}

// Ledger reads the ledger and the catalog of the database.
func (i *Inspected) Ledger(ctx context.Context) (LedgerReport, error) {
	d := i.d
	known := len(migrations)
	rep := LedgerReport{Database: "sqlite", Build: buildName(), Code: known}
	if d.pg {
		rep.Database = "postgresql"
	}
	if ok, err := store.TableExists(dbxConn{d}, d.pg, "meta"); err != nil || !ok {
		rep.Catalog = CatalogStatus{State: "skipped", Reason: "the database has no schema yet"}
		return rep, err
	}
	info, err := readSchema(d)
	if err != nil {
		return rep, err
	}
	rep.Recorded, rep.Minimum = info.Database, info.Minimum
	ok, err := store.TableExists(dbxConn{d}, d.pg, "schema_migrations")
	if err != nil {
		return rep, err
	}
	if ok {
		rep.HasLedger = true
		if rep.Migrations, err = store.ReadLedger(dbxConn{d}); err != nil {
			return rep, err
		}
		rep.Problems = ledgerProblems(d.pg, rep.Migrations, info.Database, known)
		if sha, at, _, err := store.CatalogFingerprint(dbxConn{d}); err == nil {
			rep.StoredCatalogSHA256, rep.CheckedAt = sha, at
		}
	} else if info.Database >= schemaLedger {
		rep.Problems = append(rep.Problems, LedgerProblem{Kind: "missing", Detail: "the database records a schema that has a ledger, and has none"})
	}
	if info.Database >= schemaJobs {
		if ok, err := store.TableExists(dbxConn{d}, d.pg, "migration_jobs"); err == nil && ok {
			if rep.Jobs, err = (online.Jobs{Q: d.DB, PG: d.pg}).All(ctx); err != nil {
				return rep, err
			}
			open, troubled := 0, 0
			for _, j := range rep.Jobs {
				if j.State != online.StateDone {
					open++
					if j.State == online.StateFailed || j.LastError != "" {
						troubled++
					}
				}
			}
			rep.Online = onlineState(len(rep.Jobs), open, troubled)
		}
	}
	// The catalog is compared without writing the fingerprint: the doctor changes nothing.
	info.Code = known
	rep.Catalog = compareLiveCatalog(d, info)
	return rep, nil
}

// compareLiveCatalog is checkCatalog without the write.
func compareLiveCatalog(d *dbx, info SchemaInfo) CatalogStatus {
	st, err := catalogStatus(d, info)
	if err != nil {
		return CatalogStatus{State: "skipped", Reason: err.Error()}
	}
	return st
}

// CheckedAtTime is when a server last compared the catalog, or the zero time.
func (r LedgerReport) CheckedAtTime() time.Time {
	if r.CheckedAt == 0 {
		return time.Time{}
	}
	return time.UnixMilli(r.CheckedAt)
}

// ErrAlreadyMatches is returned by AcceptMigration for a migration whose stored checksum is this build's already.
var ErrAlreadyMatches = errors.New("the stored checksum already is this build's: there is nothing to accept")

// AcceptMigration re-records the checksum of migration number from this build, by an operator's decision: the row's origin
// becomes "accepted", with who, when, the checksum it had and the reason. It changes the ledger and nothing else, never the
// schema, and it does not run the migration. It works on a database a server refuses to start on, because it does not migrate.
// It returns the row as it was.
func (i *Inspected) AcceptMigration(number int, by, reason string) (LedgerRow, error) {
	d := i.d
	if number < 1 || number > len(migrations) {
		return LedgerRow{}, fmt.Errorf("this build knows migrations 1 to %d, not %d", len(migrations), number)
	}
	if strings.TrimSpace(reason) == "" {
		return LedgerRow{}, errors.New("give the reason the two texts are equivalent (--reason)")
	}
	if strings.TrimSpace(by) == "" {
		return LedgerRow{}, errors.New("say who accepts it (--by)")
	}
	tx, err := beginMigration(d)
	if err != nil {
		return LedgerRow{}, err
	}
	defer tx.Rollback()
	q := txConn{tx}
	if ok, err := store.TableExists(q, d.pg, "schema_migrations"); err != nil || !ok {
		if err == nil {
			err = errors.New("the database has no ledger")
		}
		return LedgerRow{}, err
	}
	was, changed, err := store.AcceptLedgerRow(q, number, migrationChecksum(d.pg, number), by, reason, time.Now().UnixMilli())
	if err != nil {
		return was, err
	}
	if !changed {
		return was, ErrAlreadyMatches
	}
	return was, tx.Commit()
}
