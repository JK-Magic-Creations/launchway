package graph_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// The graph the plans are proven on: one Organization with repositories, each depending on fanOut others, a hub that depends on
// hubEdges more, then history: some edges of the hub ended and some nodes changed.
type shape struct{ nodes, fanOut, hubEdges, ended int }

// small is the graph of the ordinary run (20,000 nodes and 100,000 edges), large that of the release step (scale_test.go).
var small = shape{nodes: 20_000, fanOut: 5, hubEdges: 20_000, ended: 2000}

const (
	scaleWriters = 4
	scaleBatch   = 1000
	scaleWarm    = 5
)

func scaleKey(i int) string { return fmt.Sprintf("r%07d", i) }

// target is the k-th repository the i-th depends on: spread over the whole graph, never itself.
func (s shape) target(i, k int) int { return (i*31 + (k+1)*7919) % s.nodes }

// hubTarget is the i-th repository the hub depends on.
func (s shape) hubTarget(i int) int { return i * 37 % s.nodes }

func dependsOn(from, to string) graph.Edge {
	return graph.Edge{Kind: "notes.depends_on", From: repo(from), To: repo(to), How: graph.Declared}
}

// Every statement of every read and write of the graph walks only its indexes, in the ordinary run. The same is held at five
// million edges by the release step (scale_test.go).
func TestEveryReadAndWriteOfTheGraphWalksOnlyItsIndexes(t *testing.T) {
	w := newWorldWith(t, graph.Settings{}, wall.Pool{MaxConns: scaleWriters + 2})
	w.provePlans(t, small)
}

// The indexes of the reads of some kinds of node, and of the rows those have no far ids for.
const (
	farOut      = "graph_edges_org_id_from_id_out_far_id_ended_at_to_id_idx"
	farIn       = "graph_edges_org_id_to_id_in_far_id_ended_at_from_id_idx"
	unfilledOut = "graph_edges_org_id_from_id_ended_at_to_id_idx"
	unfilledIn  = "graph_edges_org_id_to_id_ended_at_from_id_idx"
)

