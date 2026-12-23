package graph_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
)

// The write path does not hold a transaction to indexes, and the first large write of an Organization runs before the planner knows
// anything of the tables. Every statement of the write path finds its spans by a key even so: walking the holding spans of the
// Organization for each thing made a first run of 100,000 things take five times as long, and a drop of half of them 207 s.
func TestTheWriteStatementsWalkTheKeysWithNoStatistics(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	var b graph.Batch
	ns := names("n", 1000)
	for _, n := range ns {
		b.Nodes = append(b.Nodes, repoNode(n, "main"))
	}
	w.mustWrite(b)
	b = graph.Batch{}
	for i, n := range ns {
		b.Edges = append(b.Edges, graph.Edge{Kind: "notes.depends_on", From: repo(n), To: repo(ns[(i+1)%len(ns)]), How: graph.Observed})
	}
	w.mustWrite(b)
	org := w.a.Organization().ID()
	var ids, tos, edges []uuid.UUID
	var props, hows, kinds []string
	for i, n := range ns[:200] {
		ids = append(ids, graph.NodeID(org, "notes.repository", n))
		tos = append(tos, graph.NodeID(org, "notes.repository", ns[i+1]))
		props, hows, kinds = append(props, `{"branch":"other"}`), append(hows, "observed"), append(kinds, "notes.depends_on")
	}
	for _, s := range w.spans(w.a, true)[:200] {
		edges = append(edges, s.id)
	}
	jsons := strings.Replace(texts(props...), "::text[]", "::jsonb[]", 1)
	batch := []string{uids(ids...), texts(kinds...), uids(tos...)}
	for query, args := range map[string][]string{
		"missingNodes":         {uids(ids...), uid(org)},
		"lockNodes":            {uids(ids...), uid(org)},
		"nodesNotAsGiven":      {uids(ids...), jsons, texts(hows...), uid(org)},
		"edgesNotAsGiven":      append(append([]string{}, batch...), jsons, texts(hows...), uid(org)),
		"changeNodesBegunHere": {uid(org), uids(ids...), jsons, texts(hows...), "'notes'", "'r'"},
		"endChangedNodes":      {"'r'", uid(org), uids(ids...), jsons, texts(hows...), "'notes'"},
		"changeEdgesBegunHere": append(append([]string{uid(org)}, batch...), jsons, texts(hows...), "'notes'", "'r'"),
		"endChangedEdges":      append(append([]string{"'r'", uid(org)}, batch...), jsons, texts(hows...), "'notes'"),
		"liveEdgeIDs":          append(append([]string{}, batch...), uid(org)),
		"liveEdgesFrom":        {uids(ids...), texts(kinds...), uid(org), "1000"},
		"liveEdgesTo":          {uids(ids...), texts(kinds...), uid(org), "1000"},
		"deleteEdgesBegunHere": {uid(org), uids(edges...), "'notes'", "'r'"},
		"endEdges":             {"'r'", uid(org), uids(edges...)},
		"deleteNodesBegunHere": {uid(org), uids(ids...), "'notes'", "'r'"},
		"endNodes":             {"'r'", uid(org), uids(ids...)},
		"unfilledEdges":        {uid(org), uid(uuid.Nil), "'-infinity'", uid(uuid.Nil), "200"},
		"fillEdgeFarIDs":       {uid(org), uids(edges...), uids(edges...), uids(edges...)},
	} {
		plan := testlib.ExplainBound(t, w.url, org.String(), testlib.Custom, "", "kernel/records/internal/recordsdb", query, args...)
		if plan.Read > 4*int64(len(ids)) {
			t.Errorf("%s read %d rows for %d things, walking %v", query, plan.Read, len(ids), plan.Indexes)
		}
	}
}
