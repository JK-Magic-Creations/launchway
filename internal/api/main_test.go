package api

import (
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/gitexec"
	"github.com/jk-magic-creations/launchway/internal/testdb"
	"github.com/jk-magic-creations/launchway/internal/testlib"
)

// Tests get databases that are already migrated (see testdb.UseTemplate).
func TestMain(m *testing.M) {
	cleanup := testlib.NoPrompt()
	done := testdb.UseTemplate(func(path string) error { return engine.Migrate(path, slog.New(slog.NewTextHandler(io.Discard, nil))) })
	gitexec.Reexec() // git's hooks of a hosted repository are symlinks to this binary
	quiet := func() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
	walled := testdb.UseWall(func(addr string) error { return engine.BuildWallKeys(addr, quiet()) }, func(addr string) error { return engine.BuildWall(addr, quiet()) })
	code := m.Run()
	walled()
	done()
	cleanup()
	os.Exit(code)
}