// provePlans writes the graph of a shape through the write path and holds every statement of every read and write of the graph to
// its indexes, for its values and for any value.
func (w *world) provePlans(t *testing.T, s shape) {
	t.Helper()
	allowed, farIDs := texts("notes.repository", "notes.image"), uids(graph.FarID("notes.depends_on", "notes.repository"))
	nodesRate, edgesRate := w.seedScale(s)
	w.history(s)
	for _, table := range []string{"kernel.graph_nodes", "kernel.graph_edges"} {
		testlib.Analyze(t, w.url, table)
	}
	t.Logf("wrote %.0f nodes and %.0f edges a second, %d writers, %d to a unit", nodesRate, edgesRate, scaleWriters, scaleBatch)
	org := w.a.Organization().ID()
	id := func(key string) uuid.UUID { return graph.NodeID(org, "notes.repository", key) }
	hub, plain := id("hub"), id(scaleKey(s.nodes*2/5))
	held, err := w.node(repo("hub"), nil)
	if err != nil {
		t.Fatal(err)
	}
	before, far := held.Begun, time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	const (
		page          = 101
		nodesKey      = "graph_nodes_org_id_node_id_ended_at_key"
		nodesBegun    = "graph_nodes_org_id_begun_at_id_idx"
		nodesEnded    = "graph_nodes_org_id_ended_at_id_idx"
		edgesFrom     = "graph_edges_org_id_from_id_kind_name_ended_at_to_id_key"
		edgesTo       = "graph_edges_org_id_to_id_kind_name_ended_at_from_id_idx"
		edgesBegun    = "graph_edges_org_id_begun_at_id_idx"
		edgesEnded    = "graph_edges_org_id_ended_at_id_idx"
		dependsOnKind = "'notes.depends_on'"
	)
	frontier := []uuid.UUID{hub, plain}
	for i := range 98 {
		frontier = append(frontier, id(scaleKey(i*10007%s.nodes)))
	}
	cases := []planCase{
		{"a node now", "graphNodeHolding", []string{uid(org), uid(hub)}, []string{nodesKey}, 1},
		{"the nodes of a batch now", "graphNodesHolding", []string{uids(hub, plain), uid(org)}, []string{nodesKey}, 2},
		{"a node at a time", "graphNodeAt", []string{uid(org), uid(id(scaleKey(1))), ts(before)}, []string{nodesKey}, 1},
		{"out of the hub now", "graphOutHolding", []string{uid(org), uid(hub), dependsOnKind, uid(uuid.Nil), fmt.Sprint(page)}, []string{edgesFrom, nodesKey}, 2 * page},
		{"into a node now", "graphInHolding", []string{uid(org), uid(plain), dependsOnKind, uid(uuid.Nil), fmt.Sprint(page)}, []string{edgesTo, nodesKey}, 2 * page},
		{"out of the hub at a time", "graphOutHolding", []string{uid(org), uid(hub), dependsOnKind, uid(uuid.Nil), fmt.Sprint(page)}, []string{edgesFrom, nodesKey}, 2 * page},
		{"out of the hub, ended since a time", "graphOutEndedAfter", []string{uid(org), uid(hub), dependsOnKind, ts(before), ts(before), uid(uuid.Nil), fmt.Sprint(page)}, []string{edgesFrom, nodesKey}, 2 * page},
		{"into a node, ended since a time", "graphInEndedAfter", []string{uid(org), uid(plain), dependsOnKind, ts(before), ts(before), uid(uuid.Nil), fmt.Sprint(page)}, []string{edgesTo, nodesKey}, 2 * page},
		{"a step of a walk out", "graphFrontierOut", []string{uids(frontier...), texts("notes.depends_on"), uid(org), ts(far), "2001"}, []string{edgesFrom, nodesKey}, 2 * 2001},
		{"a step of a walk in", "graphFrontierIn", []string{uids(frontier...), texts("notes.depends_on"), uid(org), ts(far), "2001"}, []string{edgesTo, nodesKey}, 2 * 2001},
		{"out of the hub now, to some kinds", "graphOutHoldingAmong", []string{farIDs, uid(org), uid(hub), dependsOnKind, uid(uuid.Nil), fmt.Sprint(page), allowed}, []string{farOut, unfilledOut, nodesKey}, 2 * page},
		{"into a node now, from some kinds", "graphInHoldingAmong", []string{farIDs, uid(org), uid(plain), dependsOnKind, uid(uuid.Nil), fmt.Sprint(page), allowed}, []string{farIn, unfilledIn, nodesKey}, 2 * page},
		{"out of the hub, ended, to some kinds", "graphOutEndedAfterAmong", []string{farIDs, uid(org), uid(hub), dependsOnKind, ts(before), ts(before), uid(uuid.Nil), fmt.Sprint(page), allowed}, []string{farOut, unfilledOut, nodesKey}, 2 * page},
		{"into a node, ended, from some kinds", "graphInEndedAfterAmong", []string{farIDs, uid(org), uid(plain), dependsOnKind, ts(before), ts(before), uid(uuid.Nil), fmt.Sprint(page), allowed}, []string{farIn, unfilledIn, nodesKey}, 2 * page},
		{"a step of a walk out, to some kinds", "graphFrontierOutAmong", []string{uids(frontier...), farIDs, uid(org), ts(far), texts("notes.depends_on"), "2001", allowed}, []string{farOut, unfilledOut, nodesKey}, 2 * 2001},
		{"a step of a walk in, from some kinds", "graphFrontierInAmong", []string{uids(frontier...), farIDs, uid(org), ts(far), texts("notes.depends_on"), "2001", allowed}, []string{farIn, unfilledIn, nodesKey}, 2 * 2001},
		{"a batch of edges not filled", "unfilledEdges", []string{uid(org), uid(uuid.Nil), "'-infinity'", uid(uuid.Nil), "2001"}, []string{unfilledOut, nodesKey}, 2001},
		{"the nodes of Projects that hold", "graphProjectsHolding", []string{uid(org), uid(uuid.Nil), fmt.Sprint(page)}, []string{"graph_nodes_org_id_node_id_ended_at_idx"}, page},
		{"nodes begun", "graphNodesBegun", []string{uid(org), ts(far), ts(before), uid(uuid.Nil), fmt.Sprint(page)}, []string{nodesBegun}, page},
		{"nodes ended", "graphNodesEnded", []string{uid(org), ts(far), ts(before), uid(uuid.Nil), fmt.Sprint(page)}, []string{nodesEnded}, page},
		{"edges begun", "graphEdgesBegun", []string{uid(org), ts(far), ts(before), uid(uuid.Nil), fmt.Sprint(page)}, []string{edgesBegun}, page},
		{"edges ended", "graphEdgesEnded", []string{uid(org), ts(far), ts(before), uid(uuid.Nil), fmt.Sprint(page)}, []string{edgesEnded}, page},
	}
	hold := testlib.GeneratedQuery(t, "kernel/data", "holdToIndexes")
	writes := writeCases(s, org, id)
	for _, mode := range []testlib.PlanMode{testlib.Custom, testlib.Generic} {
		for i, c := range append(cases, writes...) {
			setup := hold
			if i >= len(cases) {
				setup = "" // the write path runs in the caller's transaction, which is not held to its indexes
			}
			t.Run(string(mode)+"/"+c.name, func(t *testing.T) {
				plan := testlib.ExplainBound(t, w.url, org.String(), mode, setup, "kernel/records/internal/recordsdb", c.query, c.args...)
				if p := planProblem(plan, c); p != "" {
					t.Error(p)
				}
			})
		}
	}
}

