package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/tools/go/packages"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// The loader parses under the same limit it type-checks under, so files parsed one at a time show that packages are checked one at
// a time. Without package onechecker the files of these packages are parsed side by side and the go/types race comes back.
func TestPackagesAreTypeCheckedOneAtATime(t *testing.T) {
	root := testlib.Root(t)
	var running, most atomic.Int32
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedSyntax | packages.NeedTypes,
		Dir:  root,
		Env:  testlib.Env(root),
		ParseFile: func(fset *token.FileSet, filename string, src []byte) (*ast.File, error) {
			now := running.Add(1)
			defer running.Add(-1)
			for swapped := false; !swapped; {
				old := most.Load()
				swapped = now <= old || most.CompareAndSwap(old, now)
			}
			time.Sleep(5 * time.Millisecond)
			return parser.ParseFile(fset, filename, src, parser.SkipObjectResolution)
		},
	}
	pkgs, err := packages.Load(cfg, "./tools/...")
	if err != nil || len(pkgs) < 2 {
		t.Fatalf("loaded %d packages: %v", len(pkgs), err)
	}
	if got := most.Load(); got != 1 {
		t.Fatalf("%d files were parsed at once, want 1", got)
	}
	if runtime.NumCPU() > 1 && runtime.GOMAXPROCS(0) == 1 {
		t.Error("the tests run on one processor: Restore did not give the parallelism back")
	}
}
