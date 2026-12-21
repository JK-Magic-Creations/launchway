package projects_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// graphOf is a graph with the part's kinds (the edge of a home with its own high cap, or with a cap of two spans, as asked) and the ping module's kind of node, whose edge
// may have two spans at most.
func graphOf(t *testing.T, capped bool) *graph.Graph {
	t.Helper()
	decl := projects.GraphDecl()
	decl.Edges = append([]graph.EdgeKind(nil), decl.Edges...)
	for i := range decl.Edges {
		if capped {
			decl.Edges[i].MaxSpans = 2 // the edge of a home has a high cap of its own; the test lowers it
		}
	}
	reg := graph.NewRegistry()
	for _, err := range []error{
		reg.Declare("projects", graph.ResolveDecl(decl, []string{"ping.thing"})),
		reg.Declare("ping", graph.Decl{Nodes: []graph.NodeKind{{Name: "ping.thing", Explain: "A thing."}}}),
		reg.Seal(),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	g, err := graph.New(reg, graph.Settings{MaxEdgeSpans: 2, ReopenGap: graph.Gap(0)})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// placeWithNode writes the ping module's node of a thing and places the thing, as the module does, in one unit.
func (w *apiWorld) placeWithNode(g *graph.Graph, id, project uuid.UUID) {
	w.t.Helper()
	pings := g.UnitsFor("ping", nil, nil)
	units := worktest.Units{Module: pingModule, Recorder: w.mem, Checker: w.units}
	err := units.Do(actortest.User(w.t.Context(), person, uuid.New()), w.scope, false, func(ctx context.Context, u *work.Unit) error {
		b := graph.Batch{Nodes: []graph.Node{{Ref: graph.Ref{Kind: "ping.thing", Key: id.String()}, How: graph.Observed}}}
		if _, err := pings.WriteIn(ctx, u, b); err != nil {
			return err
		}
		_, err := w.svc.Units().PlaceIn(ctx, u, thing, id, project, projects.VisibilityPrivate)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
}

// A resource a person moves back and forth between two Projects begins a span of its edge each time. The edge of a home
// has a high cap of its own (100,000 spans), so a person is not stopped from putting the resource back; a move that passes the cap
// (here lowered to two) is a conflict that says so in a plain sentence and changes nothing.
func TestAMoveThatWouldPassTheCapOnSpansIsAConflictAndTheHomeEdgeHasAHighCapOfItsOwn(t *testing.T) {
	for _, capped := range []bool{false, true} {
		g := graphOf(t, capped)
		w := newAPIWorld(t, func(c *projects.Config) { c.Graph = g })
		home := projects.DefaultID(w.scope.Organization().ID())
		var folder projects.ProjectJSON
		w.do("POST", base+"/projects", map[string]any{"name": "folder"}).into(t, &folder)
		id := uuid.New()
		w.placeWithNode(g, id, home)
		move := func(from, to uuid.UUID) reply {
			return w.do("POST", base+"/projects/"+from.String()+"/resources/"+id.String()+"/move", map[string]any{"to": to})
		}
		at, other := home, folder.ID
		for i := range 5 {
			r := move(at, other)
			if capped && i == 3 {
				if r.status != 409 || r.code() != "conflict" {
					t.Fatalf("the move past the cap: %d %s", r.status, r.body)
				}
				if !strings.Contains(string(r.body), "moved between these Projects too many times") || strings.Contains(string(r.body), "graph:") {
					t.Errorf("the sentence: %s", r.body)
				}
				break
			}
			if r.status != 200 {
				t.Fatalf("capped %v, move %d: %d %s", capped, i, r.status, r.body)
			}
			at, other = other, at
		}
	}
}
