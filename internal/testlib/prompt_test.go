package testlib

import (
	"os"
	"testing"
)

// No Git or ssh client a test starts may prompt a person (see NoPrompt).
func TestMain(m *testing.M) {
	NoPrompt()
	os.Exit(m.Run())
}
