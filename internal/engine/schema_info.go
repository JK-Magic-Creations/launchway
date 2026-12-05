package engine

import (
	"context"
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/store/online"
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
	// Online says where the online part of the migrations stands (online_kinds.go): the schema version above is that of the newest
	// migration whose transaction has committed, and while its online steps are still to run the database is "running" (or
	// "attention", when a step failed or waits for a server that can run it); "complete" once every step of every online migration is
	// done; absent when no online migration has ever been applied. Only the state is public: which steps and why is for
	// `launchway doctor migrations`.
	Online string `json:"online,omitempty"`
}

// onlineState names the state of the jobs for SchemaInfo.Online.
func onlineState(st online.Standing) string {
	switch {
	case st.Total == 0:
		return ""
	case st.Open == 0:
		return "complete"
	case st.Troubled > 0 || st.Stale > 0 || st.Silent:
		// A step failed, is parked or waits with a reason; or one has been open longer than a day; or steps are open past the grace
		// and no server's runner has said it is alive: nothing is running them.
		return "attention"
	}
	return "running"
}

// onlineGrace is how long after a migration is applied its steps may be open with no runner heard from; onlineStale is how long any
// step may be open before the state is attention whatever else is true (tests lower both).
var onlineGrace, onlineStale = int64(3 * 60_000), int64(24 * 3_600_000)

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
	if err == nil && e.schema >= schemaHardening && info.Database >= schemaHardening {
		var st online.Standing
		if st, err = (online.Jobs{Q: e.db.DB, PG: e.db.pg}).Summary(ctx, onlineGrace, onlineStale); err == nil {
			info.Online = onlineState(st)
		}
	}
	return info, err
}

// OnlineDone says whether every online step of migration number is done. It is true for a migration that has none (a startup
// migration, whose whole is its transaction), false for one this build does not know or the database has not applied, and false
// until the last step of an online one has finished. Code that needs what a step does (an index, a key, a filled column) asks this
// first and takes the old path while it is false.
func (e *Engine) OnlineDone(ctx context.Context, number int) (bool, error) {
	if number < 1 || number > e.schema {
		return false, nil
	}
	if onlineOf(number) == nil {
		return true, nil
	}
	return (online.Jobs{Q: e.db.DB, PG: e.db.pg}).MigrationDone(ctx, number)
}

// OnlineJobs lists the jobs of the online migrations, in the order they run.
func (e *Engine) OnlineJobs(ctx context.Context) ([]online.Job, error) {
	return (online.Jobs{Q: e.db.DB, PG: e.db.pg}).All(ctx)
}

// CatalogDetails is what the start-up comparison of the catalog found, in full. It is for tests and for code that has checked
// who is asking: never for a public answer.
func (e *Engine) CatalogDetails() *CatalogStatus { return e.db.catalog }
