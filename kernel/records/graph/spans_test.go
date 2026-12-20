package graph_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
)

// seedDepends writes the two repositories and the edge between them, ends the edge, and writes it again as the test asks.
func (w *world) seedDepends() {
	w.t.Helper()
	w.mustWrite(graph.Batch{Nodes: repoNodes("a", "b"), Edges: []graph.Edge{dependsEdge("a", "b")}})
}

func (w *world) endDepends() {
	w.t.Helper()
	w.mustWrite(graph.Batch{Ends: []graph.EdgeEnd{{Kind: "notes.depends_on", From: repo("a"), To: repo("b")}}})
}

func (w *world) backAgain() {
	w.t.Helper()
	w.mustWrite(graph.Batch{Edges: []graph.Edge{dependsEdge("a", "b")}})
}

// An edge that goes and comes back within the gap holds again in the span it had: no row is added, so an edge that flaps does not
// grow the table, and the edge holds.
func TestAnEdgeThatComesBackWithinTheGapIsReopenedAndNoRowIsAdded(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.seedDepends()
	for range 5 {
		w.endDepends()
		w.backAgain()
	}
	spans := w.spans(w.a, true)
	if len(spans) != 1 || !spans[0].holds() {
		t.Fatalf("five goings and comings back within the gap left %d spans, first %+v; want one that holds", len(spans), spans)
	}
	if got := w.neighbors(repo("a"), "notes.depends_on", graph.Out, nil, 10); len(got) != 1 {
		t.Fatalf("the edge that came back does not hold: %v", got)
	}
}

// An edge that comes back after the gap, or with other properties, is a new span: history is kept where it says something.
func TestAnEdgeThatComesBackAfterTheGapOrChangedIsANewSpan(t *testing.T) {
	late := newWorld(t, graph.Settings{ReopenGap: time.Nanosecond})
	late.seedDepends()
	late.endDepends()
	late.backAgain()
	if n := len(late.spans(late.a, true)); n != 2 {
		t.Errorf("an edge back after a gap of a nanosecond has %d spans, want 2", n)
	}
	changed := newWorld(t, graph.Settings{})
	changed.mustWrite(graph.Batch{Nodes: append(repoNodes("a"), graph.Node{Ref: image("x"), How: graph.Observed}), Edges: []graph.Edge{builds(repo("a"), image("x"), "one")}})
	changed.mustWrite(graph.Batch{Ends: []graph.EdgeEnd{{Kind: "notes.builds", From: repo("a"), To: image("x")}}})
	changed.mustWrite(graph.Batch{Edges: []graph.Edge{builds(repo("a"), image("x"), "two")}})
	if n := len(changed.spans(changed.a, true)); n != 2 {
		t.Errorf("an edge back with other properties has %d spans, want 2", n)
	}
}

// An edge that has had the most spans it may is refused, by name, and nothing of the batch is kept.
func TestAnEdgeAtItsMostSpansIsRefusedAndNothingOfTheBatchIsKept(t *testing.T) {
	w := newWorld(t, graph.Settings{ReopenGap: time.Nanosecond, MaxEdgeSpans: 3})
	w.seedDepends()
	for range 2 {
		w.endDepends()
		w.backAgain()
	}
	w.endDepends()
	_, err := w.write(w.a, graph.Batch{Nodes: repoNodes("c"), Edges: []graph.Edge{dependsEdge("a", "b")}})
	if !errors.Is(err, graph.ErrTooManySpans) {
		t.Fatalf("a fourth span of an edge: %v", err)
	}
	if _, nerr := w.node(repo("c"), nil); !errors.Is(nerr, graph.ErrNotFound) {
		t.Errorf("the node of the refused batch was kept: %v", nerr)
	}
	if n := len(w.spans(w.a, true)); n != 3 {
		t.Errorf("the edge has %d spans after the refusal, want the 3 it had", n)
	}
}
