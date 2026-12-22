package graph_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The kinds of the tests: a module "notes" that records repositories, images and which repository builds which image, and a
// kernel part "core" whose nodes a notes edge may point at.
func decls() map[string]graph.Decl {
	return map[string]graph.Decl{
		"notes": {
			Nodes: []graph.NodeKind{
				{Name: "notes.repository", Explain: "a repository", Props: []graph.Prop{{Name: "branch", Type: graph.PropString, Max: 40}, {Name: "stars", Type: graph.PropInt}}},
				{Name: "notes.package", Explain: "a package", Evidenced: true, Props: []graph.Prop{{Name: "license", Type: graph.PropString, Max: 40}}},
				{Name: "notes.image", Explain: "an image by digest", Props: []graph.Prop{{Name: "built_at", Type: graph.PropTime}, {Name: "signed", Type: graph.PropBool}}},
			},
			Edges: []graph.EdgeKind{
				{Name: "notes.builds", Explain: "a repository builds an image", From: []string{"notes.repository"}, To: []string{"notes.image"}, Props: []graph.Prop{{Name: "step", Type: graph.PropString}}},
				{Name: "notes.uses", Explain: "a repository uses a package", Evidenced: true, From: []string{"notes.repository"}, To: []string{"notes.package"}},
				{Name: "notes.depends_on", Explain: "a repository depends on another", From: []string{"notes.repository"}, To: []string{"notes.repository"}},
				{Name: "notes.runs_in", Explain: "an image runs in an environment", From: []string{"notes.image"}, To: []string{"core.environment"}},
			},
		},
		"core": {Nodes: []graph.NodeKind{{Name: "core.environment", Explain: "an environment"}}},
	}
}

type world struct {
	t *testing.T
	// door opens transactions bound to an Organization for the reads and the kernel part's writes of the tests: the test double's
	// door, which counts no entry (the real recorder records them).
	door  *recordtest.MemoryRecorder
	cell  *wall.Cell
	url   string
	a, b  tenancy.Scope
	g     *graph.Graph
	rec   *records.Recorder
	units worktest.Units
}

func newWorld(t *testing.T, set graph.Settings, opts ...func(*world) graph.Option) *world {
	t.Helper()
	return newWorldWith(t, set, wall.Pool{}, opts...)
}

// newWorldWith is newWorld on a pool of the size given.
func newWorldWith(t *testing.T, set graph.Settings, pool wall.Pool, opts ...func(*world) graph.Option) *world {
	t.Helper()
	cell, url := wall.NewCellWith(t, pool)
	w := &world{t: t, cell: cell, url: url, a: wall.NewOrganization(t, cell, "org-a"), b: wall.NewOrganization(t, cell, "org-b"), door: recordtest.Memory()}
	reg := graph.NewRegistry()
	for owner, d := range decls() {
		if err := reg.Declare(owner, d); err != nil {
			t.Fatal(err)
		}
	}
	if err := reg.Seal(); err != nil {
		t.Fatal(err)
	}
	var options []graph.Option
	for _, o := range opts {
		options = append(options, o(w))
	}
	g, err := graph.New(reg, set, options...)
	if err != nil {
		t.Fatal(err)
	}
	w.g = g
	kinds := entry.NewRegistry()
	if err = kinds.Declare("notes", entry.Spec{Kind: "notes.changed", Explain: "the notes changed"}); err != nil {
		t.Fatal(err)
	}
	if err = kinds.Declare("core", entry.Spec{Kind: "core.changed", Explain: "the core changed"}); err != nil {
		t.Fatal(err)
	}
	w.rec, err = records.New(t.Context(), kinds, func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
		return w.door.InOrg(ctx, w.a, tenancy.Options{ReadOnly: true}, fn)
	}, entry.WithClock(clock.NewFake(time.Now())))
	if err != nil {
		t.Fatal(err)
	}
	w.units = worktest.Units{Module: "notes", Recorder: w.rec, Checker: wall.Checker(t, cell)}
	return w
}

