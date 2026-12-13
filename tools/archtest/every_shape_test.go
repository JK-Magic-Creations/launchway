package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// The periodic primitive of the waiting part must have a shape that cannot express a retry: the function it runs returns nothing
// (so it cannot ask to be run again or report that it failed) and the period is one value (so there is no back-off). If either
// changed, wait.Every would be a second retry loop that the rule about retries does not see.
func TestEveryCannotExpressARetry(t *testing.T) {
	root := testlib.Root(t)
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, "kernel", "wait", "every.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || (fn.Name.Name != "Every" && fn.Name.Name != "EveryOn") {
			continue
		}
		found++
		params := fn.Type.Params.List
		last, isFunc := params[len(params)-1].Type.(*ast.FuncType)
		if !isFunc {
			t.Errorf("%s: the last parameter is not the function it runs", fn.Name.Name)
			continue
		}
		if last.Results != nil && len(last.Results.List) > 0 {
			t.Errorf("%s: the function it runs returns a result, which is a way to ask for another try", fn.Name.Name)
		}
		duration := 0
		for _, p := range params {
			if sel, isSel := p.Type.(*ast.SelectorExpr); isSel && sel.Sel.Name == "Duration" {
				duration += max(len(p.Names), 1)
			}
		}
		if duration != 1 {
			t.Errorf("%s takes %d durations, want exactly the one fixed period", fn.Name.Name, duration)
		}
	}
	if found != 2 {
		t.Errorf("found %d of Every and EveryOn in kernel/wait/every.go, want 2", found)
	}
}
