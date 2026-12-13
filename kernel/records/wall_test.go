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
		Tables: []string{"record_entries"},
		New:    func(tx tenancy.Tx) *recordsdb.Queries { return recordsdb.New(tx) },
		Calls:  recordsCalls(),
		Seed: func(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, tag string) error {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			return q.InsertEntry(ctx, insertParams(org, id, tag))
		},
		Tune: func(_ string, params any) {
			switch p := params.(type) {
			case *recordsdb.InsertEntryParams:
				*p = insertParams(p.OrgID, p.ID, "probe")
			case *recordsdb.ListEntriesParams:
				p.BeforeID, p.EdgeID, p.FromAt, p.UntilAt, p.PageSize = lastID, uuid.Nil, time.Unix(0, 0).UTC(), fakeStart.AddDate(100, 0, 0), 100
			case *recordsdb.ListEntriesOfTargetParams:
				p.BeforeID, p.EdgeID, p.FromAt, p.UntilAt, p.PageSize = lastID, uuid.Nil, time.Unix(0, 0).UTC(), fakeStart.AddDate(100, 0, 0), 100
			case *recordsdb.ListEntriesOfActorParams:
				p.BeforeID, p.EdgeID, p.FromAt, p.UntilAt, p.PageSize = lastID, uuid.Nil, time.Unix(0, 0).UTC(), fakeStart.AddDate(100, 0, 0), 100
			case *recordsdb.ListEntriesOfKindParams:
				p.BeforeID, p.EdgeID, p.FromAt, p.UntilAt, p.PageSize = lastID, uuid.Nil, time.Unix(0, 0).UTC(), fakeStart.AddDate(100, 0, 0), 100
			case *recordsdb.ListEntriesOfRequestParams:
				p.BeforeID, p.EdgeID, p.FromAt, p.UntilAt, p.PageSize = lastID, uuid.Nil, time.Unix(0, 0).UTC(), fakeStart.AddDate(100, 0, 0), 100
			case *recordsdb.ScanEdgeParams:
				p.BeforeID, p.LowID, p.ScanSize = lastID, uuid.Nil, 100
			case *recordsdb.ScanEdgeOfTargetParams:
				p.BeforeID, p.LowID, p.ScanSize = lastID, uuid.Nil, 100
			case *recordsdb.ScanEdgeOfActorParams:
				p.BeforeID, p.LowID, p.ScanSize = lastID, uuid.Nil, 100
			case *recordsdb.ScanEdgeOfKindParams:
				p.BeforeID, p.LowID, p.ScanSize = lastID, uuid.Nil, 100
			case *recordsdb.GetEntryParams:
				p.FromAt, p.UntilAt = time.Unix(0, 0).UTC(), fakeStart.AddDate(100, 0, 0)
			}
		},
	})
}

var lastID = uuid.MustParse("ffffffff-ffff-ffff-ffff-ffffffffffff")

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