// write runs one unit of the notes module that writes the batch and records its entry.
func (w *world) write(scope tenancy.Scope, b graph.Batch) (graph.Result, error) {
	return w.writeIn(w.t.Context(), scope, b)
}

// writeIn is write on the context given.
func (w *world) writeIn(ctx context.Context, scope tenancy.Scope, b graph.Batch) (graph.Result, error) {
	var r graph.Result
	err := w.units.Do(ctx, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		if r, err = w.g.UnitsFor("notes", nil, nil).WriteIn(ctx, u, b); err != nil {
			return err
		}
		return u.Record(ctx, entry.Entry{Kind: "notes.changed", Target: entry.Ref{Kind: "notes.repository", ID: uuid.New()}, Outcome: entry.Succeeded})
	})
	return r, err
}

// span is a span of the graph's tables as a test sees it, read through Changes: every span begun since the test began.
type span struct {
	kind, key, how, writer, request string
	id, from, to                    uuid.UUID
	props                           string
	begun                           time.Time
	ended                           *time.Time
}

func (s span) holds() bool { return s.ended == nil }

func (w *world) spans(scope tenancy.Scope, edges bool) []span {
	w.t.Helper()
	var out []span
	cursor := ""
	for {
		var page graph.ChangePage
		err := w.door.InOrg(w.t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
			page, err = w.g.Changes(ctx, tx, scope, anyone{}, graph.ChangeQuery{From: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour), After: cursor, Limit: 1000})
			return err
		})
		if err != nil {
			w.t.Fatal(err)
		}
		for _, c := range page.Items {
			switch {
			case !c.Began:
			case c.Node != nil && !edges:
				n := c.Node
				out = append(out, span{kind: n.Kind, key: n.Key, how: string(n.How), writer: n.Writer, request: n.Request, from: n.ID, to: n.ID, props: string(n.Props), begun: n.Begun, ended: n.Ended})
			case c.Edge != nil && edges:
				e := c.Edge
				out = append(out, span{id: e.ID, kind: e.Kind, how: string(e.How), writer: e.Writer, request: e.Request, from: e.From, to: e.To, props: string(e.Props), begun: e.Begun, ended: e.Ended})
			}
		}
		if cursor = page.Next; cursor == "" {
			return out
		}
	}
}

func repo(key string) graph.Ref  { return graph.Ref{Kind: "notes.repository", Key: key} }
func image(key string) graph.Ref { return graph.Ref{Kind: "notes.image", Key: key} }

func builds(from, to graph.Ref, step string) graph.Edge {
	return graph.Edge{Kind: "notes.builds", From: from, To: to, How: graph.Observed, Props: map[string]any{"step": step}}
}

func twoNodesAndAnEdge(step string) graph.Batch {
	return graph.Batch{
		Nodes: []graph.Node{{Ref: repo("acme/svc"), How: graph.Observed, Props: map[string]any{"branch": "main"}}, {Ref: image("sha256:aa"), How: graph.Observed}},
		Edges: []graph.Edge{builds(repo("acme/svc"), image("sha256:aa"), step)},
	}
}

func count(spans []span, holding bool) (n int) {
	for _, s := range spans {
		if s.holds() == holding {
			n++
		}
	}
	return n
}

// Ported from the original's TestApplyIsIdempotentAndKeepsHistory: the same write twice is one write; a change ends a span and
// begins the next; an end closes, never deletes.
func TestTheSameThingRecordedTwiceIsOneNodeAndAChangeKeepsItsHistory(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	checkRecordedTwice(t, w)
	checkEndedEdge(t, w)
}

