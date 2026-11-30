package archive_test

import (
	"os"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testdb/enginedb"
)

// Tests get databases that are already migrated (see testdb.UseTemplate).
func TestMain(m *testing.M) {
	done := enginedb.Use()
	code := m.Run()
	done()
	os.Exit(code)
}
