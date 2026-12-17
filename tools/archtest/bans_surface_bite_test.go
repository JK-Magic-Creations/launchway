package archtest

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// surfaceFixture is a tree with the shapes a module could reach the raw door through: the Scope type (an alias of the tenancy
// part's internal one), the raw door and the context that names an Organization, a recorder with a door of its own, the Scope of
// a job's reference, and the forms of the kernel's parts that take a Scope beside those that take the unit.
var surfaceFixture = overlay(tenancyFixture, map[string]string{
	"kernel/tenancy/internal/core/c.go": "package core\n\ntype Scope struct{ id int }\n\ntype Options struct{}\n\ntype Tx interface{ Exec() }\n",
	"kernel/tenancy/t.go": "package tenancy\n\nimport (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy/internal/core\"\n)\n\n" +
		"type Scope = core.Scope\n\ntype Options = core.Options\n\ntype Tx = core.Tx\n\n" +
		"func InOrg(ctx context.Context, s Scope, o Options, fn func(context.Context, Tx) error) error { return nil }\n\n" +
		"func WithScope(ctx context.Context, s Scope) context.Context { return ctx }\n\nfunc IsNoRows(err error) bool { return false }\n\n" +
		"func OrganizationIDFromContext() {}\n\n" +
		"func ModuleSetting(ctx context.Context, tx Tx, s Scope, module, name string) (string, bool, error) { return \"\", false, nil }\n",
	"kernel/records/entry/e.go": "package entry\n\nimport (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy\"\n)\n\n" +
		"type Entry struct{}\n\ntype MemoryRecorder struct{}\n\nfunc Memory() *MemoryRecorder { return nil }\n\n" +
		"func (*MemoryRecorder) InOrg(ctx context.Context, s tenancy.Scope, o tenancy.Options, fn func(context.Context, tenancy.Tx) error) error { return nil }\n",
	"kernel/work/w.go": "package work\n\nimport (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy\"\n)\n\n" +
		"type Unit struct{ scope tenancy.Scope }\n\nfunc (*Unit) Organization() int { return 0 }\n\nfunc (*Unit) Tx() tenancy.Tx { return nil }\n\n" +
		"func AfterCommit(u *Unit, fn func()) error { return nil }\n\n" +
		"type Kernel struct {\n\tScope tenancy.Scope\n\tTx    tenancy.Tx\n}\n\nfunc KernelOf(ctx context.Context, u *Unit) (Kernel, error) { return Kernel{}, nil }\n\n" +
		"type Ref struct{ scope tenancy.Scope }\n\nfunc (r Ref) Scope() tenancy.Scope { return r.scope }\n\nfunc (Ref) Kind() string { return \"\" }\n\n" +
		"func RefScope(r Ref) tenancy.Scope { return r.scope }\n\n" +
		"func OrganizationSetting(ctx context.Context, u *Unit, name string) (string, bool, error) { return \"\", false, nil }\n",
	"kernel/module/m.go": "package module\n\nimport (\n\t\"context\"\n\n\t\"example.test/fx/kernel/work\"\n)\n\n" +
		"type Kit struct{}\n\ntype Settings struct{}\n\nfunc (*Kit) Settings() *Settings { return nil }\n\nfunc (*Kit) Transport() {}\n\n" +
		"func (*Settings) Int(ctx context.Context, u *work.Unit, name string) (int64, error) { return 0, nil }\n\n" +
		"type Set struct{}\n\nfunc (*Set) Settings(module string) *Settings { return nil }\n\n" +
		"func (*Set) Configure(values map[string]string) error { return nil }\n",
	"kernel/blob/b.go": "package blob\n\nimport (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy\"\n\t\"example.test/fx/kernel/work\"\n)\n\n" +
		"type Service struct{}\n\nfunc (*Service) Open(ctx context.Context, s tenancy.Scope) error { return nil }\n\n" +
		"type Units struct{}\n\nfunc (*Units) CommitIn(ctx context.Context, u *work.Unit) error { return nil }\n",
	"kernel/jobs/j.go": "package jobs\n\nimport (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy\"\n\t\"example.test/fx/kernel/work\"\n)\n\n" +
		"type Queue struct{}\n\nfunc (*Queue) Cancel(ctx context.Context, tx tenancy.Tx, s tenancy.Scope, id int) (bool, error) { return false, nil }\n\n" +
		"type Units struct{}\n\nfunc (*Units) EnqueueFor(ctx context.Context, u *work.Unit, kind string) error { return nil }\n\nfunc Enqueue(args ...any) {}\n",
	"kernel/access/stations/s.go": "package stations\n\nimport (\n\t\"context\"\n\n\t\"example.test/fx/kernel/work\"\n)\n\n" +
		"type Item struct{ Kind string }\n\ntype Units struct{}\n\n" +
		"func (*Units) EnqueueIn(ctx context.Context, u *work.Unit, it Item) (int, error) { return 0, nil }\n\n" +
		"type Queue struct{}\n\nfunc (*Queue) Enqueue(ctx context.Context, it Item) (int, error) { return 0, nil }\n",
})