// checkRecordedTwice says a repeated write changes nothing, a changed property ends the edge and begins it again, and the history
// keeps both spans.
func checkRecordedTwice(t *testing.T, w *world) {
	t.Helper()
	r, err := w.write(w.a, twoNodesAndAnEdge("build"))
	if err != nil || r.NodesBegun != 2 || r.EdgesBegun != 1 {
		t.Fatalf("first write: %+v, %v", r, err)
	}
	if r, err = w.write(w.a, twoNodesAndAnEdge("build")); err != nil || r.Changed() {
		t.Fatalf("the same write again changed something: %+v, %v", r, err)
	}
	if r, err = w.write(w.a, twoNodesAndAnEdge("release")); err != nil || r.EdgesEnded != 1 || r.EdgesBegun != 1 || r.NodesBegun != 0 {
		t.Fatalf("a changed property: %+v, %v", r, err)
	}
	edges := w.spans(w.a, true)
	if len(edges) != 2 || count(edges, true) != 1 || !strings.Contains(edges[1].props, "release") || edges[0].ended == nil || !edges[0].ended.Equal(edges[1].begun) {
		t.Fatalf("history of the edge: %+v", edges)
	}
}

// checkEndedEdge says an end leaves the ended edge in the history, ending an edge that does not hold changes nothing, and the node
// keeps its writer.
func checkEndedEdge(t *testing.T, w *world) {
	t.Helper()
	r, err := w.write(w.a, graph.Batch{Ends: []graph.EdgeEnd{{Kind: "notes.builds", From: repo("acme/svc"), To: image("sha256:aa")}}})
	if err != nil || r.EdgesEnded != 1 {
		t.Fatalf("end: %+v, %v", r, err)
	}
	if edges := w.spans(w.a, true); len(edges) != 2 || count(edges, true) != 0 {
		t.Fatalf("an ended edge is kept: %+v", edges)
	}
	if r, err = w.write(w.a, graph.Batch{Ends: []graph.EdgeEnd{{Kind: "notes.builds", From: repo("acme/svc"), To: image("sha256:aa")}}}); err != nil || r.Changed() {
		t.Fatalf("ending an edge that does not hold: %+v, %v", r, err)
	}
	nodes := w.spans(w.a, false)
	if len(nodes) != 2 || nodes[0].from != graph.NodeID(w.a.Organization().ID(), "notes.repository", "acme/svc") || nodes[0].writer != "notes" {
		t.Fatalf("nodes: %+v", nodes)
	}
}

// Ported from TestApplyRefusesBadInput, and widened to every rule of the catalog: a refused write leaves nothing.
func TestAWriteThatBreaksTheCatalogIsRefusedAndLeavesNothing(t *testing.T) {
	w := newWorld(t, graph.Settings{MaxBatch: 3, MaxKeyBytes: 16, MaxPropsBytes: 200, MaxStringBytes: 20, MaxEndedByRemove: 5})
	node := func(n graph.Node) graph.Batch { return graph.Batch{Nodes: []graph.Node{n}} }
	ok := graph.Node{Ref: repo("acme/svc"), How: graph.Observed}
	for _, c := range []struct {
		name string
		b    graph.Batch
		want error
	}{
		{"an undeclared kind", node(graph.Node{Ref: graph.Ref{Kind: "notes.nonsense", Key: "x"}, How: graph.Observed}), graph.ErrUndeclared},
		{"another owner's kind", node(graph.Node{Ref: graph.Ref{Kind: "core.environment", Key: "prod"}, How: graph.Observed}), graph.ErrNotYourKind},
		{"another owner's removal", graph.Batch{Removes: []graph.Ref{{Kind: "core.environment", Key: "prod"}}}, graph.ErrNotYourKind},
		{"an empty key", node(graph.Node{Ref: repo(""), How: graph.Observed}), graph.ErrBadWrite},
		{"a key past the setting", node(graph.Node{Ref: repo(strings.Repeat("k", 17)), How: graph.Observed}), graph.ErrBadWrite},
		{"an undeclared property", node(graph.Node{Ref: repo("a"), How: graph.Observed, Props: map[string]any{"color": "red"}}), graph.ErrBadWrite},
		{"a property of the wrong type", node(graph.Node{Ref: repo("a"), How: graph.Observed, Props: map[string]any{"stars": "many"}}), graph.ErrBadWrite},
		{"a string past its kind's most", node(graph.Node{Ref: repo("a"), How: graph.Observed, Props: map[string]any{"branch": strings.Repeat("b", 41)}}), graph.ErrBadWrite},
		{"a string past the setting", graph.Batch{Edges: []graph.Edge{builds(repo("a"), image("b"), strings.Repeat("s", 21))}}, graph.ErrBadWrite},
		{"no how", node(graph.Node{Ref: repo("a")}), graph.ErrBadWrite},
		{"derived by a model", node(graph.Node{Ref: repo("a"), How: graph.AI}), graph.ErrReserved},
		{"an end of the wrong kind", graph.Batch{Edges: []graph.Edge{builds(image("b"), image("c"), "s")}}, graph.ErrBadWrite},
		{"an edge to a node that does not hold", graph.Batch{Nodes: []graph.Node{ok}, Edges: []graph.Edge{builds(repo("acme/svc"), image("nowhere"), "s")}}, graph.ErrNoNode},
		{"one node twice with two contents", graph.Batch{Nodes: []graph.Node{ok, {Ref: repo("acme/svc"), How: graph.Declared}}}, graph.ErrBadWrite},
		{"a batch past the setting", graph.Batch{Nodes: []graph.Node{ok, ok, ok, ok}}, graph.ErrTooLarge},
	} {
		if _, err := w.write(w.a, c.b); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	if n := len(w.spans(w.a, false)) + len(w.spans(w.a, true)); n != 0 {
		t.Fatalf("refused writes left %d rows", n)
	}
	if _, err := w.write(w.a, graph.Batch{Nodes: []graph.Node{ok, ok}}); err != nil {
		t.Fatalf("one node twice with the same contents is one node: %v", err)
	}
}

// The graph's rows are not bookkeeping: a unit that writes them and records no entry does not commit, so a graph change always
// rides on the entry of the action that made it.
func TestAGraphWriteWithNoEntryDoesNotCommit(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	err := w.units.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.g.UnitsFor("notes", nil, nil).WriteIn(ctx, u, twoNodesAndAnEdge("build"))
		return err
	})
	if !errors.Is(err, work.ErrUnrecorded) {
		t.Fatalf("an unrecorded graph write: %v", err)
	}
	if n := len(w.spans(w.a, false)); n != 0 {
		t.Fatalf("the unrecorded write committed %d nodes", n)
	}
}

