// Package moduletest loads and starts modules the way the server does, for the tests of modules and of the parts that serve
// them. It is test code: no product imports it.
package moduletest

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
)

// Started is a set of modules that started, with the registry of kinds of job they bound theirs on.
type Started struct {
	*module.Started
	Set  *module.Set
	Jobs *operate.Registry
}

// Start loads the modules and starts them, and fails the test when either is refused.
func Start(t testing.TB, mods ...module.Module) Started {
	t.Helper()
	return StartWith(t, crypttest.New(t), mods...)
}

// StartWith is Start with the key service the modules are given, for a test whose Organizations are provisioned in it.
func StartWith(t testing.TB, keys *crypt.Service, mods ...module.Module) Started {
	t.Helper()
	set, err := module.Load(mods...)
	if err != nil {
		t.Fatal(err)
	}
	reg := operate.NewRegistry()
	deps := Deps()
	deps.Jobs, deps.Crypt = jobs.RegistryOf(reg), keys
	started, err := set.Start(t.Context(), deps)
	if err != nil {
		t.Fatal(err)
	}
	return Started{Started: started, Set: set, Jobs: reg}
}

// Deps is what the server hands the modules it starts, for a test: a registry of kinds of job of its own, a fake clock that
// stands at a fixed time, and a logger that writes nowhere.
func Deps() module.Deps {
	return module.Deps{
		Jobs: jobs.RegistryOf(operate.NewRegistry()), Clock: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}
