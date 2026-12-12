package operate

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func TestTheWallSuitePassesTheJobTable(t *testing.T) {
	wall.Run(t, wall.Module[jobsdb.Queries]{
		Name:   "kernel",
		Tables: []string{"jobs"},
		New:    func(tx tenancy.Tx) *jobsdb.Queries { return jobsdb.New(tx) },
		Calls:  jobsCalls(),
		Seed: func(ctx context.Context, q *jobsdb.Queries, org uuid.UUID, tag string) error {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			_, err = q.InsertJob(ctx, insertParams(org, id, tag))
			return err
		},
		Tune: func(_ string, params any) {
			switch p := params.(type) {
			case *jobsdb.InsertJobParams:
				p.Topic, p.PayloadVersion, p.MaxAttempts, p.TimeoutMs = "probe", 1, 1, 1000
			case *jobsdb.InsertJobsParams:
				p.Topic, p.PayloadVersion, p.MaxAttempts, p.TimeoutMs = "probe", 1, 1, 1000
				p.Ids, p.PayloadsSealed = []uuid.UUID{uuid.New()}, crypt.SealedBytes([]crypt.Sealed{crypttest.Envelope()})
			}
		},
	})
}

// insertParams is a valid job for the wall suite to write.
func insertParams(org, id uuid.UUID, topic string) jobsdb.InsertJobParams {
	return jobsdb.InsertJobParams{OrgID: org, ID: id, Topic: topic, PayloadVersion: 1, PayloadSealed: crypttest.Envelope(), MaxAttempts: 1, TimeoutMs: 1000}
}

// The call table is written by a tool in the places that have a package to put it in; here it is kept by hand, so a query
// added to the package and left out of the table would go unproved. This test reads the package and says so.
func TestTheCallTableNamesEveryQuery(t *testing.T) {
	files, err := os.ReadDir("../internal/jobsdb")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var methods []string
	for _, entry := range files {
		if !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		f, perr := parser.ParseFile(fset, "../internal/jobsdb/"+entry.Name(), nil, 0)
		if perr != nil {
			t.Fatal(perr)
		}
		methods = append(methods, queryMethods(f)...)
	}
	var named []string
	for _, c := range jobsCalls().Calls {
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
