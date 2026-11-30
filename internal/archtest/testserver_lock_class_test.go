package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// The test database helpers cannot import internal/store (the import table allows internal/testdb only internal/store/pgtest),
// so their class for the server's two-number lock is a constant of their own. This test reads it from the source and holds it
// to store.LockClassTestServer, so the registry names the class the helpers take.
func TestTestServerLockClassIsTheRegistryName(t *testing.T) {
	path := filepath.Join(repoRoot(t), "internal", "testdb", "template.go")
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, name := range vs.Names {
				if name.Name != "roleLockClass" {
					continue
				}
				found = true
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok {
					t.Fatalf("roleLockClass is not a literal")
				}
				n, err := strconv.Atoi(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				if n != store.LockClassTestServer {
					t.Errorf("internal/testdb holds the test server's lock class as %d: it must be store.LockClassTestServer (%d) in internal/store/locks.go", n, store.LockClassTestServer)
				}
			}
		}
	}
	if !found {
		t.Fatal("internal/testdb/template.go no longer declares roleLockClass: update this test with it")
	}
}
