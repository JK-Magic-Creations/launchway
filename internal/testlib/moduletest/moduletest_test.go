package moduletest_test

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/examplemodule"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
)

// The helper loads and starts the modules as the server does, and hands what a module's start needs.
func TestModulesAreLoadedAndStartedAsTheServerDoes(t *testing.T) {
	started := moduletest.Start(t, examplemodule.Module{})
	if names := started.Set.Names(); len(names) != 1 || names[0] != "example" || started.Jobs == nil || len(started.API()) != 1 {
		t.Errorf("started %v", names)
	}
	if d := moduletest.Deps(); d.Jobs == nil || d.Clock == nil || d.Logger == nil {
		t.Errorf("the deps: %+v", d)
	}
}
