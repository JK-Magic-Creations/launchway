package archtest

import (
	"fmt"
	"go/ast"
	"go/build/constraint"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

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

// isQueryPackage says whether a package holds the generated queries of a module: one under the module whose name ends in db.
func isQueryPackage(module, pkg string) bool {
	return moduleOf(module, pkg) != "" && strings.HasSuffix(pkg, "db")
}

// exampleModule says whether a package is one of the example module's.
func exampleModule(module, pkg string) bool {
	for _, dir := range exampleModuleDirs() {
		if within(pkg, module+"/"+dir) {
			return true
		}
	}
	return false
}

// importRule says which packages must never be reached, directly or through other packages.
type importRule struct {
	// from selects the packages the rule is about; bad says which package from them must not reach.
	from func(pkg string) bool
	bad  func(from, to string) bool
	msg  string
	// productionOnly judges only the packages as they are built, without their test files.
	productionOnly bool
	// direct judges only what a package imports itself, not what it reaches through others.
	direct bool
}

func importRules(module string) []importRule {
	in := func(dir string) func(string) bool {
		return func(p string) bool { return within(p, module+"/"+dir) }
	}
	anyPkg := func(string) bool { return true }
	product := func(p string) bool { return in("kernel")(p) || in("modules")(p) || in("cmd")(p) }
	return []importRule{
		{anyPkg, func(_, to string) bool { return in("cmd")(to) }, "nothing imports a command", false, false},
		{in("kernel"), func(_, to string) bool { return in("modules")(to) }, "the kernel never imports a module", false, false},
		{func(p string) bool { return moduleOf(module, p) != "" },
			func(from, to string) bool {
				return moduleOf(module, to) != "" && moduleOf(module, from) != moduleOf(module, to)
			},
			"a module never imports another module", false, false},
		{product, func(_, to string) bool { return in("tools")(to) }, "product code never imports the tools", false, false},
		// The helpers' own packages (the helper, its fixtures, the wall suite and their generated queries) import one another;
		// everything outside them reaches the helpers from test files only.
		{func(p string) bool { return !in("internal/testlib")(p) }, func(_, to string) bool { return in("internal/testlib")(to) },
			"test helpers are for test files only", true, false},
		{func(p string) bool { return moduleOf(module, p) != "" }, func(_, to string) bool { return in("kernel/data")(to) },
			"a module gets its transactions from the tenancy part, never from the data layer's pool", false, true},
		{func(p string) bool { return moduleOf(module, p) != "" },
			func(_, to string) bool { return in("kernel")(to) && !moduleSurfaceHas(module, to) },
			"a module imports only the kernel's surface for modules: the parts that run its work for it and hold it to the rules", false, true},
		// The example module the kernel's tests use lives with the test helpers, and its tests are the kernel's (they make a cell,
		// keys and a queue): its code, not its tests, is held to a module's imports.
		{func(p string) bool { return exampleModule(module, p) },
			func(_, to string) bool { return in("kernel")(to) && !moduleSurfaceHas(module, to) },
			"the example module imports only the kernel's surface for modules, as a module does", true, true},
		// The test helpers' call tables run every query of every module, so they are the one reader from outside.
		{func(p string) bool { return !in("internal/testlib")(p) },
			func(from, to string) bool {
				return isQueryPackage(module, to) && moduleOf(module, from) != moduleOf(module, to)
			},
			"a module's query package is its own: another part asks the module for what it needs (judged on the code as built: a test may read a module's rows, and a type alias of a query type that a module declares is not seen here)", true, true},
		{anyPkg, func(from, to string) bool { return in("kernel/data")(to) && !dataImporter(module, from) },
			"only the tenancy part, the server's wiring, the migration check and the test helpers import the data layer: everything else gets its database handle from the tenancy part", false, true},
	}
}

// dataImporters is the closed list of the places that may import the data layer (and the parts of it), relative to the
// module. Growing it is a design decision, and a test names every entry so the growth shows in review.
func dataImporters() []string {
	return []string{"kernel/data", "kernel/tenancy", "cmd/server", "tools/migcheck", "internal/testlib"}
}

// moduleSurface is the closed list of the kernel packages a module may import, relative to the module: the manifest and its
// start (kernel/module), the unit of work (kernel/work), the parts whose functions take a unit or declare what a module
// contributes (kernel/api, kernel/jobs, kernel/blob, kernel/records/entry), the transaction type and its errors
// (kernel/tenancy, whose raw door rule org-door keeps from modules) and the home packages every program uses. A part of the
// kernel that names any Organization (kernel/tenancy/admin), runs the queue (kernel/jobs/operate), writes the ledger
// (kernel/records), holds the keys (kernel/crypt) or reaches the database (kernel/data) is not on it. Growing it is a design
// decision, and a test names every entry so the growth shows in review. kernel/keys is on it as the surface for references to
// secrets and credentials (where a key is kept, who may use it, and how it is rotated), so every module shares one reference type
// instead of inventing its own. kernel/access/stationrule is on it because a pipeline file names a pool
// and labels, and must be checked by the very patterns the kernel holds them to: the package is constants and matches, with no state.
func moduleSurface() []string {
	return []string{"kernel/module", "kernel/work", "kernel/api", "kernel/jobs", "kernel/blob", "kernel/projects", "kernel/access/stations", "kernel/access/stationrule", "kernel/records/entry", "kernel/tenancy",
		"kernel/clock", "kernel/wait", "kernel/spawn", "kernel/invariant", "kernel/httpclient", "kernel/expression", "kernel/keys", "kernel/credshape", "kernel/pattern", "kernel/semver"}
}

// moduleSurfaceHas says whether a package is on the surface: exactly one of the listed packages, never one under it.
func moduleSurfaceHas(module, pkg string) bool {
	return slices.Contains(moduleSurface(), strings.TrimPrefix(pkg, module+"/"))
}

func dataImporter(module, from string) bool {
	if exampleModule(module, from) {
		return false
	}
	for _, d := range dataImporters() {
		if within(from, module+"/"+d) {
			return true
		}
	}
	return false
}

// importViolations checks the layer rules over the whole in-repository import graph: the kernel never
// reaches a module, a module never reaches another module, nothing reaches a command, product code never
// reaches the tools, and only tests reach the test helpers. "Reaches" means through any chain of imports.
func importViolations(module string, pkgs []listedPackage) []string {
	all, prod := map[string][]string{}, map[string][]string{}
	for _, p := range pkgs {
		for _, imp := range p.Imports {
			if !within(imp, module) {
				continue
			}
			all[p.ImportPath] = append(all[p.ImportPath], imp)
			if !p.IsTestVariant {
				prod[p.ImportPath] = append(prod[p.ImportPath], imp)
			}
		}
	}
	var out []string
	for _, rule := range importRules(module) {
		graph := all
		if rule.productionOnly {
			graph = prod
		}
		for _, from := range sortedKeys(graph) {
			if rule.from(from) {
				out = append(out, reachViolations(graph, from, rule)...)
			}
		}
	}
	return out
}

func sortedKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// reachViolations walks the imports from one package and reports each package the rule forbids, with the
// chain that leads to it. The walk does not go on past a forbidden package.
func reachViolations(graph map[string][]string, from string, rule importRule) []string {
	var out []string
	parent := map[string]string{from: ""}
	queue := []string{from}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, next := range graph[cur] {
			if _, seen := parent[next]; seen {
				continue
			}
			parent[next] = cur
			if rule.bad(from, next) {
				out = append(out, fmt.Sprintf("%s imports %s: %s", from, chain(parent, next), rule.msg))
				continue
			}
			if !rule.direct {
				queue = append(queue, next)
			}
		}
	}
	return out
}

