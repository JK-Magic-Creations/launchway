package module_test

import (
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
)

// A module cannot take the name of a kernel part that owns kinds of job or of entry: it would enqueue and record as that part.
func TestAModuleCannotTakeTheNameOfAKernelPart(t *testing.T) {
	for _, name := range []string{"access", "orgs", "organization", "projects", "trail", "stations", "api", "blob", "records"} {
		if _, err := module.Load(named(name)); !errors.Is(err, module.ErrManifest) {
			t.Errorf("a module named %q: %v", name, err)
		}
	}
}
