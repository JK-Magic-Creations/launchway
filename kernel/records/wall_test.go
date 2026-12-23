package records_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func TestTheWallSuitePassesTheLedger(t *testing.T) {
	wall.Run(t, wall.Module[recordsdb.Queries]{
		Name:   "kernel",
		Tables: []string{"record_entries", "graph_nodes", "graph_edges", "graph_scopes", "graph_evidence", "graph_subjects"},
		New:    func(tx tenancy.Tx) *recordsdb.Queries { return recordsdb.New(tx) },
		Calls:  recordsCalls(),
		Seed: func(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, tag string) error {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if err = q.InsertEntry(ctx, insertParams(org, id, tag)); err != nil {
				return err
			}
			if err = seedGraph(ctx, q, org, tag); err != nil {
				return err
			}
			return seedEvidence(ctx, q, org, tag)
		},
		Tune: func(_ string, params any) {
			switch p := params.(type) {
			case *recordsdb.InsertEntryParams:
				*p = insertParams(p.OrgID, p.ID, "probe")
			case *recordsdb.ListEntriesParams:
				p.FromAt, p.UntilAt, p.CursorAt, p.CursorID, p.PageSize = wallFrom, wallUntil, wallUntil, lastID, 100
			case *recordsdb.ListEntriesOfTargetParams:
				p.FromAt, p.UntilAt, p.CursorAt, p.CursorID, p.PageSize = wallFrom, wallUntil, wallUntil, lastID, 100
			case *recordsdb.ListEntriesOfActorParams:
				p.FromAt, p.UntilAt, p.CursorAt, p.CursorID, p.PageSize = wallFrom, wallUntil, wallUntil, lastID, 100
			case *recordsdb.ListEntriesOfKindParams:
				p.FromAt, p.UntilAt, p.CursorAt, p.CursorID, p.PageSize = wallFrom, wallUntil, wallUntil, lastID, 100
			case *recordsdb.ListEntriesOfRequestParams:
				p.FromAt, p.UntilAt, p.CursorAt, p.CursorID, p.PageSize = wallFrom, wallUntil, wallUntil, lastID, 100
			case *recordsdb.GetEntryParams:
				p.FromAt, p.UntilAt = wallFrom, wallUntil
			default:
				tuneGraph(params)
			}
		},
	})
}

var lastID = uuid.Max

// The window of the wall suite's reads: every month of the ledger, in one statement (the suite checks whose rows come back, not
// how many months a read walks).
var (
	wallFrom  = time.Unix(0, 0).UTC()
	wallUntil = fakeStart.AddDate(100, 0, 0)
)

// The graph's rows of the wall suite: two nodes of an Organization and an edge between them, with the tag in the keys and the
// properties. Their ids are derived from the Organization, so a probe of another Organization's rows names them exactly.
func seedNode(org uuid.UUID, i byte) uuid.UUID { return uuid.NewSHA1(org, []byte{'n', i}) }

const (
	wallWriter  = "wall"
	wallRequest = "wall-seed"
)

func seedGraph(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, tag string) error {
	props := []byte(`{"tag":"` + tag + `"}`)
	ids := []uuid.UUID{uuid.New(), uuid.New()}
	if _, err := q.InsertNodes(ctx, recordsdb.InsertNodesParams{OrgID: org, Writer: wallWriter, Operation: "wall.seed", Request: wallRequest, Ids: ids,
		NodeIds: []uuid.UUID{seedNode(org, 0), seedNode(org, 1)}, Kinds: []string{"wall.node", "wall.node"}, Keys: []string{"a-" + tag, "b-" + tag},
		Props: [][]byte{props, props}, Hows: []string{"observed", "observed"}}); err != nil {
		return err
	}
	_, err := q.InsertEdges(ctx, recordsdb.InsertEdgesParams{OrgID: org, Writer: wallWriter, Operation: "wall.seed", Request: wallRequest, Ids: []uuid.UUID{seedEdge(org)},
		FromIds: []uuid.UUID{seedNode(org, 0)}, Kinds: []string{"wall.edge"}, ToIds: []uuid.UUID{seedNode(org, 1)}, Props: [][]byte{props}, Hows: []string{"observed"}})
	return err
}

