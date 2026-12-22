package graph_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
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

// Where a gap is set, an edge that goes and comes back within it holds again in the span it had: no row is added, so an edge that
// flaps does not grow the table, and the edge holds.
func TestAnEdgeThatComesBackWithinASetGapIsReopenedAndNoRowIsAdded(t *testing.T) {
	w := newWorld(t, graph.Settings{ReopenGap: graph.Gap(time.Minute)})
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
	late := newWorld(t, graph.Settings{ReopenGap: graph.Gap(0)})
	late.seedDepends()
	late.endDepends()
	late.backAgain()
	if n := len(late.spans(late.a, true)); n != 2 {
		t.Errorf("an edge back after a gap of a nanosecond has %d spans, want 2", n)
	}
	changed := newWorld(t, graph.Settings{ReopenGap: graph.Gap(time.Minute)})
	changed.mustWrite(graph.Batch{Nodes: append(repoNodes("a"), graph.Node{Ref: image("x"), How: graph.Observed}), Edges: []graph.Edge{builds(repo("a"), image("x"), "one")}})
	changed.mustWrite(graph.Batch{Ends: []graph.EdgeEnd{{Kind: "notes.builds", From: repo("a"), To: image("x")}}})
	changed.mustWrite(graph.Batch{Edges: []graph.Edge{builds(repo("a"), image("x"), "two")}})
	if n := len(changed.spans(changed.a, true)); n != 2 {
		t.Errorf("an edge back with other properties has %d spans, want 2", n)
	}
}

