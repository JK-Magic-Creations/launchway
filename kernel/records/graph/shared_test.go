package graph_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

func page(key string) graph.Ref { return graph.Ref{Kind: "docs.page", Key: key} }

func citing(from, to string) graph.Edge {
	return graph.Edge{Kind: "docs.cites", From: page(from), To: repo(to), How: graph.Declared}
}

func folder(key string) graph.Ref { return graph.Ref{Kind: "projects.project", Key: key} }

// kernelWrite is a write of the kernel's projects part, in a unit of the tests.
func (w *doorWorld) kernelWrite(b graph.Batch) {
	w.t.Helper()
	ctx := actortest.Job(w.t.Context(), "projects.sync", uuid.New())
	err := recordtest.Memory().InOrg(ctx, w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.g.Write(ctx, tx, w.a, "projects", b)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
}

// An edge another module drew to a node its owner removed still holds, and a read that reaches the node through it says the node has
// ended: the reader is not left to find out by asking for the node.
func TestAReadThatReachesARemovedNodeThroughAnotherOwnersEdgeSaysSo(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{})
	w.mustWrite("notes", graph.Batch{Nodes: repoNodes("svc")})
	w.mustWrite("docs", graph.Batch{Nodes: []graph.Node{{Ref: page("guide"), How: graph.Declared}}, Edges: []graph.Edge{citing("guide", "svc")}})
	live := w.check("docs", func(ctx context.Context, u *work.Unit, d *graph.Units, fail failer) {
		got, err := d.NeighborsIn(ctx, u, graph.NeighborQuery{Of: page("guide"), Kind: "docs.cites", Direction: graph.Out})
		if err != nil || len(got.Items) != 1 || got.Items[0].NodeEnded {
			fail("the node holds: %+v, %v", got, err)
		}
	})
	w.mustWrite("notes", graph.Batch{Removes: []graph.Ref{repo("svc")}})
	gone := w.check("docs", func(ctx context.Context, u *work.Unit, d *graph.Units, fail failer) {
		got, err := d.NeighborsIn(ctx, u, graph.NeighborQuery{Of: page("guide"), Kind: "docs.cites", Direction: graph.Out})
		if err != nil || len(got.Items) != 1 || !got.Items[0].NodeEnded {
			fail("the node ended and the read does not say so: %+v, %v", got, err)
		}
		walk, err := d.WalkIn(ctx, u, graph.WalkQuery{From: page("guide"), Kinds: []string{"docs.cites", "notes.depends_on"}, Direction: graph.Out})
		if err != nil || len(walk.Reached) != 1 || !walk.Reached[0].NodeEnded {
			fail("the walk reached an ended node and does not say so: %+v, %v", walk, err)
		}
	})
	report(t, append(live, gone...))
}

// When a node ended and its owner makes it again, it is a new node: the edges other owners drew to the one that was are ended, and do
// not attach to the new one.
func TestANodeMadeAgainDoesNotTakeBackTheEdgesDrawnToTheOneThatEnded(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{})
	w.mustWrite("notes", graph.Batch{Nodes: repoNodes("svc")})
	w.mustWrite("docs", graph.Batch{Nodes: []graph.Node{{Ref: page("guide"), How: graph.Declared}}, Edges: []graph.Edge{citing("guide", "svc")}})
	w.mustWrite("notes", graph.Batch{Removes: []graph.Ref{repo("svc")}})
	w.mustWrite("notes", graph.Batch{Nodes: repoNodes("svc")})
	report(t, w.check("docs", func(ctx context.Context, u *work.Unit, d *graph.Units, fail failer) {
		out, err := d.NeighborsIn(ctx, u, graph.NeighborQuery{Of: page("guide"), Kind: "docs.cites", Direction: graph.Out})
		if err != nil || len(out.Items) != 0 {
			fail("the page still cites the repository that was made again: %+v, %v", out, err)
		}
		in, err := d.NeighborsIn(ctx, u, graph.NeighborQuery{Of: repo("svc"), Kind: "docs.cites", Direction: graph.In})
		if err != nil || len(in.Items) != 0 {
			fail("the new repository is cited by the old edge: %+v, %v", in, err)
		}
	}))
}

