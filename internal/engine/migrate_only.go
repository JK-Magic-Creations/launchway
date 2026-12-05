package engine

import (
	"log/slog"
	"time"
)

// Migrate brings the database at addr (a SQLite file or a PostgreSQL URL) to the schema this build knows, and closes it,
// without starting an engine. Test helpers use it to make a database that is already migrated: on SQLite the migrations
// take seconds under the race detector, and they would otherwise be run again by every test.
func Migrate(addr string, log *slog.Logger) error {
	return MigrateAs(addr, false, 0, log)
}

// MigrateAs is what `launchway migrate` runs: the whole migrate phase, as the role the address names, which must own the
// tables. It waits up to wait for a database that does not answer, checks the ledger, applies the migrations, repairs the
// stand-ins an earlier build left empty, and, only when multiBase is true, builds the wall between Organizations (BuildWall).
// With multiBase false it never touches the wall: no table is rebuilt, no policy is made, and the minimum schema is not raised.
func MigrateAs(addr string, multiBase bool, wait time.Duration, log *slog.Logger) error {
	known, err := knownSchema()
	if err != nil {
		return err
	}
	if log == nil {
		log = slog.Default()
	}
	db, _, err := openDB(addr, wait, known, log)
	if err != nil {
		return err
	}
	if err := db.Close(); err != nil {
		return err
	}
	if multiBase {
		return BuildWall(addr, log)
	}
	return nil
}

// migrateRunsOnlineSteps says whether MigrateAs also runs the online steps of the migrations (MigrateAll). It does not yet, which
// is why a test refuses an online step that must run as the owner of the tables (online_guard_test.go): a server serving as a role
// that owns nothing could never finish it.
const migrateRunsOnlineSteps = false