// tuneGraph makes each statement of the graph name the seeded rows of the Organization the suite gives it, with contents that
// differ from them, so a statement that reached another Organization's rows would change or return them.
func tuneGraph(params any) {
	tuneGraphWrites(params)
	tuneGraphReads(params)
	tuneFarReads(params)
	tuneEvidence(params)
}

// tuneGraphWrites names the rows of the write statements of the graph, each type in one case: those of the nodes, then those of the
// edges.
func tuneGraphWrites(params any) {
	tuneGraphNodeWrites(params)
	tuneGraphEdgeWrites(params)
}

// tuneGraphNodeWrites names the rows of the write statements of the nodes.
func tuneGraphNodeWrites(params any) {
	other := []byte(`{"tag":"probe"}`)
	switch p := params.(type) {
	case *recordsdb.ChangeNodesBegunHereParams:
		p.NodeIds, p.Props, p.Hows, p.Writer, p.Request = []uuid.UUID{seedNode(p.OrgID, 0)}, [][]byte{other}, []string{"declared"}, wallWriter, wallRequest
	case *recordsdb.EndChangedNodesParams:
		p.NodeIds, p.Props, p.Hows, p.Request = []uuid.UUID{seedNode(p.OrgID, 0)}, [][]byte{other}, []string{"declared"}, "probe"
	case *recordsdb.InsertNodesParams:
		p.Writer, p.Operation, p.Request, p.Ids, p.NodeIds = wallWriter, "wall.probe", "probe", []uuid.UUID{uuid.New()}, []uuid.UUID{uuid.New()}
		p.Kinds, p.Keys, p.Props, p.Hows = []string{"wall.node"}, []string{"probe"}, [][]byte{other}, []string{"observed"}
	case *recordsdb.RecreatedNodesParams:
		p.NodeIds = []uuid.UUID{seedNode(p.OrgID, 0), seedNode(p.OrgID, 1)}
	case *recordsdb.MissingNodesParams:
		p.NodeIds = []uuid.UUID{seedNode(p.OrgID, 0), seedNode(p.OrgID, 1)}
	case *recordsdb.LockNodesParams:
		p.NodeIds = []uuid.UUID{seedNode(p.OrgID, 0), seedNode(p.OrgID, 1)}
	case *recordsdb.NodesNotAsGivenParams:
		p.NodeIds, p.Props, p.Hows = []uuid.UUID{seedNode(p.OrgID, 0)}, [][]byte{other}, []string{"declared"}
	case *recordsdb.DeleteNodesBegunHereParams:
		p.NodeIds, p.Writer, p.Request = []uuid.UUID{seedNode(p.OrgID, 0)}, wallWriter, wallRequest
	case *recordsdb.EndNodesParams:
		p.NodeIds, p.Request = []uuid.UUID{seedNode(p.OrgID, 0), seedNode(p.OrgID, 1)}, "probe"
	}
}

