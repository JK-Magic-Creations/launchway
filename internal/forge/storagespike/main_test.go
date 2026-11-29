package storagespike

import (
	"github.com/jk-magic-creations/launchway/internal/testlib"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	cleanup := testlib.NoPrompt()
	HookMain() // git starts this binary as its hooks and as the receive-pack wrapper
	code := m.Run()
	cleanup()
	os.Exit(code)
}
