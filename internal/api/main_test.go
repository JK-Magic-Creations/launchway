package api

import (
	"github.com/jk-magic-creations/launchway/internal/testlib"
	"os"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/gitexec"
)

func TestMain(m *testing.M) {
	cleanup := testlib.NoPrompt()
	gitexec.Reexec() // git's hooks of a hosted repository are symlinks to this binary
	code := m.Run()
	cleanup()
	os.Exit(code)
}