// An edge that has had the most spans it may is refused, by name, and nothing of the batch is kept.
func TestAnEdgeAtItsMostSpansIsRefusedAndNothingOfTheBatchIsKept(t *testing.T) {
	w := newWorld(t, graph.Settings{ReopenGap: graph.Gap(0), MaxEdgeSpans: 3})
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

// A gap of none keeps every gap: an edge that comes back at once is a span of its own, however soon. The unset gap is none, so what
// held when, and what followers of the changes are told, is what happened.
func TestAGapOfNoneKeepsEveryGapAndAnUnsetGapIsNone(t *testing.T) {
	none := newWorld(t, graph.Settings{ReopenGap: graph.Gap(0)})
	none.seedDepends()
	none.endDepends()
	none.backAgain()
	none.endDepends()
	none.backAgain()
	if n := len(none.spans(none.a, true)); n != 3 {
		t.Errorf("an edge that went and came back twice with a gap of none has %d spans, want 3", n)
	}
	unset := newWorld(t, graph.Settings{})
	if g := unset.g.Settings().ReopenGap; g == nil || *g != 0 {
		t.Errorf("the unset gap is %v, want none", g)
	}
	unset.seedDepends()
	unset.endDepends()
	between := time.Now()
	unset.backAgain()
	if n := len(unset.spans(unset.a, true)); n != 2 {
		t.Errorf("an edge that came back at once with no gap set has %d spans, want 2", n)
	}
	if got := unset.neighbors(repo("a"), "notes.depends_on", graph.Out, &between, 10); len(got) != 0 {
		t.Errorf("the edge is said to have held while it did not: %v", got)
	}
}

// A gap below zero or above an hour is refused when the graph is made, and the caller's pointer is not kept.
func TestAGapBelowZeroOrPastAnHourIsRefused(t *testing.T) {
	reg := graph.NewRegistry()
	if err := reg.Seal(); err != nil {
		t.Fatal(err)
	}
	for _, d := range []time.Duration{-time.Second, time.Hour + time.Nanosecond} {
		if _, err := graph.New(reg, graph.Settings{ReopenGap: graph.Gap(d)}); !errors.Is(err, graph.ErrNotReady) {
			t.Errorf("a gap of %v: %v", d, err)
		}
	}
	mine := time.Minute
	g, err := graph.New(reg, graph.Settings{ReopenGap: &mine})
	if err != nil {
		t.Fatal(err)
	}
	mine = 0
	if got := *g.Settings().ReopenGap; got != time.Minute {
		t.Errorf("the graph kept the caller's pointer: the gap became %v", got)
	}
}

// A refused edge is counted, logged by Organization, owner and kind of edge (and by no value), and recorded in a transaction of its
// own that stays when the caller's transaction ends with the error.
func TestAnEdgeRefusedForTooManySpansIsCountedLoggedAndRecordedApart(t *testing.T) {
	var logged strings.Builder
	log := slog.New(slog.NewTextHandler(&logged, nil))
	w := newWorld(t, graph.Settings{ReopenGap: graph.Gap(0), MaxEdgeSpans: 2}, func(w *world) graph.Option {
		if err := graph.DeclareKinds(w.door.Registry()); err != nil {
			t.Fatal(err)
		}
		return func(g *graph.Graph) {
			graph.WithLogger(log)(g)
			graph.WithTrail(graph.Trail{Context: t.Context(), Record: memoryRecord(w)})(g)
		}
	})
	w.seedDepends()
	w.endDepends()
	w.backAgain()
	w.endDepends()
	for range 2 { // the relation stays refused: each write of it is refused the same way
		if _, err := w.write(w.a, graph.Batch{Edges: []graph.Edge{dependsEdge("a", "b")}}); !errors.Is(err, graph.ErrTooManySpans) {
			t.Fatalf("a third span of an edge: %v", err)
		}
	}
	if err := w.g.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := w.g.SpansRefused(); n != 2 {
		t.Errorf("the counter says %d refusals, want 2", n)
	}
	for _, want := range []string{"organization=" + w.a.Organization().ID().String(), "owner=notes", "edge_kind=notes.depends_on"} {
		if !strings.Contains(logged.String(), want) {
			t.Errorf("the log lacks %s: %s", want, logged.String())
		}
	}
	var rows int
	for _, r := range w.door.Entries() {
		if r.Kind == graph.KindRefused {
			rows++
		}
	}
	if rows != 2 {
		t.Errorf("the ledger holds %d entries of the refusal, want 2: the caller's unit rolled back and the record is its own (log: %s)", rows, logged.String())
	}
	if n := len(w.spans(w.a, true)); n != 2 {
		t.Errorf("the edge has %d spans after the refusals, want the 2 it had", n)
	}
}

// A refusal whose record cannot be written is logged and does not fail the caller's error; the records waiting at once are bounded, and
// a graph with no trail only counts and logs.
func TestARefusalThatCannotBeRecordedIsLoggedAndOneWithoutATrailOnlyCounts(t *testing.T) {
	var logged strings.Builder
	log := slog.New(slog.NewTextHandler(&logged, nil))
	w := newWorld(t, graph.Settings{ReopenGap: graph.Gap(0), MaxEdgeSpans: 1}, func(w *world) graph.Option {
		return func(g *graph.Graph) {
			graph.WithLogger(log)(g)
			graph.WithTrail(graph.Trail{Context: t.Context(), Record: memoryRecord(w)})(g) // the kind is not declared: the record fails
		}
	})
	w.seedDepends()
	w.endDepends()
	if _, err := w.write(w.a, graph.Batch{Edges: []graph.Edge{dependsEdge("a", "b")}}); !errors.Is(err, graph.ErrTooManySpans) {
		t.Fatalf("a second span of an edge: %v", err)
	}
	if err := w.g.Drain(t.Context()); err != nil || !strings.Contains(logged.String(), "the record of a refused edge failed") {
		t.Errorf("the failed record: %v, log %s", err, logged.String())
	}
	bare := newWorld(t, graph.Settings{ReopenGap: graph.Gap(0), MaxEdgeSpans: 1})
	bare.seedDepends()
	bare.endDepends()
	if _, err := bare.write(bare.a, graph.Batch{Edges: []graph.Edge{dependsEdge("a", "b")}}); !errors.Is(err, graph.ErrTooManySpans) || bare.g.SpansRefused() != 1 {
		t.Errorf("a graph with no trail: %v, %d counted", err, bare.g.SpansRefused())
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := bare.g.Drain(ctx); err != nil && !errors.Is(err, context.Canceled) {
		t.Errorf("drain: %v", err)
	}
}

// memoryRecord records an entry of an Organization of the world in a transaction of its own, as api.RecordApart does.
func memoryRecord(w *world) graph.RecordFunc {
	return func(ctx context.Context, org uuid.UUID, operation string, e entry.Entry) error {
		ctx = actortest.Job(ctx, operation, uuid.New())
		scope := w.a
		if w.b.Organization().ID() == org {
			scope = w.b
		}
		return w.door.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error { return w.door.Record(ctx, tx, scope, e) })
	}
}
