package leaky_test

import (
	"io/fs"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/leaky"
)

func TestTheLeakyModuleHandsOverItsMigrations(t *testing.T) {
	files, err := fs.Glob(leaky.Migrations().FS, "migrations/*.sql")
	if err != nil || len(files) != 1 || leaky.Name != "leaky" {
		t.Fatalf("got %v, %v", files, err)
	}
}