// chain writes the path to a package as "last" for a direct import and "last (through a, b)" for a longer one.
func chain(parent map[string]string, last string) string {
	var via []string
	for p := parent[last]; parent[p] != ""; p = parent[p] {
		via = append([]string{p}, via...)
	}
	if len(via) == 0 {
		return last
	}
	return last + " (through " + strings.Join(via, ", ") + ")"
}

// layerFindings requires every package to sit in a known layer.
func layerFindings(s *scanned, layers []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range s.pkgs {
		if seen[p.ImportPath] {
			continue
		}
		seen[p.ImportPath] = true
		rel := strings.TrimPrefix(p.ImportPath, s.module+"/")
		if !slices.ContainsFunc(layers, func(l string) bool { return within(rel, l) }) {
			out = append(out, fmt.Sprintf("%s: not in a known layer (%s)", p.ImportPath, strings.Join(layers, ", ")))
		}
	}
	return out
}

var buildTags = regexp.MustCompile(`^go1\.\d+$`)

// allowedTag says whether a build constraint may name the tag: an operating system, an architecture,
// unix, a Go release, runtime, or scale (in the graph's own directory only). Anything else (cgo, ignore, a custom tag) makes a file
// invisible to some builds.
// runtime: the file builds only where a container runtime is provided to the tests (the default and CI lanes build without it, so the
// tests that need real containers are compiled in no lane that lacks one).
// scale: the file builds only when a run asks for it (-tags scale): the tests of the graph at five million edges, which fill a database
// of several gigabytes, are in no ordinary lane. A file elsewhere that names it is refused: it would be built by no lane at all.
func allowedTag(rel, tag string) bool {
	if tag == "scale" {
		return scaleHome(rel)
	}
	if tag == "unix" || tag == "runtime" || buildTags.MatchString(tag) {
		return true
	}
	for _, p := range platforms {
		if goos, goarch, _ := strings.Cut(p, "/"); tag == goos || tag == goarch {
			return true
		}
	}
	return false
}