// seedScale writes the graph through the write path, a batch of the setting's size in each unit of work, with scaleWriters units
// at once, and returns the rates it wrote at. The first scaleWarm batches of each phase are written one at a time and the tables
// then analyzed, as autovacuum would: the statements of the write path probe an index for each element of a batch only when the
// planner knows the table is not empty, and a plan made for an empty table is kept by a connection until the table is analyzed.
func (w *world) seedScale(s shape) (nodesPerSecond, edgesPerSecond float64) {
	w.t.Helper()
	parallel := func(batches int, batch func(n int) graph.Batch) time.Duration {
		started := time.Now()
		for n := range scaleWarm {
			w.mustWrite(batch(n))
		}
		for _, table := range []string{"kernel.graph_nodes", "kernel.graph_edges"} {
			testlib.Analyze(w.t, w.url, table)
		}
		var tasks []*spawn.Task
		for writer := range scaleWriters {
			tasks = append(tasks, spawn.Go(w.t.Context(), "seed", func(ctx context.Context) error {
				for n := scaleWarm + writer; n < batches; n += scaleWriters {
					if _, err := w.writeIn(ctx, w.a, batch(n)); err != nil {
						return fmt.Errorf("batch %d: %w", n, err)
					}
				}
				return nil
			}))
		}
		for _, task := range tasks {
			if err := task.Wait(w.t.Context()); err != nil {
				w.t.Fatal(err)
			}
		}
		return time.Since(started)
	}
	took := parallel(s.nodes/scaleBatch, func(n int) graph.Batch {
		b := graph.Batch{}
		for i := n * scaleBatch; i < (n+1)*scaleBatch; i++ {
			b.Nodes = append(b.Nodes, repoNode(scaleKey(i), "main"))
		}
		return b
	})
	nodesPerSecond = float64(s.nodes) / took.Seconds()
	perBatch := scaleBatch / s.fanOut
	took = parallel(s.nodes/perBatch, func(n int) graph.Batch {
		b := graph.Batch{}
		for i := n * perBatch; i < (n+1)*perBatch; i++ {
			for k := range s.fanOut {
				b.Edges = append(b.Edges, dependsOn(scaleKey(i), scaleKey(s.target(i, k))))
			}
		}
		return b
	})
	edgesPerSecond = float64(s.nodes*s.fanOut) / took.Seconds()
	w.mustWrite(graph.Batch{Nodes: []graph.Node{repoNode("hub", "main")}})
	images := graph.Batch{}
	for i := range 50 { // a kind that is a small part of the nodes, as most kinds are
		images.Nodes = append(images.Nodes, graph.Node{Ref: image(scaleKey(i)), How: graph.Observed})
	}
	w.mustWrite(images)
	for n := range s.hubEdges / scaleBatch {
		b := graph.Batch{}
		for i := n * scaleBatch; i < (n+1)*scaleBatch; i++ {
			b.Edges = append(b.Edges, dependsOn("hub", scaleKey(s.hubTarget(i))))
		}
		w.mustWrite(b)
	}
	return nodesPerSecond, edgesPerSecond
}

// history ends some edges of the hub and changes some nodes, so the reads at a time and of changes meet ended spans.
func (w *world) history(s shape) {
	const half = scaleBatch / 2
	for n := range s.ended / half {
		b := graph.Batch{}
		for i := n * half; i < (n+1)*half; i++ {
			b.Ends = append(b.Ends, graph.EdgeEnd{Kind: "notes.depends_on", From: repo("hub"), To: repo(scaleKey(s.hubTarget(i)))})
			b.Nodes = append(b.Nodes, repoNode(scaleKey(i), "next"))
		}
		w.mustWrite(b)
	}
}

func lit(s string) string     { return "'" + s + "'" }
func uid(id uuid.UUID) string { return lit(id.String()) + "::uuid" }
func ts(t time.Time) string   { return lit(t.UTC().Format(time.RFC3339Nano)) + "::timestamptz" }