// settingsUse is a file of a module that imports the kernel's module and work parts of the surface fixture and declares the code.
func settingsUse(code string) string {
	return head + "import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/module\"\n\t\"example.test/fx/kernel/work\"\n)\n\n" +
		"func uses(context.Context, *work.Unit) {}\n\n" + code + "\n"
}

// moduleUses is a file of a module that imports the kernel's parts of the surface fixture and declares the given code.
func moduleUses(code string) string {
	return head + "import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/blob\"\n\t\"example.test/fx/kernel/jobs\"\n" +
		"\t\"example.test/fx/kernel/records/entry\"\n\t\"example.test/fx/kernel/tenancy\"\n\t\"example.test/fx/kernel/work\"\n)\n\n" +
		"func uses(context.Context, *blob.Units, *jobs.Units, entry.Entry, *work.Unit) bool { return tenancy.IsNoRows(nil) }\n\n" + code + "\n"
}

// probe is the code of a module that reaches the raw door with no unit, check or entry, each way the kernel once let it: the
// recorder's own door on the Scope of a job's reference, that Scope itself, the forms that take a Scope, the context that names
// one. Every marked line must be refused.
var probe = moduleUses(`func probe(ctx context.Context, ref work.Ref, u *work.Unit, store *blob.Service, q *jobs.Queue) error {
	opened := entry.Memory().InOrg(ctx, ref.Scope(), tenancy.Options{}, func(context.Context, tenancy.Tx) error { return nil }) // refused
	scope := ref.Scope() // refused
	_ = store.Open(ctx, scope) // refused
	_, _ = q.Cancel(ctx, u.Tx(), scope, 1) // refused
	_ = tenancy.WithScope(ctx, scope) // refused
	_ = work.RefScope(ref) // refused
	return opened
}`)

// stationUse is a file of a module that imports the Stations' queue of the surface fixture and declares the code.
func stationUse(code string) string {
	return head + "import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/access/stations\"\n\t\"example.test/fx/kernel/work\"\n)\n\n" +
		code + "\n"
}

// graphFixture adds the software graph to the surface fixture: the form a kernel part writes with, which takes a transaction, a
// Scope and the name of the writer, and the form of a unit, which takes them from the unit.
var graphFixture = overlay(surfaceFixture, map[string]string{
	"kernel/records/graph/g.go": "package graph\n\nimport (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy\"\n\t\"example.test/fx/kernel/work\"\n)\n\n" +
		"type Batch struct{}\n\ntype Graph struct{}\n\n" +
		"func (*Graph) Write(ctx context.Context, tx tenancy.Tx, s tenancy.Scope, writer string, b Batch) error { return nil }\n\n" +
		"type Units struct{}\n\nfunc (*Units) WriteIn(ctx context.Context, u *work.Unit, b Batch) error { return nil }\n",
})

// graphUses is a file of a module that imports the software graph beside the surface fixture's parts, and declares the given code.
func graphUses(code string) string {
	entry := "\t\"example.test/fx/kernel/records/entry\"\n"
	return strings.Replace(moduleUses(code), entry, entry+"\t\"example.test/fx/kernel/records/graph\"\n", 1)
}

