package graph_test

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Rows written by every release carry ids derived the same way: this one is pinned and never changes.
func TestTheFarIDNeverChanges(t *testing.T) {
	want := uuid.MustParse("6b9595ab-c94b-5287-afa5-cbc5e4a7c899")
	if got := graph.FarID("notes.uses", "notes.package"); got != want {
		t.Errorf("FarID = %s, want %s", got, want)
	}
}

// asOlder leaves the edges given with no far ids, as a build that does not know them writes them.
func (w *world) asOlder(ids ...uuid.UUID) {
	w.t.Helper()
	w.setFar(ids, nil)
}

// change runs fn in a transaction of the first Organization that may write.
func (w *world) change(fn func(ctx context.Context, tx tenancy.Tx) error) {
	w.t.Helper()
	if err := w.door.InOrg(w.t.Context(), w.a, tenancy.Options{}, fn); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) setFar(ids, far []uuid.UUID) {
	w.t.Helper()
	w.change(func(ctx context.Context, tx tenancy.Tx) error {
		return graph.SetFarIDs(ctx, tx, w.a.Organization().ID(), ids, far)
	})
}

func (w *world) fillAll() (filled int) {
	w.t.Helper()
	var after graph.FillPosition
	for {
		n := 0
		w.change(func(ctx context.Context, tx tenancy.Tx) (err error) {
			n, after, err = w.g.FillFarIDs(ctx, tx, w.a, after)
			return err
		})
		if n == 0 {
			return filled
		}
		filled += n
	}
}

// filtered pages through the neighbors a module reads, calling between after the first page, and answers the ids of the edges in
// the order given.
func (w *world) filtered(nq graph.NeighborQuery, between func()) (ids []uuid.UUID) {
	w.t.Helper()
	for pages := 0; pages < 100; pages++ {
		var p graph.NeighborPage
		if err := w.speak(w.a, func(ctx context.Context, u *graph.Units, unit *work.Unit) (err error) {
			p, err = u.NeighborsIn(ctx, unit, nq)
			return err
		}); err != nil {
			w.t.Fatal(err)
		}
		for _, n := range p.Items {
			ids = append(ids, n.Edge.ID)
		}
		if p.Next == "" {
			return ids
		}
		if nq.After = p.Next; pages == 0 && between != nil {
			between()
		}
	}
	w.t.Fatal("the pages did not end")
	return nil
}

