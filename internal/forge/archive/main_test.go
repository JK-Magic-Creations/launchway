package archive_test

import (
	"os"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testdb/enginetest"
)

// Tests get databases that are already migrated (see testdb.UseTemplate).
func TestMain(m *testing.M) {
	done := enginetest.Use()
	code := m.Run()
	done()
	os.Exit(code)
}
