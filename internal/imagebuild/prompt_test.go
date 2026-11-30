package imagebuild

import (
	"github.com/jk-magic-creations/launchway/internal/testdb/enginetest"
	"os"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testlib"
)

// No Git or ssh client a test starts may prompt a person (see testlib.NoPrompt).
func TestMain(m *testing.M) {
	cleanup := testlib.NoPrompt()
	done := enginetest.Use() // migrated databases for the tests (see testdb.UseTemplate)
	code := m.Run()
	done()
	cleanup()
	os.Exit(code)
}