var surfaceFixtures = []dataFixture{
	tf("a module queues a Station item through its unit", "modules/m/a.go", stationUse("func f(ctx context.Context, u *work.Unit, s *stations.Units) error {\n\t_, err := s.EnqueueIn(ctx, u, stations.Item{Kind: \"m.x\"})\n\treturn err\n}"), "", surfaceFixture),
	tf("a module queues a Station item through the queue itself", "modules/m/a.go", stationUse("func f(ctx context.Context, q *stations.Queue) error {\n\t_, err := q.Enqueue(ctx, stations.Item{Kind: \"m.x\"})\n\treturn err\n}"), "module-surface", surfaceFixture),
	tf("a module writes the graph by the form of a kernel part, as another writer", "modules/m/a.go",
		graphUses("func g(ctx context.Context, gr *graph.Graph, u *work.Unit) error {\n\treturn gr.Write(ctx, u.Tx(), tenancy.Scope{}, \"other\", graph.Batch{})\n}"),
		"module-surface", graphFixture),
	tf("a module opens the recorder's door", "modules/m/a.go", moduleUses("func f(ctx context.Context) { _ = entry.Memory() }"), "module-surface", surfaceFixture),
	tf("a module reads the Scope of a job's reference", "modules/m/a.go", moduleUses("func f(r work.Ref) { _ = r.Scope() }"), "scope-type", surfaceFixture),
	tf("a module declares a Scope", "modules/m/a.go", moduleUses("func f(s tenancy.Scope) { _ = s }"), "scope-type", surfaceFixture),
	tf("a module holds a value that carries a Scope", "modules/m/a.go", moduleUses("func f(ctx context.Context, u *work.Unit) { k, _ := work.KernelOf(ctx, u); _ = k.Tx }"), "scope-type", surfaceFixture),
	tf("a module names the function of the reference's Scope", "modules/m/a.go", moduleUses("var _ = work.RefScope"), "scope-type", surfaceFixture),
	tf("a module's test reads the Scope of a job's reference", "modules/m/a_test.go", moduleUses("func f(r work.Ref) { _ = r.Scope() }"), "", surfaceFixture),
	tf("a module uses the forms that take its unit", "modules/m/a.go",
		moduleUses("func f(ctx context.Context, u *work.Unit, r work.Ref, s *blob.Units, q *jobs.Units) error {\n\t_ = u.Organization()\n\t_ = r.Kind()\n\t_ = q.EnqueueFor(ctx, u, \"m.x\")\n\treturn s.CommitIn(ctx, u)\n}"),
		"", surfaceFixture),
	tf("a module reads an Organization's setting with the kernel's own read", "modules/m/a.go",
		moduleUses("func f(ctx context.Context, u *work.Unit) { _, _, _ = work.OrganizationSetting(ctx, u, \"max\") }"), "module-surface", surfaceFixture),
	tf("a module reads a setting with the tenancy part's read", "modules/m/a.go",
		moduleUses("func f(ctx context.Context, u *work.Unit) { _, _, _ = tenancy.ModuleSetting(ctx, u.Tx(), tenancy.Scope{}, \"other\", \"max\") }"), "module-surface", surfaceFixture),
	tf("a module takes the settings of another module from the set", "modules/m/a.go",
		settingsUse("func f(s *module.Set) { _ = s.Settings(\"other\") }"), "module-surface", surfaceFixture),
	tf("a module gives the cell its values", "modules/m/a.go",
		settingsUse("func f(s *module.Set) { _ = s.Configure(nil) }"), "module-surface", surfaceFixture),
	tf("a module reads its settings through its kit and its unit", "modules/m/a.go",
		settingsUse("func f(ctx context.Context, k *module.Kit, u *work.Unit) { _, _ = k.Settings().Int(ctx, u, \"max\") }"), "", surfaceFixture),
	tf("a module declares a raw transport through its kit", "modules/m/a.go",
		settingsUse("func f(k *module.Kit) { k.Transport() }"), "", surfaceFixture),
	tf("the example module opens the recorder's door", "internal/testlib/examplemodule/a.go", moduleUses("func f() { _ = entry.Memory() }"), "module-surface", surfaceFixture),
	tf("the example module's notes read the Scope of a job's reference", "internal/testlib/wall/example/a.go", moduleUses("func f(r work.Ref) { _ = r.Scope() }"), "scope-type", surfaceFixture),
	tf("a module registers a function to run after its commit", "modules/m/a.go", moduleUses("func f(u *work.Unit) { _ = work.AfterCommit(u, func() {}) }"), "module-surface", surfaceFixture),
	tf("a kernel part registers a function to run after its commit", "kernel/jobs/a.go", moduleUses("func f(u *work.Unit) { _ = work.AfterCommit(u, func() {}) }"), "", surfaceFixture),
	tf("a kernel part reads the Scope of a job's reference", "kernel/jobs/a.go", moduleUses("func f(r work.Ref) { _ = work.RefScope(r) }"), "ref-scope", surfaceFixture),
	tf("the store of objects reads the Scope of a job's reference", "kernel/blob/a.go", moduleUses("func f(r work.Ref) { _ = work.RefScope(r) }"), "", surfaceFixture),
}

// The code a module once reached the raw door with is refused, every line of it, by the rules of the module's surface and of the
// Scope type.
func TestTheProbeOfAModuleThatOpensTheRawDoorIsRefusedOnEveryLine(t *testing.T) {
	files := map[string]string{"modules/m/probe.go": probe, "internal/testlib/testlib.go": testlibStub}
	for name, body := range surfaceFixture {
		files[name] = body
	}
	got, err := scanBans(writeTree(t, files), repoRuleFile(t))
	if err != nil {
		t.Fatal(err)
	}
	var want []int
	for i, line := range strings.Split(probe, "\n") {
		if strings.HasSuffix(line, "// refused") {
			want = append(want, i+1)
		}
	}
	for _, line := range want {
		at := fmt.Sprintf("modules/m/probe.go:%d: [", line)
		if !slices.ContainsFunc(got, func(f string) bool {
			return strings.HasPrefix(f, at+"scope-type]") || strings.HasPrefix(f, at+"module-surface]")
		}) {
			t.Errorf("line %d of the probe was not refused: %v", line, got)
		}
	}
	if len(want) != 6 {
		t.Errorf("the probe marks %d lines", len(want))
	}
}
