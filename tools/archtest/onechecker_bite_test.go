package archtest

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/tools/go/packages"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// The loader parses under the same limit it type-checks under, so files parsed one at a time show that packages are checked one at
// a time. Run without the arch gate's one processor (make arch), the files of these packages are parsed side by side and the
// go/types race comes back.
func TestPackagesAreTypeCheckedOneAtATime(t *testing.T) {
	root := testlib.Root(t)
	var overlapped atomic.Bool
	meet := make(chan struct{})
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedSyntax | packages.NeedTypes,
		Dir:  root,
		Env:  testlib.Env(root),
		ParseFile: func(fset *token.FileSet, filename string, src []byte) (*ast.File, error) {
			// A second parser, were one let in, meets the first here; alone, a parser goes on when the short time is up.
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Millisecond)
			defer cancel()
			select {
			case meet <- struct{}{}:
				overlapped.Store(true)
			case <-meet:
				overlapped.Store(true)
			case <-ctx.Done():
			}
			return parser.ParseFile(fset, filename, src, parser.SkipObjectResolution)
		},
	}
	pkgs, err := packages.Load(cfg, "./tools/...")
	if err != nil || len(pkgs) < 2 {
		t.Fatalf("loaded %d packages: %v", len(pkgs), err)
	}
	if overlapped.Load() {
		t.Fatal("two files were parsed at once: the tests of this package run through make arch")
	}
}

// Every package whose tests link the loader is run on one processor: by the arch gate, or by ONE_CHECKER_PACKAGES in the Makefile.
// One that is added to neither would meet the go/types race now and then, and one listed that no longer needs it would have the
// race detector see less of it for nothing.
func TestThePackagesThatLoadTypesAreRunOnOneProcessor(t *testing.T) {
	root := testlib.Root(t)
	const loader, module = "golang.org/x/tools/go/packages", "github.com/jk-magic-creations/launchway-kernel/"
	cfg := &packages.Config{
		Context: t.Context(), Mode: packages.NeedName | packages.NeedImports | packages.NeedDeps, Tests: true, Dir: root, Env: testlib.Env(root),
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[*packages.Package]bool{}
	var links func(p *packages.Package) bool
	links = func(p *packages.Package) bool {
		if found, ok := seen[p]; ok {
			return found
		}
		seen[p] = p.PkgPath == loader
		for _, imported := range p.Imports {
			if links(imported) {
				seen[p] = true
			}
		}
		return seen[p]
	}
	var need []string
	for _, p := range pkgs {
		if name, isTest := strings.CutSuffix(p.PkgPath, ".test"); isTest && links(p) {
			need = append(need, "./"+strings.TrimPrefix(name, module))
		}
	}
	makefile, err := fs.ReadFile(os.DirFS(root), "Makefile")
	if err != nil {
		t.Fatal(err)
	}
	var run []string
	for line := range strings.Lines(string(makefile)) {
		name, list, ok := strings.Cut(line, ":=")
		if n := strings.TrimSpace(name); ok && (n == "ARCH_PACKAGES" || n == "ONE_CHECKER_PACKAGES") {
			run = append(run, strings.Fields(list)...)
		}
	}
	// The migration check links no loader and runs with the arch gate all the same.
	run = slices.DeleteFunc(run, func(name string) bool { return name == "./tools/migcheck" })
	slices.Sort(need)
	slices.Sort(run)
	if !slices.Equal(need, run) {
		t.Errorf("the tests of these packages link the loader:\n%q\nand these are run on one processor (ARCH_PACKAGES and ONE_CHECKER_PACKAGES):\n%q", need, run)
	}
}