// A module reads a shared kind of the kernel only when its manifest says so, and sees only the properties the kernel shares of it.
func TestASharedKindIsReadByTheModuleThatAsksForItAndNoOther(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{})
	w.kernelWrite(graph.Batch{Nodes: []graph.Node{{Ref: folder("p1"), Props: map[string]any{"name": "alpha", "path": "alpha", "archived": true}, How: graph.Observed}}})
	asks := w.check("docs", func(ctx context.Context, u *work.Unit, d *graph.Units, fail failer) {
		n, err := d.NodeIn(ctx, u, folder("p1"), nil)
		if err != nil || !strings.Contains(string(n.Props), `"alpha"`) || strings.Contains(string(n.Props), "archived") {
			fail("docs reads the shared properties of a Project and not the others: %+v, %v", n, err)
		}
	})
	declines := w.check("notes", func(ctx context.Context, u *work.Unit, d *graph.Units, fail failer) {
		if _, err := d.NodeIn(ctx, u, folder("p1"), nil); !errors.Is(err, graph.ErrNotReadable) {
			fail("notes, which did not ask, reads a Project: %v", err)
		}
	})
	report(t, append(asks, declines...))
}

// A page of the edges a module may read is as full as those edges allow: the edges it may not read are left out before the page is
// taken, so the size of a page, and whether another follows, say nothing of them.
func TestAPageOfNeighborsDoesNotHintAtTheEdgesTheModuleMayNotRead(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{})
	w.mustWrite("ship", graph.Batch{Nodes: []graph.Node{{Ref: graph.Ref{Kind: "ship.release", Key: "v1"}, How: graph.Declared}}})
	w.mustWrite("notes", graph.Batch{Nodes: repoNodes("svc", "lib"), Edges: []graph.Edge{
		{Kind: "notes.relates", From: repo("svc"), To: repo("lib"), How: graph.Observed},
		{Kind: "notes.relates", From: repo("svc"), To: graph.Ref{Kind: "ship.release", Key: "v1"}, How: graph.Observed},
	}})
	report(t, w.check("docs", func(ctx context.Context, u *work.Unit, d *graph.Units, fail failer) {
		got, err := d.NeighborsIn(ctx, u, graph.NeighborQuery{Of: repo("svc"), Kind: "notes.relates", Direction: graph.Out, Limit: 1})
		if err != nil || len(got.Items) != 1 || got.Items[0].Node != repo("lib") || got.Next != "" {
			fail("docs reads the edge to the repository and is not told of the one to the release: %+v, %v", got, err)
		}
	}))
	report(t, w.check("notes", func(ctx context.Context, u *work.Unit, d *graph.Units, fail failer) {
		got, err := d.NeighborsIn(ctx, u, graph.NeighborQuery{Of: repo("svc"), Kind: "notes.relates", Direction: graph.Out, Limit: 10})
		if err != nil || len(got.Items) != 2 {
			fail("notes needs ship and reads both: %+v, %v", got, err)
		}
	}))
}

// anyReader lets a kernel part read the graph.
type anyReader struct{}

func (anyReader) MayReadGraph(context.Context, tenancy.Scope) error { return nil }

// A kernel part reads the live properties of a batch of nodes in one read: the ones that hold now come back, the ones that do not are
// left out, and more nodes than a page is refused rather than cut.
func TestAKernelPartReadsABatchOfNodesInOneRead(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{})
	w.kernelWrite(graph.Batch{Nodes: []graph.Node{{Ref: folder("a"), How: graph.Declared}, {Ref: folder("b"), How: graph.Declared}}})
	ctx := actortest.Job(t.Context(), "projects.read", uuid.New())
	err := recordtest.Memory().InOrg(ctx, w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		got, err := w.g.NodesNow(ctx, tx, w.a, anyReader{}, []graph.Ref{folder("a"), folder("b"), folder("missing")})
		if err != nil || len(got) != 2 {
			t.Errorf("the nodes that hold: %v, %v", got, err)
		}
		many := make([]graph.Ref, w.g.Settings().MaxPage+1)
		for i := range many {
			many[i] = folder("a")
		}
		if _, err = w.g.NodesNow(ctx, tx, w.a, anyReader{}, many); err == nil {
			t.Error("more nodes than a page were read")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
