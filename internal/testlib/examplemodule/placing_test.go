package examplemodule_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/examplemodule"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

type viewer struct{}

func (viewer) MayReadGraph(context.Context, tenancy.Scope) error { return nil }

// A module writes the node of its resource and places the resource through the names of the module surface alone (the aliases of
// kernel/module for the graph's values, the register of Projects), and the register and the graph then agree: the resource lives in
// the Project, and the Project holds the node of the module's kind.
func TestAModuleWritesItsNodeAndPlacesItsResourceBySurfaceNamesAlone(t *testing.T) {
	placing := &examplemodule.Placing{}
	set, err := module.Load(examplemodule.Module{Placing: placing})
	if err != nil {
		t.Fatal(err)
	}
	cell, _ := wall.NewCellAt(t)
	clk := clock.NewFake(time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC))
	rec := recordtest.Memory()
	g, err := moduletest.GraphFor(set)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := projects.New(projects.Config{Recorder: rec, Clock: clk, Kinds: set.ResourceKinds(), Graph: g})
	if err != nil {
		t.Fatal(err)
	}
	deps := moduletest.Deps()
	deps.Projects, deps.Graph = svc.Units(), g
	if _, err = set.Start(t.Context(), deps); err != nil {
		t.Fatal(err)
	}
	if err = projects.DeclareKinds(rec.Registry()); err != nil {
		t.Fatal(err)
	}
	if err = set.DeclareKinds(rec.Registry()); err != nil {
		t.Fatal(err)
	}
	scope := wall.NewOrganization(t, cell, "placing")
	units := worktest.Units{Module: example.Name, Recorder: rec, Checker: wall.Checker(t, cell)}
	note := uuid.New()
	var project uuid.UUID
	err = units.Do(actortest.User(t.Context(), person, uuid.New()), scope, false, func(ctx context.Context, u *work.Unit) error {
		project = projects.DefaultID(u.Organization())
		return placing.PlaceNote(ctx, u, project, note, "hello")
	})
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	err = units.Do(actortest.User(t.Context(), person, uuid.New()), scope, true, func(ctx context.Context, u *work.Unit) error {
		r, rerr := svc.Units().ResourceIn(ctx, u, examplemodule.ResourceNote, note)
		if rerr != nil || r.Project != project {
			t.Errorf("the register: %+v, %v", r, rerr)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = rec.InOrg(actortest.Job(t.Context(), "test.read", uuid.New()), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		page, nerr := g.Neighbors(ctx, tx, scope, viewer{}, graph.NeighborQuery{Of: graph.Ref{Kind: "projects.project", Key: project.String()}, Kind: "projects.holds", Direction: graph.Out})
		for _, n := range page.Items {
			kinds = append(kinds, n.Node.Kind+"/"+n.Node.Key)
		}
		return nerr
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := "example.note/" + note.String(); len(kinds) != 1 || kinds[0] != want {
		t.Fatalf("the Project holds %v, want [%s]", kinds, want)
	}
}