// tuneGraphEdgeWrites names the rows of the write statements of the edges.
func tuneGraphEdgeWrites(params any) {
	other := []byte(`{"tag":"probe"}`)
	switch p := params.(type) {
	case *recordsdb.ChangeEdgesBegunHereParams:
		p.FromIds, p.Kinds, p.ToIds, p.Props, p.Hows, p.Writer, p.Request = []uuid.UUID{seedNode(p.OrgID, 0)}, []string{"wall.edge"}, []uuid.UUID{seedNode(p.OrgID, 1)}, [][]byte{other}, []string{"declared"}, wallWriter, wallRequest
	case *recordsdb.EndChangedEdgesParams:
		p.FromIds, p.Kinds, p.ToIds, p.Props, p.Hows, p.Request = []uuid.UUID{seedNode(p.OrgID, 0)}, []string{"wall.edge"}, []uuid.UUID{seedNode(p.OrgID, 1)}, [][]byte{other}, []string{"declared"}, "probe"
	case *recordsdb.InsertEdgesParams:
		p.Writer, p.Operation, p.Request, p.Ids, p.FromIds, p.ToIds = wallWriter, "wall.probe", "probe", []uuid.UUID{uuid.New()}, []uuid.UUID{seedNode(p.OrgID, 1)}, []uuid.UUID{seedNode(p.OrgID, 0)}
		p.Kinds, p.Props, p.Hows = []string{"wall.edge"}, [][]byte{other}, []string{"observed"}
	case *recordsdb.ReopenEdgesAtTheCapParams:
		p.FromIds, p.Kinds, p.ToIds, p.Most = []uuid.UUID{seedNode(p.OrgID, 0)}, []string{"wall.edge"}, []uuid.UUID{seedNode(p.OrgID, 1)}, 1
	case *recordsdb.EdgeAtTheCapParams:
		p.FromIds, p.Kinds, p.ToIds, p.Most = []uuid.UUID{seedNode(p.OrgID, 0)}, []string{"wall.edge"}, []uuid.UUID{seedNode(p.OrgID, 1)}, 1000
	case *recordsdb.ReopenEdgesParams:
		p.FromIds, p.Kinds, p.ToIds, p.Props, p.Hows, p.GapSeconds = []uuid.UUID{seedNode(p.OrgID, 0)}, []string{"wall.edge"}, []uuid.UUID{seedNode(p.OrgID, 1)}, [][]byte{other}, []string{"declared"}, 60
	case *recordsdb.EdgesNotAsGivenParams:
		p.FromIds, p.Kinds, p.ToIds, p.Props, p.Hows = []uuid.UUID{seedNode(p.OrgID, 0)}, []string{"wall.edge"}, []uuid.UUID{seedNode(p.OrgID, 1)}, [][]byte{other}, []string{"declared"}
	case *recordsdb.LiveEdgesFromParams:
		p.NodeIds, p.Kinds, p.Most = []uuid.UUID{seedNode(p.OrgID, 0)}, []string{"wall.edge"}, 100
	case *recordsdb.LiveEdgesToParams:
		p.NodeIds, p.Kinds, p.Most = []uuid.UUID{seedNode(p.OrgID, 1)}, []string{"wall.edge"}, 100
	case *recordsdb.LiveEdgeIDsParams:
		p.FromIds, p.Kinds, p.ToIds = []uuid.UUID{seedNode(p.OrgID, 0)}, []string{"wall.edge"}, []uuid.UUID{seedNode(p.OrgID, 1)}
	case *recordsdb.DeleteEdgesBegunHereParams, *recordsdb.EndEdgesParams:
		// these name edges by their ids, which a probe cannot know: a random id reaches no row of either Organization
	}
}

