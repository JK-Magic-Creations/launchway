package moduletest_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/examplemodule"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The queue of the helper is one that runs: a job enqueued on it is handed to the function registered for its kind, with what was
// enqueued, in the Organization it was enqueued for.
func TestTheHelpersQueueRunsAJobThatWasEnqueued(t *testing.T) {
	const kind = "example.ping"
	keys := crypttest.New(t)
	clk := clock.NewFake(time.Now())
	rec := recordtest.Memory()
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{keys.Participant()}})
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)

	type ran struct {
		org     uuid.UUID
		payload string
	}
	done := make(chan ran, 1)
	reg := moduletest.NewRegistry()
	if err := jobs.RegistryOf(reg).Register(examplemodule.Module{}.Manifest().Name, kind, func(_ context.Context, u *work.Unit, raw []byte) error {
		var said string
		if err := json.Unmarshal(raw, &said); err != nil {
			return err
		}
		done <- ran{u.Organization(), said}
		return nil
	}, jobs.KindOptions{}); err != nil {
		t.Fatal(err)
	}
	queue, start := moduletest.Queue(t, moduletest.QueueParts{Cell: cell, Registry: reg, Clock: clk, Crypt: keys, Recorder: rec, Units: wall.Checker(t, cell)})
	if err := tenancy.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := queue.Enqueue(ctx, tx, scope, kind, "hello")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	start()

	stuck, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	select {
	case got := <-done:
		if got.payload != "hello" || got.org != scope.Organization().ID() {
			t.Errorf("the job ran with %q for %s", got.payload, got.org)
		}
	case <-stuck.Done():
		t.Fatal("the job never ran")
	}
}

// A test that starts its modules itself is given the same two registers the server keeps what they declare in.
func TestRegisterGivesTheDepsTheGraphAndTheProjects(t *testing.T) {
	set, err := module.Load(examplemodule.Module{})
	if err != nil {
		t.Fatal(err)
	}
	deps := moduletest.Deps()
	if err := moduletest.Register(set, &deps); err != nil {
		t.Fatal(err)
	}
	if deps.Graph == nil || deps.Projects == nil {
		t.Errorf("the deps have the graph %v and the Projects %v", deps.Graph != nil, deps.Projects != nil)
	}
	if software, err := moduletest.GraphFor(set); err != nil || software == nil {
		t.Errorf("the graph of the set: %v, %v", software != nil, err)
	}
}
