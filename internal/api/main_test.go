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
	code := m.Run()
	done()
	cleanup()
	os.Exit(code)
}