// scaleHome says whether a file is in the one directory whose files may carry the scale tag.
func scaleHome(rel string) bool { return path0(rel) == "kernel/records/graph" }

// constraintFindings reports build constraints outside the allowed set, and the files no platform builds
// (never), which no gate would otherwise see.
func constraintFindings(s *scanned, never []string) []string {
	var out []string
	for _, rel := range never {
		out = append(out, rel+": the build constraint fits no platform: the file is never built, so no gate sees it")
	}
	for _, src := range s.sources {
		out = append(out, fileConstraintFindings(src)...)
	}
	for _, src := range s.sources {
		for _, spec := range src.file.Imports {
			if p := importPath(spec); slices.Contains(strings.Split(p, "/"), "testdata") {
				out = append(out, fmt.Sprintf("%s: imports %s: testdata is not code to import", src.rel, p))
			}
		}
	}
	return out
}

func fileConstraintFindings(src *source) []string {
	var out []string
	for _, group := range src.file.Comments {
		if group.Pos() >= src.file.Package {
			break
		}
		for _, c := range group.List {
			out = append(out, lineConstraintFindings(src.rel, c)...)
		}
	}
	return out
}

func lineConstraintFindings(rel string, c *ast.Comment) []string {
	if !constraint.IsGoBuild(c.Text) && !constraint.IsPlusBuild(c.Text) {
		return nil
	}
	if constraint.IsPlusBuild(c.Text) {
		return []string{rel + ": a // +build line: use only //go:build, which this repository's Go version reads"}
	}
	expr, err := constraint.Parse(c.Text)
	if err != nil {
		return []string{rel + ": a build constraint that does not parse: " + report.Text(err)}
	}
	var out []string
	expr.Eval(func(tag string) bool {
		if !allowedTag(rel, tag) {
			out = append(out, fmt.Sprintf("%s: build tag %q: only operating systems, architectures, unix, runtime, go1.N and (in kernel/records/graph) scale may constrain a file", rel, tag))
		}
		return false
	})
	return out
}

func TestImportRulesHoldInRepository(t *testing.T) {
	root := testlib.Root(t)
	s, err := scanTree(root, repoRuleFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.pkgs) < 10 {
		t.Fatalf("only %d packages found: the rule would pass by seeing nothing", len(s.pkgs))
	}
	for _, v := range append(slices.Clone(s.layout), importViolations(s.module, s.pkgs)...) {
		t.Error(v)
	}
}

const pkgHeader = "package p\n\nimport _ \"%s\"\n"

func imports(path string) string { return fmt.Sprintf(pkgHeader, path) }

const fx = "example.test/fx"

type treeFixture struct {
	name  string
	files map[string]string
	want  string // text expected in a finding; empty means none
}

