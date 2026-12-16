package graph_test

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
)

// The graph of an Organization goes with it: the sweep of a deleted Organization finds the graph's tables by their Organization
// column, as it finds every walled table, and says it is done only when no table holds a row of the Organization, the history of
// its graph included. The graph of another Organization is untouched.
func TestTheGraphOfADeletedOrganizationIsErasedWithIt(t *testing.T) {
	w := newWorldWith(t, graph.Settings{}, wall.Pool{Erase: true})
	w.mustWrite(twoNodesAndAnEdge("one"))
	w.mustWrite(twoNodesAndAnEdge("two"))
	w.mustWrite(graph.Batch{Removes: []graph.Ref{image("sha256:aa")}})
	if _, err := w.write(w.b, twoNodesAndAnEdge("b")); err != nil {
		t.Fatal(err)
	}
	spans := len(w.spans(w.a, false)) + len(w.spans(w.a, true))
	kept := len(w.spans(w.b, false)) + len(w.spans(w.b, true))
	if spans != 4 || kept != 3 {
		t.Fatalf("before: %d spans of a, %d of b", spans, kept)
	}
	org := w.a.Organization().ID()
	if _, err := w.cell.BeginDeletion(t.Context(), org); err != nil {
		t.Fatal(err)
	}
	done := false
	for batches := 0; !done; batches++ {
		if batches > 100 {
			t.Fatal("the sweep did not finish")
		}
		var err error
		if done, err = wall.SweepBatches(t.Context(), w.cell, org, 1); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(w.spans(w.b, false)) + len(w.spans(w.b, true)); n != kept {
		t.Fatalf("b's graph after a's deletion: %d spans, want %d", n, kept)
	}
}
