package archtest

import (
	"fmt"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// listedPackage is the part of a loaded package the import rules read.
type listedPackage struct {
	ImportPath string
	Imports    []string
	// IsTestVariant is true for the copy of a package that is built with its test files, and for external test packages.
	IsTestVariant bool
}

// listPackages returns the module path and every package of the module in dir, with
// its direct imports. A package with test files comes back twice, once as it is built
// and once with its tests, so the rules see test imports too.
func listPackages(t *testing.T, dir string) (string, []listedPackage) {
	t.Helper()
	cfg := &packages.Config{
		Mode:  packages.NeedName | packages.NeedImports | packages.NeedModule,
		Dir:   dir,
		Tests: true,
		Env:   testlib.Env(testlib.Root(t)),
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		t.Fatalf("load packages: %v", err)
	}
	module := ""
	var out []listedPackage
	for _, p := range pkgs {
		if strings.HasSuffix(p.ID, ".test") {
			continue // the generated test main package
		}
		if p.Module != nil {
			module = p.Module.Path
		}
		imports := make([]string, 0, len(p.Imports))
		for path := range p.Imports {
			imports = append(imports, path)
		}
		out = append(out, listedPackage{
			ImportPath:    strings.TrimSuffix(p.PkgPath, "_test"),
			Imports:       imports,
			IsTestVariant: p.ID != p.PkgPath,
		})
	}
	return module, out
}

// within reports whether path is dir or lies under it.
func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+"/")
}

// moduleOf returns the module name under modules/ that the package belongs to, or "".
func moduleOf(module, pkg string) string {
	rest, ok := strings.CutPrefix(pkg, module+"/modules/")
	if !ok {
		return ""
	}
	name, _, _ := strings.Cut(rest, "/")
	return name
}

// importViolations checks the layer rules: the kernel never imports a module, a
// module never imports another module, nothing imports a command, product code
// never imports the tools, and only tests import the test helpers.
func importViolations(module string, pkgs []listedPackage) []string {
	var out []string
	for _, p := range pkgs {
		for _, imp := range p.Imports {
			if msg := layerViolation(module, p.ImportPath, imp); msg != "" {
				out = append(out, fmt.Sprintf("%s imports %s: %s", p.ImportPath, imp, msg))
			}
		}
		for _, imp := range p.Imports {
			if !p.IsTestVariant && within(imp, module+"/internal/testlib") {
				out = append(out, fmt.Sprintf("%s imports %s: test helpers are for test files only", p.ImportPath, imp))
			}
		}
	}
	return out
}

func layerViolation(module, from, imp string) string {
	switch {
	case within(imp, module+"/cmd"):
		return "nothing imports a command"
	case within(from, module+"/kernel") && within(imp, module+"/modules"):
		return "the kernel never imports a module"
	case moduleOf(module, from) != "" && moduleOf(module, imp) != "" && moduleOf(module, from) != moduleOf(module, imp):
		return "a module never imports another module"
	case (within(from, module+"/kernel") || within(from, module+"/modules") || within(from, module+"/cmd")) && within(imp, module+"/tools"):
		return "product code never imports the tools"
	}
	return ""
}

func TestImportRulesHoldInRepository(t *testing.T) {
	module, pkgs := listPackages(t, testlib.Root(t))
	if len(pkgs) < 10 {
		t.Fatalf("only %d packages found: the rule would pass by seeing nothing", len(pkgs))
	}
	for _, v := range importViolations(module, pkgs) {
		t.Error(v)
	}
}

const pkgHeader = "package p\n\nimport _ \"%s\"\n"

func imports(path string) string { return fmt.Sprintf(pkgHeader, path) }

const fx = "example.test/fx"

var importFixtures = []struct {
	name  string
	files map[string]string
	want  string // text expected in a violation; empty means none
}{
	{"kernel imports module", map[string]string{
		"kernel/a/a.go": imports(fx + "/modules/m/internal/x"), "modules/m/internal/x/x.go": "package x\n"},
		"the kernel never imports a module"},
	{"module imports other module", map[string]string{
		"modules/m/a.go": imports(fx + "/modules/n/contract"), "modules/n/contract/c.go": "package contract\n"},
		"a module never imports another module"},
	{"anything imports cmd", map[string]string{
		"kernel/a/a.go": imports(fx + "/cmd/server"), "cmd/server/main.go": "package server\n"},
		"nothing imports a command"},
	{"product imports tools", map[string]string{
		"modules/m/a.go": imports(fx + "/tools/t"), "tools/t/t.go": "package t\n"},
		"product code never imports the tools"},
	{"product imports test helpers", map[string]string{
		"kernel/a/a.go": imports(fx + "/internal/testlib"), "internal/testlib/t.go": "package testlib\n"},
		"test helpers are for test files only"},
	{"kernel test imports module", map[string]string{
		"kernel/a/a.go": "package a\n", "kernel/a/a_test.go": imports(fx + "/modules/m"), "modules/m/m.go": "package m\n"},
		"the kernel never imports a module"},
	{"module imports kernel and itself", map[string]string{
		"modules/m/a.go": imports(fx + "/kernel/k"), "modules/m/b/b.go": imports(fx + "/modules/m"),
		"kernel/k/k.go": "package k\n"},
		""},
	{"test imports test helpers", map[string]string{
		"kernel/a/a.go": "package a\n", "kernel/a/a_test.go": imports(fx + "/internal/testlib"),
		"internal/testlib/t.go": "package testlib\n"},
		""},
}

func TestImportRulesRefuseViolations(t *testing.T) {
	for _, c := range importFixtures {
		t.Run(c.name, func(t *testing.T) {
			module, pkgs := listPackages(t, writeTree(t, c.files))
			got := strings.Join(importViolations(module, pkgs), "\n")
			if c.want == "" && got != "" {
				t.Fatalf("a compliant tree was refused:\n%s", got)
			}
			if !strings.Contains(got, c.want) {
				t.Fatalf("expected a violation containing %q, got:\n%s", c.want, got)
			}
		})
	}
}