// Each span carries the call that recorded it, and the entries of the ledger of that call are found by its request and the time of
// its transaction.
func TestEachSpanNamesTheCallWhoseEntriesRecordIt(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	if _, err := w.write(w.a, twoNodesAndAnEdge("build")); err != nil {
		t.Fatal(err)
	}
	e := w.spans(w.a, true)[0]
	if e.how != "observed" || e.writer != "notes" || e.request == "" {
		t.Fatalf("provenance: %+v", e)
	}
	var page records.Page
	err := w.door.InOrg(t.Context(), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		page, err = records.Read(ctx, tx, w.a, records.Query{Request: e.request, From: e.begun.Add(-time.Hour), Until: e.begun.Add(time.Hour)})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, r := range page.Rows {
		if r.TxnAt.Equal(e.begun) {
			kinds = append(kinds, string(r.Kind))
		}
	}
	if !slices.Contains(kinds, "notes.changed") {
		t.Fatalf("the entries of the span's call: %v", kinds)
	}
}

// A span begun and changed or ended in the same transaction was seen by no one: it is changed in place or deleted, so no empty
// span is kept.
func TestASpanBegunAndEndedInOneTransactionLeavesNoHistory(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	err := w.units.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		for _, b := range []graph.Batch{
			twoNodesAndAnEdge("one"), twoNodesAndAnEdge("two"),
			{Nodes: []graph.Node{{Ref: repo("acme/svc"), How: graph.Observed, Props: map[string]any{"branch": "dev"}}}},
			{Ends: []graph.EdgeEnd{{Kind: "notes.builds", From: repo("acme/svc"), To: image("sha256:aa")}}},
			{Removes: []graph.Ref{image("sha256:aa")}},
		} {
			if _, err := w.g.UnitsFor("notes", nil, nil).WriteIn(ctx, u, b); err != nil {
				return err
			}
		}
		return u.Record(ctx, entry.Entry{Kind: "notes.changed", Target: entry.Ref{Kind: "notes.repository", ID: uuid.New()}, Outcome: entry.Succeeded})
	})
	if err != nil {
		t.Fatal(err)
	}
	nodes, edges := w.spans(w.a, false), w.spans(w.a, true)
	if len(edges) != 0 || len(nodes) != 1 || !strings.Contains(nodes[0].props, "dev") || !nodes[0].holds() {
		t.Fatalf("nodes %+v edges %+v", nodes, edges)
	}
}

