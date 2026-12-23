package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/tools/go/packages"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// The loader parses under the same limit it type-checks under, so files parsed one at a time show that packages are checked one at
// a time. Run without the arch gate's one processor (make arch), the files of these packages are parsed side by side and the
// go/types race comes back.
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
			if err := wait.For(t.Context(), "so that a second parse, were there one, would overlap this one", 5*time.Millisecond); err != nil {
				return nil, err
			}
			return parser.ParseFile(fset, filename, src, parser.SkipObjectResolution)
		},
	}
	pkgs, err := packages.Load(cfg, "./tools/...")
	if err != nil || len(pkgs) < 2 {
		t.Fatalf("loaded %d packages: %v", len(pkgs), err)
	}
	if got := most.Load(); got != 1 {
		t.Fatalf("%d files were parsed at once, want 1: the tests of this package run through make arch", got)
	}
}
