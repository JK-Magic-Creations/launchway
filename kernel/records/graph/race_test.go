package graph_test

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// open is a unit of the notes module that is under way in a transaction of its own: each batch sent is written in it in turn, and
// end commits.
type open struct {
	batches chan graph.Batch
	said    chan error
	done    chan error
	close   func()
}

// begin opens a unit of the notes module. Its transaction has begun when begin returns, so its now() is earlier than that of any
// transaction begun after.
func (w *world) begin() *open {
	w.t.Helper()
	o := &open{batches: make(chan graph.Batch), said: make(chan error, 1), done: make(chan error, 1)}
	o.close = sync.OnceFunc(func() { close(o.batches) })
	w.t.Cleanup(o.close) // a test that stops early still ends the unit, so its database can go
	ctx := actortest.User(w.t.Context(), uuid.New(), uuid.New())
	apply := o.apply(w)
	go func() { o.done <- w.units.Do(ctx, w.a, false, apply) }()
	if err := <-o.said; err != nil {
		w.t.Fatal(err)
	}
	return o
}

// apply is the work of the unit: it says it has begun, writes each batch as it comes, and records one entry when all went well.
func (o *open) apply(w *world) func(context.Context, *work.Unit) error {
	return func(ctx context.Context, u *work.Unit) error {
		o.said <- nil
		var failed error
		for b := range o.batches {
			_, err := w.g.UnitsFor("notes", nil, nil).WriteIn(ctx, u, b)
			failed = errors.Join(failed, err)
			o.said <- err
		}
		if failed != nil {
			return failed
		}
		return u.Record(ctx, entry.Entry{Kind: "notes.changed", Target: entry.Ref{Kind: "notes.repository", ID: uuid.New()}, Outcome: entry.Succeeded})
	}
}

// start writes a batch in the unit and does not wait for it: written says how it ended.
func (o *open) start(b graph.Batch) { o.batches <- b }

func (o *open) written() error { return <-o.said }

// end commits the unit (or rolls it back when a write failed) and answers how it ended.
func (o *open) end() error {
	o.close()
	return <-o.done
}

// waiting waits until some session waits for a lock.
func (w *world) waiting() {
	w.t.Helper()
	watch := testlib.Watch(w.t, w.url)
	ctx, cancel := context.WithTimeout(w.t.Context(), 5*time.Second)
	defer cancel()
	for !watch.LockWaiting(w.t.Context()) { // each look is a round trip to the database
		if ctx.Err() != nil {
			w.t.Fatal("no session came to wait for a lock")
		}
		runtime.Gosched()
	}
}

// ordered are two keys of repositories, the first with the smaller node id.
func (w *world) ordered() (string, string) {
	org := w.a.Organization().ID()
	a, b := graph.NodeID(org, "notes.repository", "a"), graph.NodeID(org, "notes.repository", "b")
	if bytes.Compare(a[:], b[:]) < 0 {
		return "a", "b"
	}
	return "b", "a"
}

// Two transactions that record the same new node both succeed: the one that comes second waits for the first and then writes what
// it was given over what it finds, in a span of its own; with the same contents it writes nothing.
func TestTwoTransactionsRecordingTheSameNewNodeBothSucceed(t *testing.T) {
	for _, c := range []struct {
		name, second string
		spans        int
	}{{"the same contents", "one", 1}, {"other contents", "two", 2}} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, graph.Settings{})
			first, second := w.begin(), w.begin()
			first.start(graph.Batch{Nodes: []graph.Node{repoNode("x", "one")}})
			if err := first.written(); err != nil {
				t.Fatal(err)
			}
			second.start(graph.Batch{Nodes: []graph.Node{repoNode("x", c.second)}})
			w.waiting()
			if err := first.end(); err != nil {
				t.Fatalf("the first: %v", err)
			}
			// The second began after the first did, so what it finds is not later than its own now().
			if err := second.written(); err != nil {
				t.Fatalf("the second: %v", err)
			}
			if err := second.end(); err != nil {
				t.Fatalf("the second's commit: %v", err)
			}
			n, err := w.node(repo("x"), nil)
			if err != nil || !bytes.Contains(n.Props, []byte(`"`+c.second+`"`)) {
				t.Fatalf("the node holds %s (%v), want %q", n.Props, err, c.second)
			}
			if got := len(w.spans(w.a, false)); got != c.spans {
				t.Errorf("%d spans, want %d", got, c.spans)
			}
		})
	}
}