// tuneGraphReads names the rows of the read statements of the graph, each type in one case.
func tuneGraphReads(params any) {
	switch p := params.(type) {
	case *recordsdb.GraphNodeHoldingParams:
		p.NodeID = seedNode(p.OrgID, 0)
	case *recordsdb.GraphNodesHoldingParams:
		p.NodeIds = []uuid.UUID{seedNode(p.OrgID, 0), seedNode(p.OrgID, 1)}
	case *recordsdb.GraphNodeAtParams:
		p.NodeID, p.At = seedNode(p.OrgID, 0), wallFrom
	case *recordsdb.GraphOutHoldingParams:
		p.NodeID, p.Kind, p.AfterID, p.PageSize = seedNode(p.OrgID, 0), "wall.edge", uuid.Nil, 100
	case *recordsdb.GraphInHoldingParams:
		p.NodeID, p.Kind, p.AfterID, p.PageSize = seedNode(p.OrgID, 1), "wall.edge", uuid.Nil, 100
	case *recordsdb.GraphOutEndedAfterParams:
		p.NodeID, p.Kind, p.At, p.AfterAt, p.AfterID, p.PageSize = seedNode(p.OrgID, 0), "wall.edge", wallFrom, wallFrom, uuid.Nil, 100
	case *recordsdb.GraphInEndedAfterParams:
		p.NodeID, p.Kind, p.At, p.AfterAt, p.AfterID, p.PageSize = seedNode(p.OrgID, 1), "wall.edge", wallFrom, wallFrom, uuid.Nil, 100
	case *recordsdb.GraphFrontierOutParams:
		p.NodeIds, p.Kinds, p.At, p.Most = []uuid.UUID{seedNode(p.OrgID, 0), seedNode(p.OrgID, 1)}, []string{"wall.edge"}, wallUntil, 100
	case *recordsdb.GraphFrontierInParams:
		p.NodeIds, p.Kinds, p.At, p.Most = []uuid.UUID{seedNode(p.OrgID, 0), seedNode(p.OrgID, 1)}, []string{"wall.edge"}, wallUntil, 100
	case *recordsdb.GraphNodesBegunParams:
		p.UntilAt, p.AfterAt, p.AfterID, p.PageSize = wallUntil, wallFrom, uuid.Nil, 100
	case *recordsdb.GraphNodesEndedParams:
		p.UntilAt, p.AfterAt, p.AfterID, p.PageSize = wallUntil, wallFrom, uuid.Nil, 100
	case *recordsdb.GraphEdgesBegunParams:
		p.UntilAt, p.AfterAt, p.AfterID, p.PageSize = wallUntil, wallFrom, uuid.Nil, 100
	case *recordsdb.GraphEdgesEndedParams:
		p.UntilAt, p.AfterAt, p.AfterID, p.PageSize = wallUntil, wallFrom, uuid.Nil, 100
	}
}

// tuneFarReads names the rows of the reads of some kinds of node and of the filling of the far ids.
func tuneFarReads(params any) {
	switch p := params.(type) {
	case *recordsdb.GraphOutHoldingAmongParams:
		p.FarIds, p.Allowed, p.NodeID, p.Kind, p.PageSize = wallFar(), []string{"wall.node"}, seedNode(p.OrgID, 0), "wall.edge", 100
	case *recordsdb.GraphInHoldingAmongParams:
		p.FarIds, p.Allowed, p.NodeID, p.Kind, p.PageSize = wallFar(), []string{"wall.node"}, seedNode(p.OrgID, 1), "wall.edge", 100
	case *recordsdb.GraphOutEndedAfterAmongParams:
		p.FarIds, p.Allowed, p.NodeID, p.Kind, p.At, p.AfterAt, p.PageSize = wallFar(), []string{"wall.node"}, seedNode(p.OrgID, 0), "wall.edge", wallFrom, wallFrom, 100
	case *recordsdb.GraphInEndedAfterAmongParams:
		p.FarIds, p.Allowed, p.NodeID, p.Kind, p.At, p.AfterAt, p.PageSize = wallFar(), []string{"wall.node"}, seedNode(p.OrgID, 1), "wall.edge", wallFrom, wallFrom, 100
	case *recordsdb.GraphFrontierOutAmongParams:
		p.FarIds, p.Allowed, p.NodeIds, p.Kinds, p.At, p.Most = wallFar(), []string{"wall.node"}, []uuid.UUID{seedNode(p.OrgID, 0), seedNode(p.OrgID, 1)}, []string{"wall.edge"}, wallUntil, 100
	case *recordsdb.GraphFrontierInAmongParams:
		p.FarIds, p.Allowed, p.NodeIds, p.Kinds, p.At, p.Most = wallFar(), []string{"wall.node"}, []uuid.UUID{seedNode(p.OrgID, 0), seedNode(p.OrgID, 1)}, []string{"wall.edge"}, wallUntil, 100
	case *recordsdb.UnfilledEdgesParams:
		p.AfterEnded = "-infinity"
	case *recordsdb.FillEdgeFarIDsParams:
		p.Ids, p.OutFarIds, p.InFarIds = []uuid.UUID{seedEdge(p.OrgID)}, wallFar(), wallFar()
	}
}

