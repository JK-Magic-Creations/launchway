package main

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// asked keeps the Organizations the job was asked for.
type asked []uuid.UUID

func (a *asked) Subscribe(_ context.Context, _ tenancy.Tx, scope tenancy.Scope, _ string) error {
	*a = append(*a, scope.Organization().ID())
	return nil
}

// A server that has started walks every Organization once, after the settle delay, and asks for the job of each that has Projects
// the graph may not hold; one with no Project costs nothing.
func TestAStartedServerLooksAtEveryOrganizationOnce(t *testing.T) {
	cell, _ := wall.NewCellAt(t)
	clk := clock.NewFake(time.Now())
	mem := recordtest.Memory(entry.WithClock(clk))
	if err := projects.DeclareKinds(mem.Registry()); err != nil {
		t.Fatal(err)
	}
	reg := graph.NewRegistry()
	if err := reg.Declare("projects", graph.ResolveDecl(projects.GraphDecl(), nil)); err != nil {
		t.Fatal(err)
	}
	if err := reg.Seal(); err != nil {
		t.Fatal(err)
	}
	g, err := graph.New(reg, graph.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	// The Projects are made as by a build from before the graph.
	old, err := projects.New(projects.Config{Recorder: mem, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	places, err := projects.New(projects.Config{Recorder: mem, Clock: clk, Graph: g})
	if err != nil {
		t.Fatal(err)
	}
	var subscribed asked
	places.UseQueue(&subscribed)
	quiet, used := wall.NewOrganization(t, cell, "resweep-quiet"), wall.NewOrganization(t, cell, "resweep-used")
	err = mem.InOrg(actortest.User(t.Context(), uuid.New(), uuid.New()), used, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, cerr := old.Create(ctx, tx, used, uuid.Nil, "folder")
		return cerr
	})
	if err != nil {
		t.Fatal(err)
	}
	r := newResweeper(cell, places, clk, time.Minute)
	ctx := t.Context() // a job of the cell carries no actor
	run := func() {
		t.Helper()
		if rerr := r.run(ctx, operate.Lease{}); rerr != nil {
			t.Fatal(rerr)
		}
	}
	run()
	if len(subscribed) != 0 {
		t.Fatalf("before the settle delay: %v", subscribed)
	}
	clk.Advance(time.Hour)
	run()
	run()
	if len(subscribed) != 1 || subscribed[0] != used.Organization().ID() {
		t.Fatalf("the job was asked for %v, want only %s once (not %s)", subscribed, used.Organization().ID(), quiet.Organization().ID())
	}
}
