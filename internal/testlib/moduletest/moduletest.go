// Package moduletest loads and starts modules the way the server does, for the tests of modules and of the parts that serve
// them. It is test code: no product imports it.
package moduletest

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/cleanup"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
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

// NewRegistry is a registry of kinds of job, for a test that starts its modules itself.
func NewRegistry() *operate.Registry { return operate.NewRegistry() }

// QueueParts is what a queue that runs jobs is made of in a test.
type QueueParts struct {
	Cell     *wall.Cell
	Registry *operate.Registry
	Clock    *clock.Fake
	Crypt    *crypt.Service
	Recorder entry.Recorder
	Units    *work.Checker
}

// Queue makes a job queue over a test cell, for a test of a module whose jobs must run: what enqueues on it, and how to start
// it. The queue stops when the test ends.
func Queue(t testing.TB, p QueueParts) (*jobs.Queue, func()) {
	t.Helper()
	queue, err := operate.NewQueue(operate.Config{Cell: p.Cell, Registry: p.Registry, Clock: p.Clock, StateClock: p.Clock, Crypt: p.Crypt,
		Recorder: p.Recorder, Units: p.Units, Poll: 5 * time.Millisecond, Tick: 5 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return jobs.QueueOf(queue), func() {
		t.Helper()
		run, err := queue.Start(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			ctx, cancel := cleanup.Context()
			defer cancel()
			if err := run.Stop(ctx); err != nil {
				t.Error(err)
			}
		})
	}
}

// Deps is what the server hands the modules it starts, for a test: a registry of kinds of job of its own, a fake clock that
// stands at a fixed time, and a logger that writes nowhere.
func Deps() module.Deps {
	return module.Deps{
		Jobs: jobs.RegistryOf(operate.NewRegistry()), Clock: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}
