package engine

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// openDB opens the database and brings it to the schema this build knows (see openDBWith).
func openDB(addr string, wait time.Duration, known int, log *slog.Logger) (*dbx, SchemaInfo, error) {
	return openDBWith(addr, wait, known, log, true)
}

// migrateOrVerify migrates, or, for a server told not to (server.migrate: never), only verifies.
func migrateOrVerify(d *dbx, known int, log *slog.Logger, doMigrate bool) (SchemaInfo, error) {
	if doMigrate {
		return migrate(d, known, log)
	}
	return verifySchema(d, known, log)
}

// verifySchema is what a server told not to migrate does in place of migrate: it reads the schema. It changes no table, takes no lock
// and repairs nothing; the one write left at open is the catalog fingerprint in schema_state (a row of data, see checkCatalog). A database behind this build is refused with the command that brings it up; one newer than this build is
// treated as migrate treats it.
func verifySchema(d *dbx, known int, log *slog.Logger) (SchemaInfo, error) {
	var info SchemaInfo
	have, err := store.TableExists(dbxConn{d}, d.pg, "meta")
	if err != nil {
		return info, err
	}
	if have {
		if info, err = readSchema(d); err != nil {
			return info, err
		}
	}
	info.Code = known
	if info.Database < known {
		return info, fmt.Errorf("this database is at schema %d and this build needs %d; run `launchway migrate` as the table owner", info.Database, known)
	}
	if msg := info.Refusal(); msg != "" {
		return info, errors.New(msg)
	}
	if info.Database > known {
		log.Warn("running against a database written by a newer version of Launchway; every migration since this build's is additive, so it can run, "+
			"but runs that use what it does not know are left to newer servers",
			"database_schema", info.Database, "code_schema", known, "minimum", info.Minimum)
	}
	return info, nil
}
