package engine

import "log/slog"

// Migrate brings the database at addr (a SQLite file or a PostgreSQL URL) to the schema this build knows, and closes it,
// without starting an engine. Test helpers use it to make a database that is already migrated: on SQLite the migrations
// take seconds under the race detector, and they would otherwise be run again by every test.
func Migrate(addr string, log *slog.Logger) error {
	known, err := knownSchema()
	if err != nil {
		return err
	}
	if log == nil {
		log = slog.Default()
	}
	db, _, err := openDB(addr, 0, known, log)
	if err != nil {
		return err
	}
	return db.Close()
}