// Removing a node ends every edge that holds to or from it, of any owner's kind, within the setting; past it nothing is done.
func TestRemovingANodeEndsItsEdgesWithinTheSetting(t *testing.T) {
	set := graph.Defaults()
	set.MaxEndedByRemove = 2
	w := newWorld(t, set)
	b := graph.Batch{Nodes: []graph.Node{{Ref: image("sha256:aa"), How: graph.Observed}}}
	for _, r := range []string{"r1", "r2", "r3"} {
		b.Nodes = append(b.Nodes, graph.Node{Ref: repo(r), How: graph.Observed})
		b.Edges = append(b.Edges, builds(repo(r), image("sha256:aa"), "s"))
	}
	if _, err := w.write(w.a, b); err != nil {
		t.Fatal(err)
	}
	if _, err := w.write(w.a, graph.Batch{Removes: []graph.Ref{image("sha256:aa")}}); !errors.Is(err, graph.ErrTooManyEdges) {
		t.Fatalf("three edges past a setting of two: %v", err)
	}
	if _, err := w.write(w.a, graph.Batch{Ends: []graph.EdgeEnd{{Kind: "notes.builds", From: repo("r1"), To: image("sha256:aa")}}}); err != nil {
		t.Fatal(err)
	}
	r, err := w.write(w.a, graph.Batch{Removes: []graph.Ref{image("sha256:aa")}})
	if err != nil || r.EdgesEnded != 2 || r.NodesEnded != 1 {
		t.Fatalf("removal: %+v, %v", r, err)
	}
	if n := count(w.spans(w.a, true), true); n != 0 {
		t.Fatalf("%d edges still hold to a removed node", n)
	}
	if r, err := w.write(w.a, graph.Batch{Nodes: []graph.Node{{Ref: image("sha256:aa"), How: graph.Observed}}}); err != nil || r.NodesBegun != 1 {
		t.Fatalf("a removed node recorded again begins a new span: %+v, %v", r, err)
	}
	if nodes := w.spans(w.a, false); len(nodes) != 5 || nodes[0].from != nodes[4].from {
		t.Fatalf("the node's two spans: %+v", nodes)
	}
}

func TestAReadOnlyUnitWritesNothing(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	err := w.units.Do(t.Context(), w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, err := w.g.UnitsFor("notes", nil, nil).WriteIn(ctx, u, twoNodesAndAnEdge("x"))
		return err
	})
	if !errors.Is(err, graph.ErrReadOnly) {
		t.Fatalf("read-only: %v", err)
	}
}

