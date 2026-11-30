package engine

import (
	"context"
	"time"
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
}

// Healthy reports whether nothing needs attention: no problem with the ledger and no catalog drift.
func (r LedgerReport) Healthy() bool { return len(r.Problems) == 0 && r.Catalog.State != "drift" }

// Ledger reads the ledger and the catalog of the database.
func (i *Inspected) Ledger(ctx context.Context) (LedgerReport, error) {
	d := i.d
	known := len(migrations)
	rep := LedgerReport{Database: "sqlite", Build: buildName(), Code: known}
	if d.pg {
		rep.Database = "postgresql"
	}
	if ok, err := tableExists(d, d.pg, "meta"); err != nil || !ok {
		rep.Catalog = CatalogStatus{State: "skipped", Reason: "the database has no schema yet"}
		return rep, err
	}
	info, err := readSchema(d)
	if err != nil {
		return rep, err
	}
	rep.Recorded, rep.Minimum = info.Database, info.Minimum
	ok, err := tableExists(d, d.pg, "schema_migrations")
	if err != nil {
		return rep, err
	}
	if ok {
		rep.HasLedger = true
		if rep.Migrations, err = readLedger(d); err != nil {
			return rep, err
		}
		rep.Problems = ledgerProblems(d.pg, rep.Migrations, info.Database, known)
		var at int64
		if err := d.QueryRow(`SELECT catalog_sha256, catalog_checked_at FROM schema_state WHERE id = 1`).Scan(&rep.StoredCatalogSHA256, &at); err == nil {
			rep.CheckedAt = at
		}
	} else if info.Database >= schemaLedger {
		rep.Problems = append(rep.Problems, LedgerProblem{Kind: "missing", Detail: "the database records a schema that has a ledger, and has none"})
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
