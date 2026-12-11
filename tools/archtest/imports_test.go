package archtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// listedPackage is the part of `go list -json` the import rules read.
type listedPackage struct {
	ImportPath   string
	Imports      []string
	TestImports  []string
	XTestImports []string
}

// listPackages returns the module path and every package of the module in dir.
func listPackages(t *testing.T, dir string) (string, []listedPackage) {
	t.Helper()
	goTool := testlib.NeedTool(t, "go")
	env := testlib.Env(testlib.Root(t))
	modCmd := exec.Command(goTool, "list", "-m")
	modCmd.Dir, modCmd.Env = dir, env
	module, err := modCmd.Output()
	if err != nil {
		t.Fatalf("go list -m: %v", err)
	}
	listCmd := exec.Command(goTool, "list", "-e", "-json", "./...")
	listCmd.Dir, listCmd.Env = dir, env
	out, err := listCmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	var pkgs []listedPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p listedPackage
		if err := dec.Decode(&p); err != nil {
			t.Fatalf("decode go list: %v", err)
		}
		pkgs = append(pkgs, p)
	}
	return strings.TrimSpace(string(module)), pkgs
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
		all := append(append(append([]string{}, p.Imports...), p.TestImports...), p.XTestImports...)
		for _, imp := range all {
			if msg := layerViolation(module, p.ImportPath, imp); msg != "" {
				out = append(out, fmt.Sprintf("%s imports %s: %s", p.ImportPath, imp, msg))
			}
		}
		for _, imp := range p.Imports {
			if within(imp, module+"/internal/testlib") {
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
