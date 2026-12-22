package graph_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
)

const lastSpanIndex = "graph_edges_org_id_from_id_to_id_ended_at_idx"

func quoted(ss []string) string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = "'" + s + "'"
	}
	return "ARRAY[" + strings.Join(out, ",") + "]::text[]"
}

func quotedIDs(ids []uuid.UUID) string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return quoted(out)[:len(quoted(out))-len("::text[]")] + "::uuid[]"
}

// The probes that look for the last span of an edge by its two ends (the reopening of an edge that came back, the count of spans,
// and the insert that numbers a new span) read the index built for them, 0085, and not the whole of an edge's spans or a scan of
// the table. The scale test holds the same probes at five million edges; this one runs in every lane.
func TestTheProbesOfTheLastSpanOfAnEdgeReadTheIndexBuiltForThem(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	const edges = 600
	b := graph.Batch{}
	for i := range edges / 3 {
		b.Nodes = append(b.Nodes, repoNode(fmt.Sprintf("p%04d", i), "main"))
	}
	w.mustWrite(b)
	b = graph.Batch{}
	for i := range edges {
		from, to := fmt.Sprintf("p%04d", i%(edges/3)), fmt.Sprintf("p%04d", (i*7+1)%(edges/3))
		b.Edges = append(b.Edges, graph.Edge{Kind: "notes.depends_on", From: repo(from), To: repo(to), How: graph.Declared})
	}
	w.mustWrite(b)
	for _, table := range []string{"kernel.graph_nodes", "kernel.graph_edges"} {
		testlib.Analyze(t, w.url, table)
	}
	org := w.a.Organization().ID()
	var from, to []uuid.UUID
	var kinds, props, hows []string
	for i := range 50 {
		f, tt := fmt.Sprintf("p%04d", i%(edges/3)), fmt.Sprintf("p%04d", (i*7+1)%(edges/3))
		from, to = append(from, graph.NodeID(org, "notes.repository", f)), append(to, graph.NodeID(org, "notes.repository", tt))
		kinds, props, hows = append(kinds, "notes.depends_on"), append(props, "{}"), append(hows, "declared")
	}
	jsons := "ARRAY[" + strings.TrimSuffix(strings.Repeat("'{}',", len(props)), ",") + "]::jsonb[]"
	id := func(s string) string { return "'" + s + "'" }
	cases := []struct {
		name, query string
		args        []string
	}{
		{"reopening", "reopenEdges", []string{id(org.String()) + "::uuid", quotedIDs(from), quoted(kinds), quotedIDs(to), jsons, quoted(hows), "60"}},
		{"the cap", "edgeAtTheCap", []string{quotedIDs(from), quoted(kinds), quotedIDs(to), id(org.String()) + "::uuid", "1000"}},
		{"the insert", "insertEdges", []string{id(org.String()) + "::uuid", "'notes'", "'notes.write'", "'" + uuid.NewString() + "'", quotedIDs(from), quotedIDs(from), quoted(kinds), quotedIDs(to), jsons, quoted(hows), quotedIDs(from), quotedIDs(from)}},
	}
	hold := testlib.GeneratedQuery(t, "kernel/data", "holdToIndexes")
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := testlib.ExplainBound(t, w.url, org.String(), testlib.Custom, hold, "kernel/records/internal/recordsdb", c.query, c.args...)
			if !slices.Contains(plan.Indexes, lastSpanIndex) || len(plan.SeqScans) != 0 {
				t.Fatalf("the plan read %v and scanned %v from start to end, not the index %s", plan.Indexes, plan.SeqScans, lastSpanIndex)
			}
		})
	}
}