// Two units that write the same nodes, one in two batches and one in a batch that names them the other way round, do not wait for
// each other in a circle: a batch is written in the order of the ids.
func TestTwoTransactionsNamingNodesInOppositeOrdersDoNotDeadlock(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	small, large := w.ordered()
	first, second := w.begin(), w.begin()
	first.start(graph.Batch{Nodes: repoNodes(small)})
	if err := first.written(); err != nil {
		t.Fatal(err)
	}
	second.start(graph.Batch{Nodes: repoNodes(large, small)})
	w.waiting()
	first.start(graph.Batch{Nodes: repoNodes(large)})
	if err := first.written(); err != nil {
		t.Fatalf("the first's second batch: %v", err)
	}
	if err := first.end(); err != nil {
		t.Fatal(err)
	}
	if err := second.written(); err != nil {
		t.Fatalf("the second: %v", err)
	}
	if err := second.end(); err != nil {
		t.Fatal(err)
	}
}

// The same holds of edges.
func TestTwoTransactionsNamingEdgesInOppositeOrdersDoNotDeadlock(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	small, large := w.ordered()
	w.mustWrite(graph.Batch{Nodes: repoNodes(small, large, "c")})
	one, two := dependsEdge(small, "c"), dependsEdge(large, "c")
	first, second := w.begin(), w.begin()
	first.start(graph.Batch{Edges: []graph.Edge{one}})
	if err := first.written(); err != nil {
		t.Fatal(err)
	}
	second.start(graph.Batch{Edges: []graph.Edge{two, one}})
	w.waiting()
	first.start(graph.Batch{Edges: []graph.Edge{two}})
	if err := first.written(); err != nil {
		t.Fatalf("the first's second batch: %v", err)
	}
	if err := first.end(); err != nil {
		t.Fatal(err)
	}
	if err := second.written(); err != nil {
		t.Fatalf("the second: %v", err)
	}
	if err := second.end(); err != nil {
		t.Fatal(err)
	}
}

// A transaction that began before another wrote and acts after it is told of a conflict, so that it runs again with a new now():
// it neither breaks a rule of the tables nor leaves spans that overlap.
func TestAWriteByATransactionThatBeganEarlierThanTheLastOneIsAConflict(t *testing.T) {
	node := graph.Batch{Nodes: []graph.Node{repoNode("x", "old")}}
	edge := graph.Batch{Edges: []graph.Edge{dependsEdge("a", "b")}}
	ends := graph.Batch{Ends: []graph.EdgeEnd{{Kind: "notes.depends_on", From: repo("a"), To: repo("b")}}}
	for _, c := range []struct {
		name  string
		later []graph.Batch
		mine  graph.Batch
	}{
		{"a node the later one holds with other contents", []graph.Batch{{Nodes: []graph.Node{repoNode("x", "new")}}}, node},
		{"a node the later one made and removed", []graph.Batch{{Nodes: []graph.Node{repoNode("x", "new")}}, {Removes: []graph.Ref{repo("x")}}}, node},
		{"a removal of a node the later one made", []graph.Batch{{Nodes: []graph.Node{repoNode("x", "new")}}}, graph.Batch{Removes: []graph.Ref{repo("x")}}},
		{"an edge the later one made and ended", []graph.Batch{edge, ends}, edge},
		{"the end of an edge the later one made", []graph.Batch{edge}, ends},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, graph.Settings{})
			w.mustWrite(graph.Batch{Nodes: repoNodes("a", "b")})
			early := w.begin()
			for _, b := range c.later {
				w.mustWrite(b)
			}
			before := len(w.spans(w.a, true)) + len(w.spans(w.a, false))
			early.start(c.mine)
			// What the unit of work answers is what the database's door made of the failure.
			written := early.written()
			err := early.end()
			if written == nil || !tenancy.IsConflicting(err) {
				t.Fatalf("want a conflict, got %v", err)
			}
			if after := len(w.spans(w.a, true)) + len(w.spans(w.a, false)); after != before {
				t.Errorf("%d spans before and %d after a write that was refused", before, after)
			}
		})
	}
}