func (w *world) walked(from graph.Ref, dir graph.Direction) (keys []string) {
	w.t.Helper()
	if err := w.speak(w.a, func(ctx context.Context, u *graph.Units, unit *work.Unit) error {
		got, err := u.WalkIn(ctx, unit, graph.WalkQuery{From: from, Kinds: []string{"notes.depends_on"}, Direction: dir})
		for _, r := range got.Reached {
			keys = append(keys, r.Node.Key)
		}
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	slices.Sort(keys)
	return keys
}

// Servers of the release before write edges with no far ids (in a rollout, and after a rollback). A filtered read of filled and
// unfilled rows gives each edge once, over its cursor, in the order of an unfiltered one, held and ended, in both directions; a
// row filled between two pages is neither left out nor given twice; and the fill leaves none.
func TestAReadJoinsFilledAndUnfilledEdgesWithNoGapAndNoDouble(t *testing.T) {
	w := newWorld(t, graph.Settings{MaxBatch: 40})
	var b graph.Batch
	b.Nodes = append(b.Nodes, repoNode("hub", "main"))
	for _, k := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		b.Nodes = append(b.Nodes, repoNode(k, "main"))
	}
	w.mustWrite(b)
	b = graph.Batch{}
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		b.Edges = append(b.Edges, graph.Edge{Kind: "notes.depends_on", From: repo("hub"), To: repo(n), How: graph.Declared},
			graph.Edge{Kind: "notes.depends_on", From: repo(n), To: repo("hub"), How: graph.Declared})
	}
	w.mustWrite(b)
	w.mustWrite(graph.Batch{Nodes: []graph.Node{repoNode("mark", "main")}})
	mark, err := w.node(repo("mark"), nil)
	if err != nil {
		t.Fatal(err)
	}
	before := mark.Begun
	w.mustWrite(graph.Batch{Ends: []graph.EdgeEnd{
		{Kind: "notes.depends_on", From: repo("hub"), To: repo("b")}, {Kind: "notes.depends_on", From: repo("hub"), To: repo("e")},
		{Kind: "notes.depends_on", From: repo("hub"), To: repo("h")}, {Kind: "notes.depends_on", From: repo("hub"), To: repo("k")},
		{Kind: "notes.depends_on", From: repo("c"), To: repo("hub")},
	}})
	older := func() {
		var odd []uuid.UUID
		for i, s := range w.spans(w.a, true) {
			if i%2 == 0 {
				odd = append(odd, s.id)
			}
		}
		w.asOlder(odd...)
	}
	for _, c := range []struct {
		name string
		nq   graph.NeighborQuery
	}{
		{"out now", graph.NeighborQuery{Of: repo("hub"), Kind: "notes.depends_on", Direction: graph.Out, Limit: 3}},
		{"in now", graph.NeighborQuery{Of: repo("hub"), Kind: "notes.depends_on", Direction: graph.In, Limit: 3}},
		{"out before", graph.NeighborQuery{Of: repo("hub"), Kind: "notes.depends_on", Direction: graph.Out, At: &before, Limit: 3}},
		{"in before", graph.NeighborQuery{Of: repo("hub"), Kind: "notes.depends_on", Direction: graph.In, At: &before, Limit: 3}},
	} {
		w.fillAll()
		want := w.filtered(c.nq, nil)
		if len(want) < 8 {
			t.Fatalf("%s: only %d edges", c.name, len(want))
		}
		older()
		if got := w.filtered(c.nq, nil); !slices.Equal(got, want) {
			t.Errorf("%s, half unfilled: %v, want %v", c.name, got, want)
		}
		older()
		if got := w.filtered(c.nq, func() { w.fillAll() }); !slices.Equal(got, want) {
			t.Errorf("%s, filled between pages: %v, want %v", c.name, got, want)
		}
	}
	walk := w.walked(repo("hub"), graph.Out)
	older()
	if got := w.walked(repo("hub"), graph.Out); !slices.Equal(got, walk) || len(walk) == 0 {
		t.Errorf("a walk over unfilled rows reached %v, want %v", got, walk)
	}
	if n := w.fillAll(); n == 0 {
		t.Error("nothing was filled")
	}
	if n := w.fillAll(); n != 0 {
		t.Errorf("%d rows were left unfilled", n)
	}
}

// An id decides nothing: an edge that carries the id of another kind of edge is not read as one, and an edge into a kind the module
// does not read is not shown whether its row is filled or not.
func TestAFarIDShowsNothingTheKindsDoNot(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	image := graph.Ref{Kind: "notes.image", Key: "sha256:1"}
	w.mustWrite(graph.Batch{
		Nodes: []graph.Node{repoNode("a", "main"), repoNode("b", "main"), {Ref: image, How: graph.Observed}},
		Edges: []graph.Edge{{Kind: "notes.builds", From: repo("a"), To: image, How: graph.Observed}},
	})
	ctx := actortest.Job(t.Context(), "core.sync", uuid.New())
	w.change(func(_ context.Context, tx tenancy.Tx) error {
		env := graph.Node{Ref: graph.Ref{Kind: "core.environment", Key: "prod"}, How: graph.Declared}
		if _, err := w.g.Write(ctx, tx, w.a, "core", graph.Batch{Nodes: []graph.Node{env}}); err != nil {
			return err
		}
		return w.rec.Record(ctx, tx, w.a, entry.Entry{Kind: "core.changed", Target: entry.Ref{Kind: "core.environment", ID: uuid.New()}, Outcome: entry.Succeeded})
	})
	builds := w.spans(w.a, true)[0].id
	w.setFar([]uuid.UUID{builds}, []uuid.UUID{graph.FarID("notes.depends_on", "notes.repository")})
	q := graph.NeighborQuery{Of: repo("a"), Kind: "notes.depends_on", Direction: graph.Out}
	if got := w.filtered(q, nil); len(got) != 0 {
		t.Errorf("an edge of another kind was read through its id: %v", got)
	}
	w.mustWrite(graph.Batch{Edges: []graph.Edge{{Kind: "notes.runs_in", From: image, To: graph.Ref{Kind: "core.environment", Key: "prod"}, How: graph.Observed}}})
	q = graph.NeighborQuery{Of: image, Kind: "notes.runs_in", Direction: graph.Out}
	for _, s := range w.spans(w.a, true) {
		w.asOlder(s.id)
	}
	if got := w.filtered(q, nil); len(got) != 0 {
		t.Errorf("an unfilled edge into a kind the module does not read was shown: %v", got)
	}
}
