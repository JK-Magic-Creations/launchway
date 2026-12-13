package api_test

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

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/apidb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The idempotency keys are the API part's own table: the wall suite runs every query of the part in the transaction of one
// Organization against the rows of the other, and none may see or change them.
func TestTheWallSuitePassesTheIdempotencyKeys(t *testing.T) {
	wallStart := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	wall.Run(t, wall.Module[apidb.Queries]{
		Name:   "kernel",
		Tables: []string{"idempotency_keys"},
		New:    func(tx tenancy.Tx) *apidb.Queries { return apidb.New(tx) },
		Calls:  apiCalls(),
		Seed: func(ctx context.Context, q *apidb.Queries, org uuid.UUID, tag string) error {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if _, err = q.ClaimKey(ctx, apidb.ClaimKeyParams{
				OrgID: org, ID: id, PrincipalRef: uuid.NewSHA1(org, []byte(tag)), IdemKey: "key-of-" + tag, Operation: "op" + tag,
				Now: wallStart, ExpiresAt: wallStart.Add(time.Hour),
			}); err != nil {
				return err
			}
			return q.CompleteKey(ctx, apidb.CompleteKeyParams{OrgID: org, ID: id, Status: 201, AnswerSealed: crypttest.Envelope()})
		},
		Tune: func(_ string, params any) {
			switch p := params.(type) {
			case *apidb.CompleteKeyParams:
				p.Status, p.AnswerSealed = 200, crypttest.Envelope()
			case *apidb.ClaimKeyParams:
				p.IdemKey, p.Operation, p.Now, p.ExpiresAt = "a-probe-key", "probe", wallStart, wallStart.Add(time.Hour)
			case *apidb.PurgeExpiredKeysParams:
				p.Now, p.Batch = wallStart.AddDate(1, 0, 0), 100
			}
		},
	})
}

// The call table is kept by hand in a test file (tools/walltable writes it only for a module's queries); this test fails when a
// query is added to the package and left out of the table.
func TestTheCallTableNamesEveryQuery(t *testing.T) {
	files, err := os.ReadDir("internal/apidb")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var methods []string
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") {
			continue
		}
		parsed, perr := parser.ParseFile(fset, "internal/apidb/"+f.Name(), nil, 0)
		if perr != nil {
			t.Fatal(perr)
		}
		methods = append(methods, queryMethods(parsed)...)
	}
	var named []string
	for _, c := range apiCalls().Calls {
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

func inOrg(t *testing.T, scope tenancy.Scope, readOnly bool, fn func(context.Context, *apidb.Queries) error) {
	t.Helper()
	err := tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: readOnly}, func(ctx context.Context, tx tenancy.Tx) error {
		return fn(ctx, apidb.New(tx))
	})
	if err != nil {
		t.Fatal(err)
	}
}