func uids(ids ...uuid.UUID) string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = lit(id.String())
	}
	return "ARRAY[" + strings.Join(out, ",") + "]::uuid[]"
}

func texts(ss ...string) string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = lit(s)
	}
	return "ARRAY[" + strings.Join(out, ",") + "]::text[]"
}

// planCase is one statement of a read with its arguments, the indexes it may walk, and the most rows it may read.
type planCase struct {
	name, query string
	args        []string
	indexes     []string
	most        int64
}

// writeCases are the statements of the write path, each over a batch of the setting's size: nodes and edges that hold, with
// properties changed, so each statement finds every element and changes it.
func writeCases(s shape, org uuid.UUID, id func(string) uuid.UUID) []planCase {
	const (
		nodesKey   = "graph_nodes_org_id_node_id_ended_at_key"
		nodesPkey  = "graph_nodes_pkey"
		nodesBegun = "graph_nodes_org_id_begun_at_id_idx"
		edgesFrom  = "graph_edges_org_id_from_id_kind_name_ended_at_to_id_key"
		edgesTo    = "graph_edges_org_id_to_id_kind_name_ended_at_from_id_idx"
		edgesNew   = "graph_edges_org_id_from_id_to_id_ended_at_idx"
		edgesPkey  = "graph_edges_pkey"
		edgesBegun = "graph_edges_org_id_begun_at_id_idx"
		nodesEnded = "graph_nodes_org_id_ended_at_id_idx"
		edgesEnded = "graph_edges_org_id_ended_at_id_idx"
		most       = 3 * scaleBatch
	)
	// A probe of an edge by both its ends, its kind and the end of its span is a probe of either index of the edges: each holds
	// all five columns. A span named by its id and the end of its span is a probe of the primary key or of the index of the ends.
	edgeProbe, nodeByID, edgeByID := []string{edgesFrom, edgesTo, edgesNew}, []string{nodesPkey, nodesEnded}, []string{edgesPkey, edgesEnded}
	var nodes, fresh, from, to, edgeIDs []uuid.UUID
	var keys, nodeKinds, nodeProps, edgeKinds, edgeProps, hows []string
	for i := range scaleBatch {
		n := s.nodes/2 + i
		nodes, fresh = append(nodes, id(scaleKey(n))), append(fresh, uuid.New())
		keys, nodeKinds, nodeProps, hows = append(keys, scaleKey(n)), append(nodeKinds, "notes.repository"), append(nodeProps, `{"branch":"other"}`), append(hows, "observed")
		e := s.nodes/2 + i/s.fanOut
		from, to = append(from, id(scaleKey(e))), append(to, id(scaleKey(s.target(e, i%s.fanOut))))
		edgeKinds, edgeProps, edgeIDs = append(edgeKinds, "notes.depends_on"), append(edgeProps, `{"note":"x"}`), append(edgeIDs, uuid.New())
	}
	jsons := func(ss []string) string { return strings.Replace(texts(ss...), "::text[]", "::jsonb[]", 1) }
	request, writer, op := lit(uuid.NewString()), "'notes'", "'notes.write'"
	nodesLast := []string{nodesKey, nodesEnded}
	return []planCase{
		{"the spans of nodes locked", "lockNodes", []string{uids(nodes...), uid(org)}, []string{nodesKey}, most},
		{"the nodes not as written", "nodesNotAsGiven", []string{uids(nodes...), jsons(nodeProps), texts(hows...), uid(org)}, nodesLast, most},
		{"the edges not as written", "edgesNotAsGiven", []string{uids(from...), texts(edgeKinds...), uids(to...), jsons(edgeProps), texts(hows...), uid(org)}, append([]string{edgesEnded}, edgeProbe...), most},
		{"the missing ends of a batch", "missingNodes", []string{uids(nodes...), uid(org)}, []string{nodesKey}, most},
		{"a batch of nodes changed here", "changeNodesBegunHere", []string{uid(org), uids(nodes...), jsons(nodeProps), texts(hows...), writer, request}, []string{nodesKey, "graph_nodes_pkey"}, most},
		{"a batch of nodes ended", "endChangedNodes", []string{request, uid(org), uids(nodes...), jsons(nodeProps), texts(hows...), writer}, append([]string{nodesKey}, nodeByID...), most},
		{"a batch of nodes begun", "insertNodes", []string{uid(org), writer, op, request, uids(fresh...), uids(nodes...), texts(nodeKinds...), texts(keys...), jsons(nodeProps), texts(hows...)}, []string{nodesKey}, most},
		{"a batch of edges changed here", "changeEdgesBegunHere", []string{uid(org), uids(from...), texts(edgeKinds...), uids(to...), jsons(edgeProps), texts(hows...), writer, request}, append([]string{"graph_edges_pkey"}, edgeProbe...), most},
		{"a batch of edges ended", "endChangedEdges", []string{request, uid(org), uids(from...), texts(edgeKinds...), uids(to...), jsons(edgeProps), texts(hows...), writer}, append(edgeProbe, edgeByID...), most},
		{"a batch of edges begun", "insertEdges", []string{uid(org), writer, op, request, uids(edgeIDs...), uids(from...), texts(edgeKinds...), uids(to...), jsons(edgeProps), texts(hows...), uids(edgeIDs...), uids(edgeIDs...)}, edgeProbe, most},
		{"a batch of edges reopened", "reopenEdges", []string{uid(org), uids(from...), texts(edgeKinds...), uids(to...), jsons(edgeProps), texts(hows...), "60"}, append([]string{edgesNew}, edgeByID...), most},
		{"the edges at their most spans held again", "reopenEdgesAtTheCap", []string{uid(org), uids(from...), texts(edgeKinds...), uids(to...), "1000"}, append([]string{edgesNew}, edgeByID...), most},
		{"the edges at their most spans", "edgeAtTheCap", []string{uids(from...), texts(edgeKinds...), uids(to...), uid(org), "1000"}, []string{edgesNew}, most},
		{"the nodes begun again", "recreatedNodes", []string{uids(nodes...), uid(org)}, []string{nodesKey}, 2 * most},
		{"the edges between ends", "liveEdgeIDs", []string{uids(from...), texts(edgeKinds...), uids(to...), uid(org)}, edgeProbe, most},
		{"the edges out of removed nodes", "liveEdgesFrom", []string{uids(nodes...), texts(edgeKinds...), uid(org), fmt.Sprint(most)}, []string{edgesFrom}, 2 * most},
		{"the edges into removed nodes", "liveEdgesTo", []string{uids(nodes...), texts(edgeKinds...), uid(org), fmt.Sprint(most)}, []string{edgesTo}, 2 * most},
		{"a batch of nodes ended by removal", "endNodes", []string{request, uid(org), uids(nodes...)}, append([]string{nodesKey}, nodeByID...), most},
		{"a batch of nodes begun here deleted", "deleteNodesBegunHere", []string{uid(org), uids(nodes...), writer, request}, append([]string{nodesKey, nodesBegun}, nodeByID...), most},
		{"a batch of edges filled", "fillEdgeFarIDs", []string{uid(org), uids(edgeIDs...), uids(edgeIDs...), uids(edgeIDs...)}, edgeByID, most},
		{"a batch of edges ended by id", "endEdges", []string{request, uid(org), uids(edgeIDs...)}, edgeByID, most},
		{"a batch of edges begun here deleted", "deleteEdgesBegunHere", []string{uid(org), uids(edgeIDs...), writer, request}, append([]string{edgesBegun}, edgeByID...), most},
	}
}