// A removal and an edge to the node removed are made one after the other: the removal ends the edge, or the edge is refused. No
// edge is left holding to a node that does not.
func TestARemovalAndANewEdgeToTheNodeAreMadeOneAfterTheOther(t *testing.T) {
	edge := graph.Batch{Edges: []graph.Edge{dependsEdge("a", "b")}}
	removal := graph.Batch{Removes: []graph.Ref{repo("b")}}
	for _, edgeFirst := range []bool{true, false} {
		w := newWorld(t, graph.Settings{})
		w.mustWrite(graph.Batch{Nodes: repoNodes("a", "b")})
		one, two := edge, removal
		if !edgeFirst {
			one, two = removal, edge
		}
		first, second := w.begin(), w.begin()
		first.start(one)
		if err := first.written(); err != nil {
			t.Fatal(err)
		}
		second.start(two)
		w.waiting()
		if err := first.end(); err != nil {
			t.Fatal(err)
		}
		err := second.written()
		if end := second.end(); err == nil {
			err = end
		}
		if edgeFirst && err != nil {
			t.Fatalf("the removal after the edge: %v", err)
		}
		if !edgeFirst && !errors.Is(err, graph.ErrNoNode) {
			t.Fatalf("the edge after the removal: %v", err)
		}
		for _, s := range w.spans(w.a, true) {
			if s.holds() {
				t.Errorf("edge first %v: an edge holds to a removed node: %+v", edgeFirst, s)
			}
		}
	}
}

// An edge written to a node that another transaction changes waits for it and is then written: the node never stopped holding.
func TestAnEdgeToANodeThatOnlyChangesIsNotRefused(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.mustWrite(graph.Batch{Nodes: []graph.Node{repoNode("x", "one"), repoNode("y", "one")}})
	first := w.begin()
	first.start(graph.Batch{Nodes: []graph.Node{repoNode("x", "two")}})
	if err := first.written(); err != nil {
		t.Fatal(err)
	}
	second := w.begin()
	second.start(graph.Batch{Edges: []graph.Edge{{Kind: "notes.depends_on", From: repo("y"), To: repo("x"), How: graph.Declared}}})
	w.waiting()
	if err := first.end(); err != nil {
		t.Fatalf("the first: %v", err)
	}
	if err := second.written(); err != nil {
		t.Fatalf("an edge to a node that changed: %v", err)
	}
	if err := second.end(); err != nil {
		t.Fatalf("the second: %v", err)
	}
}

// A removal waits for a node that another transaction changes and then locks the span that holds after it, so that an edge
// written to the node from then on waits for the removal.
func TestARemovalLocksANodeThatChangedWhileItWaited(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.mustWrite(graph.Batch{Nodes: []graph.Node{repoNode("x", "one"), repoNode("y", "one")}})
	change := w.begin()
	change.start(graph.Batch{Nodes: []graph.Node{repoNode("x", "two")}})
	if err := change.written(); err != nil {
		t.Fatal(err)
	}
	org := w.a.Organization().ID()
	locked, release, done := make(chan error, 1), make(chan struct{}), make(chan error, 1)
	free := sync.OnceFunc(func() { close(release) })
	t.Cleanup(free)
	go func() {
		done <- w.door.InOrg(t.Context(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			locked <- graph.LockTheNodes(ctx, tx, org, []uuid.UUID{graph.NodeID(org, "notes.repository", "x")})
			<-release
			return nil
		})
	}()
	w.waiting()
	if err := change.end(); err != nil {
		t.Fatal(err)
	}
	if err := <-locked; err != nil {
		t.Fatal(err)
	}
	edge := w.begin()
	edge.start(graph.Batch{Edges: []graph.Edge{{Kind: "notes.depends_on", From: repo("y"), To: repo("x"), How: graph.Declared}}})
	watch := testlib.Watch(t, w.url)
	for !watch.LockWaiting(t.Context()) {
		select {
		case err := <-edge.said:
			t.Fatalf("the edge did not wait for the node that was locked: %v", err)
		default:
			runtime.Gosched()
		}
	}
	free()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := edge.written(); err != nil {
		t.Fatal(err)
	}
	if err := edge.end(); err != nil {
		t.Fatal(err)
	}
}
