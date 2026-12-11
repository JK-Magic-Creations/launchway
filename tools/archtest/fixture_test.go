package archtest

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

const fixtureGoMod = "module example.test/fx\n\ngo 1.27.4\n"

// writeTree writes the files into a new temporary module and returns its directory.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, ok := files["go.mod"]; !ok {
		files["go.mod"] = fixtureGoMod
	}
	return testlib.WriteTree(t, files)
}