var importFixtures = []treeFixture{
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
	{"product imports a part of the test helpers", map[string]string{
		"kernel/a/a.go": imports(fx + "/internal/testlib/wall"), "internal/testlib/wall/w.go": "package wall\n"},
		"test helpers are for test files only"},
	{"a tool imports a part of the test helpers", map[string]string{
		"tools/t/t.go": imports(fx + "/internal/testlib/fixture/fixturedb"), "internal/testlib/fixture/fixturedb/d.go": "package fixturedb\n"},
		"test helpers are for test files only"},
	{"product reaches a part of the test helpers through a library", map[string]string{
		"kernel/a/a.go": imports(fx + "/tools/x"), "tools/x/x.go": imports(fx + "/internal/testlib/wall"), "internal/testlib/wall/w.go": "package wall\n"},
		"test helpers are for test files only"},
	{"kernel test imports module", map[string]string{
		"kernel/a/a.go": "package a\n", "kernel/a/a_test.go": imports(fx + "/modules/m"), "modules/m/m.go": "package m\n"},
		"the kernel never imports a module"},
	{"kernel reaches a module through another layer", map[string]string{
		"kernel/a/a.go": imports(fx + "/tools/x"), "tools/x/x.go": imports(fx + "/modules/m"), "modules/m/m.go": "package m\n"},
		"modules/m (through " + fx + "/tools/x)"},
	{"module reaches another module through a test helper", map[string]string{
		"modules/m/a.go": imports(fx + "/tools/x"), "tools/x/x.go": imports(fx + "/modules/n"), "modules/n/n.go": "package n\n"},
		"a module never imports another module"},
	{"product reaches test helpers through a library", map[string]string{
		"kernel/a/a.go": imports(fx + "/tools/x"), "tools/x/x.go": imports(fx + "/internal/testlib"), "internal/testlib/t.go": "package testlib\n"},
		"test helpers are for test files only"},
	{"a package in no layer", map[string]string{"pkg/p/p.go": "package p\n"}, "not in a known layer"},
	{"a package at the root of the module", map[string]string{"r.go": "package r\n"}, "not in a known layer"},
	{"the server's wiring imports a module's query package", map[string]string{
		"cmd/server/main.go": "package main\n\nimport _ \"" + fx + "/modules/m/mdb\"\n\nfunc main() {}\n", "modules/m/mdb/d.go": "package mdb\n"},
		"a module's query package is its own"},
	{"a module imports its own query package", map[string]string{
		"modules/m/a.go": imports(fx + "/modules/m/mdb"), "modules/m/mdb/d.go": "package mdb\n"},
		""},
	{"module imports the data layer", map[string]string{
		"modules/m/a.go": imports(fx + "/kernel/data"), "kernel/data/d.go": "package data\n"},
		"never from the data layer's pool"},
	{"module imports a part of the data layer", map[string]string{
		"modules/m/a.go": imports(fx + "/kernel/data/setup"), "kernel/data/setup/s.go": "package setup\n"},
		"never from the data layer's pool"},
	{"another kernel part imports the data layer", map[string]string{
		"kernel/events/e.go": imports(fx + "/kernel/data"), "kernel/data/d.go": "package data\n"},
		"only the tenancy part"},
	{"an internal package imports the data layer", map[string]string{
		"internal/other/o.go": imports(fx + "/kernel/data/setup"), "kernel/data/setup/s.go": "package setup\n"},
		"only the tenancy part"},
	{"a tool other than the migration check imports the data layer", map[string]string{
		"tools/other/o.go": imports(fx + "/kernel/data"), "kernel/data/d.go": "package data\n"},
		"only the tenancy part"},
	{"the server's wiring imports the data layer", map[string]string{
		"cmd/server/main.go": "package main\n\nimport _ \"" + fx + "/kernel/data\"\n\nfunc main() {}\n", "kernel/data/d.go": "package data\n"},
		""},
	{"another command imports the data layer", map[string]string{
		"cmd/other/main.go": "package main\n\nimport _ \"" + fx + "/kernel/data\"\n\nfunc main() {}\n", "kernel/data/d.go": "package data\n"},
		"only the tenancy part"},
	{"the migration check imports the data layer", map[string]string{
		"tools/migcheck/m.go": imports(fx + "/kernel/data"), "kernel/data/d.go": "package data\n"},
		""},
	{"the data layer imports its own parts", map[string]string{
		"kernel/data/d.go": imports(fx + "/kernel/data/setup"), "kernel/data/setup/s.go": "package setup\n"},
		""},
	{"tenancy imports the data layer", map[string]string{
		"kernel/tenancy/t.go": imports(fx + "/kernel/data"), "kernel/data/d.go": "package data\n"},
		""},
	{"a part that reaches the data layer only through the tenancy part", map[string]string{
		"kernel/events/e.go": imports(fx + "/kernel/tenancy"), "kernel/tenancy/t.go": imports(fx + "/kernel/data"), "kernel/data/d.go": "package data\n"},
		""},
	{"module imports the unit of work and itself", map[string]string{
		"modules/m/a.go": imports(fx + "/kernel/work"), "modules/m/b/b.go": imports(fx + "/modules/m"),
		"kernel/work/w.go": "package work\n"},
		""},
	{"module imports a kernel part off its surface", map[string]string{
		"modules/m/a.go": imports(fx + "/kernel/k"), "kernel/k/k.go": "package k\n"},
		"a module imports only the kernel's surface"},
	{"module imports the operator's part of the jobs", map[string]string{
		"modules/m/a.go": imports(fx + "/kernel/jobs/operate"), "kernel/jobs/operate/o.go": "package operate\n"},
		"a module imports only the kernel's surface"},
	{"module's test imports the ledger's writer", map[string]string{
		"modules/m/m.go": "package m\n", "modules/m/m_test.go": imports(fx + "/kernel/records"), "kernel/records/r.go": "package records\n"},
		"a module imports only the kernel's surface"},
	{"module reaches a kernel part off its surface through one on it", map[string]string{
		"modules/m/a.go": imports(fx + "/kernel/work"), "kernel/work/w.go": imports(fx + "/kernel/records"), "kernel/records/r.go": "package records\n"},
		""},
	{"the parts of the test helpers import the helper and their generated queries", map[string]string{
		"internal/testlib/wall/w.go": imports(fx + "/internal/testlib"), "internal/testlib/t.go": "package testlib\n"},
		""},
	{"a part of the test helpers imports its generated queries", map[string]string{
		"internal/testlib/wall/w.go": imports(fx + "/internal/testlib/wall/walldb"), "internal/testlib/wall/walldb/q.go": "package walldb\n"},
		""},
	{"a test of a kernel part imports a part of the test helpers", map[string]string{
		"kernel/a/a.go": "package a\n", "kernel/a/a_test.go": imports(fx + "/internal/testlib/wall"),
		"internal/testlib/wall/w.go": "package wall\n"},
		""},
	{"test imports test helpers", map[string]string{
		"kernel/a/a.go": "package a\n", "kernel/a/a_test.go": imports(fx + "/internal/testlib"),
		"internal/testlib/t.go": "package testlib\n"},
		""},
	{"product imports the helper that says who is acting", map[string]string{
		"kernel/a/a.go": imports(fx + "/internal/testlib/actortest"), "internal/testlib/actortest/a.go": "package actortest\n"},
		"test helpers are for test files only"},
	{"a test imports the helper that says who is acting", map[string]string{
		"kernel/a/a.go": "package a\n", "kernel/a/a_test.go": imports(fx + "/internal/testlib/actortest"),
		"internal/testlib/actortest/a.go": "package actortest\n"},
		""}, // A module's call table of the wall suite is written under the test helpers (tools/walltable), so the module's own code can
	// never import it and only its tests do.
	{"a module's code imports its call table of the wall suite", map[string]string{
		"modules/notes/n.go": imports(fx + "/internal/testlib/modulecalls/notes/notesdbcalls"),
		"internal/testlib/modulecalls/notes/notesdbcalls/calls.go": "package notesdbcalls\n"},
		"test helpers are for test files only"},
	{"a module's test imports its call table of the wall suite", map[string]string{
		"modules/notes/n.go": "package notes\n", "modules/notes/n_test.go": imports(fx + "/internal/testlib/modulecalls/notes/notesdbcalls"),
		"internal/testlib/modulecalls/notes/notesdbcalls/calls.go": "package notesdbcalls\n"},
		""},
}