// The same key in two Organizations is two nodes, and neither sees the other's rows.
func TestTheGraphOfOneOrganizationIsNotAnothers(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	if _, err := w.write(w.a, twoNodesAndAnEdge("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.write(w.b, twoNodesAndAnEdge("b")); err != nil {
		t.Fatal(err)
	}
	na, nb := w.spans(w.a, false), w.spans(w.b, false)
	if len(na) != 2 || len(nb) != 2 || na[0].from == nb[0].from {
		t.Fatalf("a %+v b %+v", na, nb)
	}
	if e := w.spans(w.b, true); len(e) != 1 || !strings.Contains(e[0].props, `"b"`) {
		t.Fatalf("b's edges: %+v", e)
	}
}

// A kernel part writes through Graph.Write in its own transaction, as the part, with the call of its context; a transaction bound
// to another Organization is refused.
func TestAKernelPartWritesItsOwnKindsInItsTransaction(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	ctx := actortest.Job(t.Context(), "core.sync", uuid.New())
	env := graph.Batch{Nodes: []graph.Node{{Ref: graph.Ref{Kind: "core.environment", Key: "prod"}, How: graph.Declared}}}
	err := w.door.InOrg(ctx, w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if _, err := w.g.Write(ctx, tx, w.b, "core", env); !errors.Is(err, tenancy.ErrWrongOrganization) {
			t.Errorf("another Organization's scope: %v", err)
		}
		if _, err := w.g.Write(ctx, tx, w.a, "notes", env); !errors.Is(err, graph.ErrNotYourKind) {
			t.Errorf("as another writer: %v", err)
		}
		if _, err := w.g.Write(ctx, tx, w.a, "core", env); err != nil {
			return err
		}
		return w.rec.Record(ctx, tx, w.a, entry.Entry{Kind: "core.changed", Target: entry.Ref{Kind: "core.environment", ID: uuid.New()}, Outcome: entry.Succeeded})
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := w.spans(w.a, false); len(n) != 1 || n[0].writer != "core" || n[0].how != "declared" {
		t.Fatalf("%+v", n)
	}
	if _, err := w.g.Write(t.Context(), nil, w.a, "core", env); !errors.Is(err, graph.ErrNoTransaction) {
		t.Fatal("no transaction")
	}
}

func TestTheCatalogRefusesBadDeclarations(t *testing.T) {
	r := graph.NewRegistry()
	for name, d := range map[string]graph.Decl{
		"a kind without its owner":       {Nodes: []graph.NodeKind{{Name: "other.thing"}}},
		"a kind with no name after":      {Nodes: []graph.NodeKind{{Name: "notes."}}},
		"a property twice":               {Nodes: []graph.NodeKind{{Name: "notes.a", Props: []graph.Prop{{Name: "p", Type: graph.PropInt}, {Name: "p", Type: graph.PropInt}}}}},
		"a property with no type":        {Nodes: []graph.NodeKind{{Name: "notes.a", Props: []graph.Prop{{Name: "p"}}}}},
		"a most on a number":             {Nodes: []graph.NodeKind{{Name: "notes.a", Props: []graph.Prop{{Name: "p", Type: graph.PropInt, Max: 3}}}}},
		"an edge with no ends":           {Edges: []graph.EdgeKind{{Name: "notes.e"}}},
		"a kind twice in one decl":       {Nodes: []graph.NodeKind{{Name: "notes.a"}, {Name: "notes.a"}}},
		"a node and an edge of one name": {Nodes: []graph.NodeKind{{Name: "notes.a"}}, Edges: []graph.EdgeKind{{Name: "notes.a", From: []string{"notes.a"}, To: []string{"notes.a"}}}},
	} {
		if err := r.Declare("notes", d); !errors.Is(err, graph.ErrDeclaration) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := r.Declare("Bad", graph.Decl{}); !errors.Is(err, graph.ErrDeclaration) {
		t.Errorf("a bad owner: %v", err)
	}
	if err := r.Declare("notes", graph.Decl{Edges: []graph.EdgeKind{{Name: "notes.e", From: []string{"core.missing"}, To: []string{"core.missing"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := r.Declare("notes", graph.Decl{}); !errors.Is(err, graph.ErrDeclaration) {
		t.Errorf("an owner twice: %v", err)
	}
	if _, err := graph.New(r, graph.Settings{}); !errors.Is(err, graph.ErrNotReady) {
		t.Errorf("an unsealed catalog: %v", err)
	}
	if err := r.Seal(); !errors.Is(err, graph.ErrDeclaration) {
		t.Errorf("an end nobody declares: %v", err)
	}
	ok := graph.NewRegistry()
	if err := ok.Seal(); err != nil {
		t.Fatal(err)
	}
	if err := ok.Declare("late", graph.Decl{}); !errors.Is(err, graph.ErrDeclaration) {
		t.Errorf("a declaration after the seal: %v", err)
	}
	if _, err := graph.New(ok, graph.Settings{MaxBatch: -1}); !errors.Is(err, graph.ErrNotReady) {
		t.Errorf("settings out of bounds: %v", err)
	}
}