// planProblem says how a plan breaks its case, or "".
func planProblem(plan testlib.Plan, c planCase) string {
	var out []string
	for _, ix := range plan.Indexes {
		if !slices.Contains(c.indexes, ix) {
			out = append(out, fmt.Sprintf("walked %v, not only %v", plan.Indexes, c.indexes))
			break
		}
	}
	for _, cond := range plan.IndexConds {
		if !strings.Contains(cond, "org_id") {
			out = append(out, "a scan not held to the Organization: "+cond)
		}
	}
	if len(plan.SeqScans) != 0 {
		out = append(out, fmt.Sprintf("scanned %v from start to end", plan.SeqScans))
	}
	// A read of some kinds of node merges the walks of its indexes: it sorts what they returned, which its page bounds.
	if plan.Sorted != 0 && (!strings.HasSuffix(c.query, "Among") || plan.Sorted > c.most) {
		out = append(out, fmt.Sprintf("sorted %d rows", plan.Sorted))
	}
	if plan.JIT {
		out = append(out, "compiled before it ran")
	}
	if plan.Read > c.most {
		out = append(out, fmt.Sprintf("read %d rows (at most %d), returned %d, discarded %d", plan.Read, c.most, plan.Returned, plan.Discarded))
	}
	return strings.Join(out, "; ")
}
