package graph_test

import (
	"context"
	"encoding/xml"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/walldb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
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
	owner := testlib.OwnerAccessTo(t.Context(), t, w.url)
	for _, table := range []string{"graph_nodes", "graph_edges"} {
		if got := tableRows(t, owner, org, table); got != "[]" {
			t.Errorf("the deleted Organization still holds rows of %s: %s", table, got)
		}
		if got := tableRows(t, owner, w.b.Organization().ID(), table); got == "[]" {
			t.Errorf("the deletion of one Organization took another's rows of %s", table)
		}
	}
	if n := len(w.spans(w.b, false)) + len(w.spans(w.b, true)); n != kept {
		t.Fatalf("b's graph after a's deletion: %d spans, want %d", n, kept)
	}
}

// tableRows is every row of a table of the kernel's schema that an Organization holds, read as the owner login bound to it, as one
// JSON array: it reads the Organization whether or not it is deleted.
func tableRows(t *testing.T, owner *testlib.OwnerAccess, org uuid.UUID, table string) string {
	t.Helper()
	var doc string
	err := owner.Try(t.Context(), func(ctx context.Context, tx tenancy.Tx) (err error) {
		if err = walldb.New(tx).BindOrganization(ctx, org.String()); err != nil {
			return err
		}
		doc, err = walldb.New(tx).DumpTable(ctx, walldb.DumpTableParams{SchemaName: "kernel", TableName: table})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var row struct {
		Dump string `xml:"dump"`
	}
	if err = xml.Unmarshal([]byte(doc), &row); err != nil {
		t.Fatal(err)
	}
	return row.Dump
}
