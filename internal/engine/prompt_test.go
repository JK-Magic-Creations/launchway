package engine

import (
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testdb"
	"github.com/jk-magic-creations/launchway/internal/testlib"
)

// No Git or ssh client a test starts may prompt a person (see testlib.NoPrompt). Tests get databases that are already
// migrated (see testdb.UseTemplate); the tests of the migrations take testdb.Empty.
func TestMain(m *testing.M) {
	cleanup := testlib.NoPrompt()
	done := testdb.UseTemplate(func(path string) error { return Migrate(path, slog.New(slog.NewTextHandler(io.Discard, nil))) })
	quiet := func() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
	walled := testdb.UseWall(func(addr string) error { return BuildWallKeys(addr, quiet()) }, func(addr string) error { return BuildWall(addr, quiet()) })
	code := m.Run()
	walled()
	done()
	cleanup()
	os.Exit(code)
}
