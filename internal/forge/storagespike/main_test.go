package storagespike

import (
	"github.com/jk-magic-creations/launchway/internal/testdb/enginetest"
	"github.com/jk-magic-creations/launchway/internal/testlib"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	cleanup := testlib.NoPrompt()
	done := enginetest.Use() // migrated databases for the tests (see testdb.UseTemplate)
	HookMain()               // git starts this binary as its hooks and as the receive-pack wrapper
	code := m.Run()
	done()
	cleanup()
	os.Exit(code)
}