func wallFar() []uuid.UUID { return []uuid.UUID{uuid.NewSHA1(uuid.Nil, []byte("far"))} }

func seedEdge(org uuid.UUID) uuid.UUID { return uuid.NewSHA1(org, []byte("edge")) }

func seedEvidenceID(org uuid.UUID) uuid.UUID { return uuid.NewSHA1(org, []byte("evidence")) }

// The evidence of the wall suite: a scope of an Organization that says its first node once, and a count that has come to nothing.
func seedScope(org uuid.UUID) uuid.UUID { return uuid.NewSHA1(org, []byte("scope")) }

func seedEvidence(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, tag string) error {
	id := seedScope(org)
	if _, err := q.OpenScope(ctx, recordsdb.OpenScopeParams{OrgID: org, ID: id, Writer: wallWriter, Source: "wall.source", AboutKindName: "wall.node", AboutKey: "a-" + tag, AboutID: seedNode(org, 0)}); err != nil {
		return err
	}
	if _, err := q.InsertEvidence(ctx, recordsdb.InsertEvidenceParams{Sizes: []int32{1}, OrgID: org, ScopeID: id, Ids: []uuid.UUID{seedEvidenceID(org)}, Ranks: []int16{0},
		SubjectIds: []uuid.UUID{seedNode(org, 0)}, FileIds: []uuid.UUID{uuid.Nil}, Files: []string{"f-" + tag}, Kinds: []string{"wall.node"}, Keys: []string{"a-" + tag},
		FromKinds: []string{""}, FromKeys: []string{""}, ToKinds: []string{""}, ToKeys: []string{""}, Hows: []string{"observed"},
		Props: [][]byte{[]byte(`{"tag":"` + tag + `"}`)}}); err != nil {
		return err
	}
	if _, err := q.LockSubjects(ctx, recordsdb.LockSubjectsParams{OrgID: org, SubjectIds: []uuid.UUID{seedNode(org, 0), seedNode(org, 1)}}); err != nil {
		return err
	}
	_, err := q.AddSubjects(ctx, recordsdb.AddSubjectsParams{OrgID: org, SubjectIds: []uuid.UUID{seedNode(org, 0)}, Deltas: []int64{1}})
	return err
}

// tuneEvidence names the seeded evidence of the Organization the suite gives a statement.
func tuneEvidence(params any) {
	tuneScopes(params)
	tuneEvidenceRows(params)
}

func tuneScopes(params any) {
	switch p := params.(type) {
	case *recordsdb.CountScopesParams:
		p.Bound = 100
	case *recordsdb.OpenScopeParams:
		p.ID, p.Writer, p.Source, p.AboutKindName, p.AboutKey = seedScope(p.OrgID), wallWriter, "wall.source", "wall.node", "probe"
		p.AboutID = seedNode(p.OrgID, 0)
	case *recordsdb.LockScopeParams:
		p.ID = seedScope(p.OrgID)
	case *recordsdb.ReadScopeParams:
		p.ID = seedScope(p.OrgID)
	case *recordsdb.SaveScopeParams:
		p.ID, p.RunCommit = seedScope(p.OrgID), "probe"
	case *recordsdb.ListScopesOfSourceParams:
		p.Writer, p.Source, p.AfterID, p.PageSize = wallWriter, "wall.source", uuid.Nil, 100
	}
}