var fixtureRules = ruleFile{CoverageFloor: 80, Licenses: []string{"MIT"}, Layers: []string{"kernel", "modules", "cmd", "tools", "internal/testlib"}}

// treeFindings runs the layout and import checks on a fixture tree.
func treeFindings(t *testing.T, files map[string]string) string {
	t.Helper()
	s, err := scanTree(writeTree(t, files), fixtureRules)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(append(slices.Clone(s.layout), importViolations(s.module, s.pkgs)...), "\n")
}

func runTreeFixtures(t *testing.T, cases []treeFixture) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := treeFindings(t, c.files)
			if c.want == "" && got != "" {
				t.Fatalf("a compliant tree was refused:\n%s", got)
			}
			if !strings.Contains(got, c.want) {
				t.Fatalf("expected a finding containing %q, got:\n%s", c.want, got)
			}
		})
	}
}

func TestImportRulesRefuseViolations(t *testing.T) { runTreeFixtures(t, importFixtures) }

func TestAModulesSurfaceIsExactlyThese(t *testing.T) {
	want := "kernel/module kernel/work kernel/api kernel/jobs kernel/blob kernel/projects kernel/access/stations kernel/access/stationrule kernel/records/entry kernel/tenancy kernel/clock kernel/wait kernel/spawn kernel/invariant kernel/httpclient kernel/expression kernel/keys kernel/credshape kernel/pattern kernel/semver"
	if got := strings.Join(moduleSurface(), " "); got != want {
		t.Fatalf("the kernel packages a module may import changed: %q, was %q: a change here is a design decision", got, want)
	}
}

func TestTheDataLayerHasExactlyTheseImporters(t *testing.T) {
	want := "kernel/data kernel/tenancy cmd/server tools/migcheck internal/testlib"
	if got := strings.Join(dataImporters(), " "); got != want {
		t.Fatalf("the list of packages that may import the data layer changed: %q, was %q: a change here is a design decision", got, want)
	}
}
