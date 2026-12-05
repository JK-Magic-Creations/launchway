// Package enginetest gives the tests of a package databases that are already migrated: a test binary calls Use from its
// TestMain, and every testdb.New after that returns a SQLite file that holds the schema the engine knows (see
// testdb.UseTemplate for why). It is a package of its own because it needs the engine, which testdb must not import (the
// engine's own tests use testdb); the engine's tests call testdb.UseTemplate with engine.Migrate themselves.
package enginetest

import (
	"io"
	"log/slog"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// Use makes testdb.New return migrated databases, and testdb.NewWalled ones with the wall between Organizations built, until
// the function it returns is called.
func Use() (done func()) {
	quiet := func() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
	migrated := testdb.UseTemplate(func(path string) error { return engine.Migrate(path, quiet()) })
	walled := testdb.UseWall(
		func(addr string) error { return engine.BuildWallKeys(addr, quiet()) },
		func(addr string) error { return engine.BuildWall(addr, quiet()) })
	return func() {
		walled()
		migrated()
	}
}