func tuneEvidenceRows(params any) {
	other := []byte(`{"tag":"probe"}`)
	switch p := params.(type) {
	case *recordsdb.ListEvidenceRangeParams:
		p.ScopeID, p.AfterRank, p.ThroughRank, p.Most = seedScope(p.OrgID), -1, 2, 100
	case *recordsdb.InsertEvidenceParams:
		p.Sizes = []int32{1}
		p.ScopeID, p.Ids, p.Ranks, p.SubjectIds = seedScope(p.OrgID), []uuid.UUID{uuid.New()}, []int16{0}, []uuid.UUID{seedNode(p.OrgID, 1)}
		p.FileIds, p.Files, p.Kinds, p.Keys = []uuid.UUID{uuid.Nil}, []string{"probe"}, []string{"wall.node"}, []string{"probe"}
		p.FromKinds, p.FromKeys, p.ToKinds, p.ToKeys, p.Hows, p.Props = []string{""}, []string{""}, []string{""}, []string{""}, []string{"observed"}, [][]byte{other}
	case *recordsdb.UpdateEvidenceParams:
		p.Sizes = []int32{1}
		p.Ids, p.Hows, p.Props = []uuid.UUID{seedEvidenceID(p.OrgID)}, []string{"declared"}, [][]byte{other}
		p.Sizes = []int32{1}
	case *recordsdb.DeleteEvidenceParams:
		p.Ids = []uuid.UUID{seedEvidenceID(p.OrgID)}
	case *recordsdb.LockSubjectsParams:
		p.SubjectIds = []uuid.UUID{seedNode(p.OrgID, 0)}
	case *recordsdb.AddSubjectsParams:
		p.SubjectIds, p.Deltas = []uuid.UUID{seedNode(p.OrgID, 0)}, []int64{1}
	case *recordsdb.NodesStillSaidAboutParams:
		p.Writer, p.NodeIds = wallWriter, []uuid.UUID{seedNode(p.OrgID, 0)}
	case *recordsdb.DropSubjectsParams:
		p.SubjectIds = []uuid.UUID{seedNode(p.OrgID, 1)}
	case *recordsdb.ScopeSaysNodesParams:
		p.ScopeID, p.SubjectIds = seedScope(p.OrgID), []uuid.UUID{seedNode(p.OrgID, 0)}
	}
}

// insertParams is a valid entry for the wall suite to write; tag is in its text so one Organization's rows can be told from another's.
func insertParams(org, id uuid.UUID, tag string) recordsdb.InsertEntryParams {
	actor := uuid.NewSHA1(org, []byte(tag))
	return recordsdb.InsertEntryParams{
		OrgID: org, ID: id, HappenedAt: fakeStart, Topic: "wall.probe.seeded", Outcome: "succeeded", ActorKind: "person", ActorRef: &actor, Via: "session",
		TargetTopic: "wall.probe", TargetID: uuid.NewSHA1(org, []byte("target"+tag)), Facts: []byte(`{"tag":"` + tag + `"}`), EntrySum: make([]byte, 32),
	}
}

// The call table is kept by hand in a test file (tools/walltable writes it only for a module's queries); this test fails when a
// query is added to the package and left out of the table.
func TestTheCallTableNamesEveryQuery(t *testing.T) {
	files, err := os.ReadDir("internal/recordsdb")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var methods []string
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") {
			continue
		}
		parsed, perr := parser.ParseFile(fset, "internal/recordsdb/"+f.Name(), nil, 0)
		if perr != nil {
			t.Fatal(perr)
		}
		methods = append(methods, queryMethods(parsed)...)
	}
	var named []string
	for _, c := range recordsCalls().Calls {
		named = append(named, c.Name)
	}
	slices.Sort(methods)
	slices.Sort(named)
	if len(methods) == 0 || !slices.Equal(methods, named) {
		t.Errorf("the package has the queries %v, the table names %v", methods, named)
	}
}

// queryMethods are the exported methods of Queries in a file, but for WithTx, which runs no statement.
func queryMethods(f *ast.File) []string {
	var out []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || !fn.Name.IsExported() || fn.Name.Name == "WithTx" {
			continue
		}
		if star, isStar := fn.Recv.List[0].Type.(*ast.StarExpr); isStar {
			if id, isID := star.X.(*ast.Ident); isID && id.Name == "Queries" {
				out = append(out, fn.Name.Name)
			}
		}
	}
	return out
}
