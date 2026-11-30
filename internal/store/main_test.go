package store_test

import (
	"os"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testdb/enginedb"
)

// Tests get databases that are already migrated (see testdb.UseTemplate). It is the external test package that
// does this: the engine imports the store, so the store's own package cannot import the engine.
func TestMain(m *testing.M) {
	done := enginedb.Use()
	code := m.Run()
	done()
	os.Exit(code)
}
