package archtest

import (
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// judgeCommand is the package the judge in Go is built from.
const judgeCommand = "./tools/judge/cmd"

// unprotectedCode lists every package of the module, among pkgs (import paths), whose directory no protected path
// covers: a change could edit it, and its tests, at no protected path, and every later verdict would run that code.
func unprotectedCode(module string, pkgs, protected []string) []string {
	var out []string
	for _, p := range pkgs {
		rel, ok := strings.CutPrefix(p, module+"/")
		if !ok {
			continue // the standard library and the dependencies, which go.sum pins
		}
		covered := slices.ContainsFunc(protected, func(prot string) bool {
			return strings.HasSuffix(prot, "/") && strings.HasPrefix(rel+"/", prot)
		})
		if !covered {
			out = append(out, rel+" is linked into the judge ("+judgeCommand+") and no protected directory covers it: "+
				"protect the directory in quality/rules.json, or keep the judge from importing it")
		}
	}
	return out
}

func TestUnprotectedCodeNamesWhatNoProtectedDirectoryCovers(t *testing.T) {
	const m = "example.test/m"
	got := unprotectedCode(m, []string{"fmt", m + "/tools/judge/cmd", m + "/kernel/proc", m + "/kernel/procx", m + "/kernel/spawn"},
		[]string{"tools/", "kernel/proc/", "kernel/spawn/spawn_test.go"})
	want := []string{"kernel/procx is linked", "kernel/spawn is linked"}
	if len(got) != len(want) {
		t.Fatalf("got %q, want findings for %q", got, want)
	}
	for i, w := range want {
		if !strings.HasPrefix(got[i], w) {
			t.Errorf("finding %d: got %q, want it to start with %q", i, got[i], w)
		}
	}
}

// TestTheJudgeLinksOnlyProtectedCode holds the judge's whole build closure under protected directories, so a future
// import cannot bring code that a change may edit freely into the program that judges changes.
func TestTheJudgeLinksOnlyProtectedCode(t *testing.T) {
	root := testlib.Root(t)
	cfg := &packages.Config{Mode: packages.NeedName | packages.NeedImports | packages.NeedDeps, Dir: root, Env: testlib.Env(root)}
	pkgs, err := packages.Load(cfg, judgeCommand)
	if err != nil {
		t.Fatalf("load %s: %v", judgeCommand, err)
	}
	var all []string
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		for _, e := range p.Errors {
			t.Errorf("package %s: %s", p.PkgPath, e.Msg)
		}
		all = append(all, p.PkgPath)
	})
	slices.Sort(all)
	module := "github.com/jk-magic-creations/launchway-kernel"
	if !slices.Contains(all, module+"/tools/judge/cmd") {
		t.Fatalf("the judge's command is not among the loaded packages: %q", all)
	}
	for _, p := range unprotectedCode(module, all, repoRuleFile(t).Protected) {
		t.Error(p)
	}
}
