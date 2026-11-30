package engine

import (
	"context"
	"fmt"
)

// SchemaInfo compares the schema this build knows with the database's.
type SchemaInfo struct {
	Code     int `json:"code"`     // the newest schema this build knows
	Database int `json:"database"` // the schema the database is at
	// Minimum is the oldest code schema that may run against the database:
	// its newest breaking migration.
	Minimum int `json:"minimum"`
	// Catalog is the state of the comparison of the live catalog with the expected one at start (catalog.go): ok, drift,
	// skipped or unknown, and nothing else. The health answers are public; the objects, the counts and the fingerprint are
	// for `launchway doctor migrations`, which reads the database itself. Absent when no comparison was made.
	Catalog string `json:"catalog,omitempty"`
}

// Compatible reports whether this build may run against the database.
func (s SchemaInfo) Compatible() bool { return s.Code >= s.Minimum }

// Refusal explains why a build may not run against the database, or is ""
// if it may.
func (s SchemaInfo) Refusal() string {
	if s.Compatible() {
		return ""
	}
	return fmt.Sprintf("the database is at schema %d, which needs a Launchway build that knows schema %d or newer; "+
		"this build knows schema %d. Run a newer version", s.Database, s.Minimum, s.Code)
}

// ctxQuerier runs QueryRow with a context.
type ctxQuerier struct {
	d   *dbx
	ctx context.Context
}

func (q ctxQuerier) QueryRow(s string, a ...any) *rowx {
	return &rowx{row: q.d.QueryRowContext(q.ctx, rebind(q.d.pg, s), a...)}
}

// schemaInfo is Engine.Schema: what the database says now, this build's schema, and what the start-up comparison of the
// catalog found.
func (e *Engine) schemaInfo(ctx context.Context) (SchemaInfo, error) {
	info, err := readSchema(ctxQuerier{e.db, ctx})
	info.Code = e.schema
	if e.db.catalog != nil {
		info.Catalog = e.db.catalog.State
	}
	return info, err
}

// CatalogDetails is what the start-up comparison of the catalog found, in full. It is for tests and for code that has checked
// who is asking: never for a public answer.
func (e *Engine) CatalogDetails() *CatalogStatus { return e.db.catalog }
