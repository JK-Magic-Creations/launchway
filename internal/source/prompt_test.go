package source

import (
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/testdb"
	"github.com/jk-magic-creations/launchway/internal/testlib"
)

// No Git client a test starts may prompt a person (see testlib.NoPrompt). Tests get databases that are already migrated
// (see testdb.UseTemplate).
func TestMain(m *testing.M) {
	cleanup := testlib.NoPrompt()
	done := testdb.UseTemplate(func(path string) error { return engine.Migrate(path, slog.New(slog.NewTextHandler(io.Discard, nil))) })
	code := m.Run()
	done()
	cleanup()
	os.Exit(code)
}
