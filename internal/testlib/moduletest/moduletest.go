// Package moduletest loads and starts modules the way the server does, for the tests of modules and of the parts that serve
// them. It is test code: no product imports it.
package moduletest

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/cleanup"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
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
	started, err := try(t.Context(), keys, mods)
	if err != nil {
		t.Fatal(err)
	}
	return started
}

// Try loads the modules and starts them as the server does, with the software graph of their kinds, and returns the error when
// either is refused: for a test of what the kernel refuses.
func Try(ctx context.Context, mods ...module.Module) (Started, error) { return try(ctx, nil, mods) }

func try(ctx context.Context, keys *crypt.Service, mods []module.Module) (Started, error) {
	set, err := module.Load(mods...)
	if err != nil {
		return Started{}, err
	}
	reg := operate.NewRegistry()
	deps := Deps()
	deps.Jobs, deps.Crypt = jobs.RegistryOf(reg), keys
	if err = Register(set, &deps); err != nil {
		return Started{}, err
	}
	started, err := set.Start(ctx, deps)
	if err != nil {
		return Started{}, err
	}
	return Started{Started: started, Set: set, Jobs: reg}, nil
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

// GraphFor makes the software graph of the kinds the set of modules declares, as the server composes it, for a test that starts a
// module itself (a test of a module reaches the kernel's types through the helpers, not the graph's own package).
func GraphFor(set *module.Set) (*graph.Graph, error) { return set.NewGraph(graph.Settings{}) }

// Deps is what the server hands the modules it starts, for a test: a registry of kinds of job of its own, a fake clock that
// stands at a fixed time, and a logger that writes nowhere.
func Deps() module.Deps {
	return module.Deps{
		Jobs: jobs.RegistryOf(operate.NewRegistry()), Clock: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// Register gives deps the two registers the server keeps what modules declare in, built as it builds them: the software graph, and
// the Projects, whose entries go to a recorder in memory. A test that starts its set of modules itself calls it for a set that
// declares kinds of resource.
func Register(set *module.Set, deps *module.Deps) (err error) {
	if deps.Graph, err = set.NewGraph(graph.Settings{}); err != nil {
		return err
	}
	kept := recordtest.Memory(entry.WithClock(deps.Clock))
	if err = projects.DeclareKinds(kept.Registry()); err != nil {
		return err
	}
	places, err := projects.New(projects.Config{Recorder: kept, Clock: deps.Clock, Kinds: set.ResourceKinds(), Hooks: set.ProjectHooks(), Graph: deps.Graph})
	if err != nil {
		return err
	}
	deps.Projects = places.Units()
	return nil
}
