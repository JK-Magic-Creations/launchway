package archtest

import (
	"slices"
	"strings"
	"testing"
)

// dataFixtures are the fixtures of the rules that hold the database behind the data layer: SQL text, the driver, statement-running
// calls, reflection, embedded scripts and the Unbound option. `more` are the other files the fixture needs.
type dataFixture struct {
	banFixture
	more map[string]string
}

func df(name, path, src, want string, more ...map[string]string) dataFixture {
	f := dataFixture{banFixture: banFixture{name, path, head + src, want}, more: map[string]string{}}
	for _, m := range more {
		for k, v := range m {
			f.more[k] = v
		}
	}
	return f
}

// tenancyFixture is a tree with a tenancy package, so the fixtures can use what the rules about it name.
var tenancyFixture = map[string]string{
	"kernel/tenancy/t.go":           "package tenancy\n\nfunc InOrg(args ...any) {}\n\nfunc ReadOrg(args ...any) {}\n\nfunc OrganizationIDFromContext() {}\n",
	"kernel/tenancy/directory/d.go": "package directory\n\ntype Door struct{}\n\nfunc New() *Door { return nil }\n\nfunc (*Door) Write(args ...any) {}\nfunc (*Door) Touch(args ...any) {}\nfunc (*Door) Read(args ...any)  {}\nfunc (*Door) Org(args ...any)   {}\n",
	"kernel/tenancy/admin/a.go":     "package admin\n\ntype Cell struct{}\n\nfunc (*Cell) GetByID()       {}\nfunc (*Cell) BeginDeletion() {}\nfunc (*Cell) Sweep()         {}\nfunc (*Cell) List()          {}\nfunc (*Cell) SetLimit()      {}\n\nfunc New() *Cell { return nil }\n\nfunc Global(args ...any) {}\n\nfunc ReadGlobal(args ...any) {}\n\nfunc Housekeep(args ...any) {}\n\nfunc Operate(args ...any) {}\n\nfunc OrgScope() {}\n",
}

// wallFixture is a tree with the type of module migrations and the wall suite's entry points.
var wallFixture = map[string]string{
	"kernel/module/m.go":                                 "package module\n\ntype Migrations struct{ Dir string }\n",
	"internal/testlib/wall/wall.go":                      "package wall\n\nimport \"testing\"\n\ntype Module struct{ Calls any }\n\nfunc Run(t *testing.T) { t.Fatal(\"x\") }\n\nfunc Check(t *testing.T) { t.Fatal(\"x\") }\n",
	"internal/testlib/modulecalls/notes/notescalls/c.go": "package notescalls\n\nfunc Calls(...any) []any { return nil }\n",
	"modules/notes/owncalls/c.go":                        "package owncalls\n\nfunc Calls(...any) []any { return nil }\n",
}

// completeBody is the body of a completeness test that reads the queries package, reads the table and fails.
const completeBody = "files, _ := os.ReadDir(\"q\")\n\tvar m struct{ Calls []int }\n\tif len(files) != len(m.Calls) {\n\t\tt.Error(1)\n\t}"

// completeTest is a test file of a home whose one test of the table has the body.
func completeTest(body string) map[string]string {
	return map[string]string{"kernel/jobs/operate/c_test.go": head + "import (\n\t\"os\"\n\t\"testing\"\n)\n\nvar _ = os.ReadDir\n\nfunc TestTheCallTableNamesEveryQuery(t *testing.T) {\n\t" + body + "\n}\n"}
}

// entries is a test file with a hand-written call table of two entries, named A and B, that run the given functions; runA calls
// the query A and runB the query B.
func entries(a, b string) map[string]string {
	return map[string]string{"kernel/jobs/operate/e_test.go": head + "type entry struct {\n\tName string\n\tRun  func()\n}\n\ntype qs struct{}\n\nfunc (qs) A() {}\n\nfunc (qs) B() {}\n\nfunc runA() { qs{}.A() }\n\nfunc runB() { qs{}.B() }\n\nvar _ = []entry{{Name: \"A\", Run: " + a + "}, {Name: \"B\", Run: " + b + "}}\n"}
}

// migLit is a module file that makes its migrations with a literal.
var migLit = head + "import \"example.test/fx/kernel/module\"\n\nfunc f() any { return module.Migrations{Dir: \"migrations\"} }\n"

// wallTestSource is a test file of a module whose one Test function has the body.
func wallTestSource(body string) string {
	return head + "import (\n\t\"testing\"\n\n\t\"example.test/fx/internal/testlib/wall\"\n)\n\nfunc TestWall(t *testing.T) {\n\t" + body + "\n}\n"
}

func wallTest(body string) map[string]string {
	return map[string]string{"modules/notes/notes_test.go": wallTestSource(body)}
}

// wallModule is a test file that builds a wall.Module with the given fields.
func wallModule(fields string) string {
	return head + "import (\n\t\"example.test/fx/internal/testlib/wall\"\n\t\"example.test/fx/internal/testlib/modulecalls/notes/notescalls\"\n\t\"example.test/fx/modules/notes/owncalls\"\n)\n\nvar tbl = 1\n\nfunc cut(x []any) []any { return x }\n\nfunc f() any {\n\t_, _ = notescalls.Calls, owncalls.Calls\n\treturn wall.Module{" + fields + "}\n}\n"
}

func overlay(base map[string]string, more map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range more {
		out[k] = v
	}
	return out
}

func tf(name, path, src, want string, more map[string]string) dataFixture {
	return dataFixture{banFixture{name, path, src, want}, more}
}

// jobsFixture is a tree with the jobs part: the part a module uses, and the operator's part under it.
var jobsFixture = overlay(tenancyFixture, map[string]string{
	"kernel/jobs/j.go": "package jobs\n\nfunc Enqueue(args ...any) {}\n",
	"kernel/jobs/operate/o.go": "package operate\n\ntype Queue struct{}\n\ntype Running struct{}\n\ntype Registry struct{}\n\n" +
		"func NewQueue(args ...any) *Queue { return nil }\nfunc NewRegistry() *Registry { return nil }\n" +
		"func (*Queue) Start(args ...any) *Running { return nil }\nfunc (*Running) Stop(args ...any) {}\n" +
		"func (*Queue) OperatorView(args ...any) {}\nfunc (*Registry) Every(args ...any) {}\nfunc (*Registry) Singleton(args ...any) {}\n" +
		"func SweepDeletions(args ...any) {}\n",
})

// hostileModule is a module file that imports the operator's part and calls what it names.
func hostileModule(call string) string {
	return head + "import o \"example.test/fx/kernel/jobs/operate\"\n\nfunc f(q *o.Queue, r *o.Registry, run *o.Running) {\n\t" + call + "\n\t_, _, _ = q, r, run\n}\n"
}

var operateFixtures = []dataFixture{
	tf("a module that makes a queue", "modules/evil/a.go", hostileModule("o.NewQueue()"), "jobs-operate", jobsFixture),
	tf("a module that makes a registry", "modules/evil/a.go", hostileModule("o.NewRegistry()"), "jobs-operate", jobsFixture),
	tf("a module that starts the queue", "modules/evil/a.go", hostileModule("q.Start()"), "jobs-operate", jobsFixture),
	tf("a module that stops the queue", "modules/evil/a.go", hostileModule("run.Stop()"), "jobs-operate", jobsFixture),
	tf("a module that registers a schedule of the whole cell", "modules/evil/a.go", hostileModule("r.Every()"), "jobs-operate", jobsFixture),
	tf("a module that registers a singleton", "modules/evil/a.go", hostileModule("r.Singleton()"), "jobs-operate", jobsFixture),
	tf("a module that sweeps the Organizations being deleted", "modules/evil/a.go", hostileModule("o.SweepDeletions()"), "jobs-operate", jobsFixture),
	tf("a module that reads the counts of the whole cell", "modules/evil/a.go", hostileModule("q.OperatorView()"), "jobs-operate", jobsFixture),
	tf("a module that imports the operator's part for its tests", "modules/m/a_test.go", head+"import _ \"example.test/fx/kernel/jobs/operate\"\n", "jobs-operate", jobsFixture),
	tf("the request path, which has no home yet", "kernel/api/a.go", hostileModule("q.Start()"), "jobs-operate", jobsFixture),
	tf("the server's wiring starts the queue", "cmd/server/a.go", hostileModule("q.Start()"), "", jobsFixture),
	tf("the part a module uses imports the operator's part", "kernel/jobs/a.go", hostileModule("q.Start()"), "", jobsFixture),
	tf("the part a module uses reaches for the admin part", "kernel/jobs/a.go", head+"import a \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f(c *a.Cell) { c.Sweep() }\n", "tenancy-admin", jobsFixture),
	tf("a kernel part that imports the Station program", "kernel/jobs/a.go", head+"import \"example.test/fx/station/client\"\n\nfunc f() any { return client.New }\n", "station-door", jobsFixture),
	tf("the part a module uses reaches for global work", "kernel/jobs/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() { admin.Global() }\n", "global-work", jobsFixture),
	tf("the part a module uses waits and tries again", "kernel/jobs/a.go", head+"import \"example.test/fx/kernel/wait\"\n\nfunc f() { wait.Backoff() }\n", "retry-loop", overlay(jobsFixture, waitFixture)),
}

var tenancyFixtures = []dataFixture{
	tf("a method reached by a computed name in the wall suite", "internal/testlib/wall/w.go", head+"import \"reflect\"\n\nfunc f(x any) { _ = reflect.ValueOf(x).MethodByName(\"E\" + \"xec\") }\n", "reflection", nil),
	tf("global work in a module", "modules/m/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() any { return admin.Global }\n", "tenancy-admin", tenancyFixture),
	tf("a module that makes a Cell", "modules/evil/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() any { return admin.New() }\n", "tenancy-admin", tenancyFixture),
	tf("a module that opens any Organization", "modules/evil/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f(c *admin.Cell) { c.GetByID(); admin.OrgScope() }\n", "tenancy-admin", tenancyFixture),
	tf("a module that begins a deletion", "modules/evil/a.go", head+"import a \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f(c *a.Cell) { c.BeginDeletion() }\n", "tenancy-admin", tenancyFixture),
	tf("a module that sweeps", "modules/evil/a.go", head+"import a \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f(c *a.Cell) { c.Sweep() }\n", "tenancy-admin", tenancyFixture),
	tf("a module that lists the Organizations", "modules/evil/a.go", head+"import a \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f(c *a.Cell) { c.List() }\n", "tenancy-admin", tenancyFixture),
	tf("a module that raises its own limits", "modules/evil/a.go", head+"import a \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f(c *a.Cell) { c.SetLimit() }\n", "tenancy-admin", tenancyFixture),
	tf("a module that imports the admin part for its tests", "modules/m/a_test.go", head+"import _ \"example.test/fx/kernel/tenancy/admin\"\n", "tenancy-admin", tenancyFixture),
	tf("the admin part in the request path", "kernel/api/a.go", head+"import a \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f(c *a.Cell) { c.GetByID() }\n", "", tenancyFixture),
	tf("the admin part in the API part's door", "kernel/api/internal/door/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() { admin.Global() }\n", "", tenancyFixture),
	tf("the admin part in another package of the API part", "kernel/api/internal/other/a.go", head+"import a \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f(c *a.Cell) { c.GetByID() }\n", "tenancy-admin", tenancyFixture),
	tf("the admin part in the access part, which has no home yet", "kernel/access/a.go", head+"import a \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f(c *a.Cell) { c.GetByID() }\n", "tenancy-admin", tenancyFixture),
	tf("the admin part in the jobs part", "kernel/jobs/operate/a.go", head+"import a \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f(c *a.Cell) { c.Sweep() }\n", "", tenancyFixture),
	tf("the admin part in the server's wiring", "cmd/server/a.go", head+"import a \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() any { return a.New() }\n", "", tenancyFixture),
	tf("bookkeeping in the server's wiring", "cmd/server/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() { admin.Housekeep() }\n", "", tenancyFixture),
	tf("global work called in another kernel part", "kernel/events/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() { admin.Global() }\n", "tenancy-admin", tenancyFixture),
	tf("global work in the jobs part", "kernel/jobs/operate/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() { admin.Global() }\n", "", tenancyFixture),
	tf("bookkeeping in the request path is refused by the rule of global work", "kernel/api/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() { admin.Housekeep() }\n", "global-work", tenancyFixture),
	tf("bookkeeping in the jobs part", "kernel/jobs/operate/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() { admin.Housekeep() }\n", "", tenancyFixture),
	tf("the bookkeeping door's function that uses the caller's context", "kernel/jobs/operate/a.go", head+"import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy/admin\"\n)\n\nfunc f(ctx context.Context) {\n\tadmin.Housekeep(func(inner context.Context) { _, _ = ctx, inner })\n}\n", "door-context", tenancyFixture),
	tf("the kernel's own write in the request path outside its door", "kernel/api/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() { admin.Operate() }\n", "global-work", tenancyFixture),
	tf("the kernel's own write in the API part's door", "kernel/api/internal/door/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() { admin.Operate() }\n", "", tenancyFixture),
	tf("global work in the request path is refused by its own rule", "kernel/api/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() { admin.Global() }\n", "global-work", tenancyFixture),
	tf("the Organization read from the context in a module", "modules/m/a.go", head+"import \"example.test/fx/kernel/tenancy\"\n\nfunc f() any { return tenancy.OrganizationIDFromContext }\n", "scope-from-context", tenancyFixture),
	tf("the Organization read from the context for authorisation", "kernel/access/a.go", head+"import \"example.test/fx/kernel/tenancy\"\n\nfunc f() { tenancy.OrganizationIDFromContext() }\n", "scope-from-context", tenancyFixture),
	tf("the Organization read from the context for logs, which has no home yet", "kernel/observe/a.go", head+"import \"example.test/fx/kernel/tenancy\"\n\nfunc f() { tenancy.OrganizationIDFromContext() }\n", "scope-from-context", tenancyFixture),
	tf("the Organization read from the context for the audit trail, which has no home yet", "kernel/events/a.go", head+"import \"example.test/fx/kernel/tenancy\"\n\nfunc f() { tenancy.OrganizationIDFromContext() }\n", "scope-from-context", tenancyFixture),
	tf("another function of the tenancy part", "kernel/api/internal/door/a.go", head+"import \"example.test/fx/kernel/tenancy\"\n\nfunc f() { tenancy.InOrg() }\n", "", tenancyFixture),
	tf("a module that registers migrations and has no test of the wall", "modules/notes/notes.go", migLit, "wall-tested", wallFixture),
	tf("a module whose test calls wall.Run", "modules/notes/notes.go", migLit, "", overlay(wallFixture, wallTest("wall.Run(t)"))),
	tf("a module whose test only calls wall.Check", "modules/notes/notes.go", migLit, "wall-tested", overlay(wallFixture, wallTest("wall.Check(t)"))),
	tf("a module that registers migrations in a test of another package", "modules/notes/notes.go", migLit, "wall-tested",
		overlay(wallFixture, map[string]string{"modules/other/other_test.go": wallTestSource("wall.Run(t)")})),
	tf("the fixture module that leaks on purpose", "internal/testlib/wall/leaky/leaky.go", migLit, "", wallFixture),
	tf("migrations made by a variable and a field", "modules/notes/notes.go", head+"import \"example.test/fx/kernel/module\"\n\nfunc f() any {\n\tvar m module.Migrations\n\tm.Dir = \"x\"\n\treturn m\n}\n", "wall-tested", wallFixture),
	tf("migrations made through an alias", "modules/notes/notes.go", head+"import \"example.test/fx/kernel/module\"\n\ntype mig = module.Migrations\n\nfunc f() any { return mig{Dir: \"x\"} }\n", "wall-tested", wallFixture),
	tf("migrations made by a defined function's result", "modules/notes/notes.go", head+"import \"example.test/fx/kernel/module\"\n\nfunc f() (m module.Migrations) { return }\n", "wall-tested", wallFixture),
	tf("migrations made by new", "modules/notes/notes.go", head+"import \"example.test/fx/kernel/module\"\n\nfunc f() any { return new(module.Migrations) }\n", "wall-tested", wallFixture),
	tf("migrations made by a pointer literal", "modules/notes/notes.go", head+"import \"example.test/fx/kernel/module\"\n\nfunc f() any { return &module.Migrations{} }\n", "wall-tested", wallFixture),
	tf("migrations made by a function value", "modules/notes/notes.go", head+"import \"example.test/fx/kernel/module\"\n\nfunc f() any { return func() module.Migrations { return module.Migrations{} } }\n", "wall-tested", wallFixture),
	tf("wall.Run under an if", "modules/notes/notes.go", migLit, "wall-tested", overlay(wallFixture, wallTest("if t != nil {\n\t\twall.Run(t)\n\t}"))),
	tf("wall.Run in a loop", "modules/notes/notes.go", migLit, "wall-tested", overlay(wallFixture, wallTest("for range 0 {\n\t\twall.Run(t)\n\t}"))),
	tf("wall.Run in a switch", "modules/notes/notes.go", migLit, "wall-tested", overlay(wallFixture, wallTest("switch {\n\tcase false:\n\t\twall.Run(t)\n\t}"))),
	tf("wall.Run in a function literal", "modules/notes/notes.go", migLit, "wall-tested", overlay(wallFixture, wallTest("func() { wall.Run(t) }"))),
	tf("wall.Run in a subtest", "modules/notes/notes.go", migLit, "wall-tested", overlay(wallFixture, wallTest("t.Run(\"x\", func(t *testing.T) { wall.Run(t) })"))),
	tf("wall.Run after a return", "modules/notes/notes.go", migLit, "wall-tested", overlay(wallFixture, wallTest("if t == nil {\n\t\treturn\n\t}\n\twall.Run(t)"))),
	tf("wall.Run in a function that is not a test", "modules/notes/notes.go", migLit, "wall-tested",
		overlay(wallFixture, map[string]string{"modules/notes/notes_test.go": head + "import (\n\t\"testing\"\n\n\t\"example.test/fx/internal/testlib/wall\"\n)\n\nfunc helper(t *testing.T) { wall.Run(t) }\n"})),
	tf("a module's table that is the generated call", "modules/notes/m_test.go", wallModule("Calls: notescalls.Calls()"), "", wallFixture),
	tf("a module's table that is cut", "modules/m/m_test.go", wallModule("Calls: cut(notescalls.Calls())"), "wall-tested", wallFixture),
	tf("a module's table that is a variable", "modules/m/m_test.go", wallModule("Calls: tbl"), "wall-tested", wallFixture),
	tf("a module's table that is a literal", "modules/m/m_test.go", wallModule("Calls: []any{}"), "wall-tested", wallFixture),
	tf("a module's table that is a call with an argument", "modules/m/m_test.go", wallModule("Calls: notescalls.Calls(1)"), "wall-tested", wallFixture),
	tf("a module with no table", "modules/m/m_test.go", wallModule(""), "wall-tested", wallFixture),
	// The table a module's suite runs is the one the tool writes for that module, under the test helpers: a package of the module's
	// own that only has the name of one, or another module's table, is not the generated table of the module's queries.
	tf("a module's table from a calls package of its own", "modules/notes/m_test.go", wallModule("Calls: owncalls.Calls()"), "wall-tested", wallFixture),
	tf("a module's table that is another module's", "modules/other/m_test.go", wallModule("Calls: notescalls.Calls()"), "wall-tested", wallFixture),
	tf("a home whose hand-written table has no completeness test", "kernel/jobs/operate/m_test.go", wallModule("Calls: tbl"), "wall-tested", wallFixture),
	tf("a home whose hand-written table has its completeness test", "kernel/jobs/operate/m_test.go", wallModule("Calls: tbl"), "",
		overlay(wallFixture, completeTest(completeBody))),
	tf("a home whose completeness test is empty", "kernel/jobs/operate/m_test.go", wallModule("Calls: tbl"), "wall-tested",
		overlay(wallFixture, completeTest(""))),
	tf("a home whose completeness test only fails", "kernel/jobs/operate/m_test.go", wallModule("Calls: tbl"), "wall-tested",
		overlay(wallFixture, completeTest("t.Error(1)"))),
	tf("a home whose completeness test reads and never fails", "kernel/jobs/operate/m_test.go", wallModule("Calls: tbl"), "wall-tested",
		overlay(wallFixture, completeTest("files, _ := os.ReadDir(\"q\")\n\tvar m struct{ Calls []int }\n\t_ = len(files) == len(m.Calls)"))),
	tf("a home whose completeness test never reads the table", "kernel/jobs/operate/m_test.go", wallModule("Calls: tbl"), "wall-tested",
		overlay(wallFixture, completeTest("files, _ := os.ReadDir(\"q\")\n\tif len(files) != 3 {\n\t\tt.Error(1)\n\t}"))),
	tf("a home whose completeness test never reads the package", "kernel/jobs/operate/m_test.go", wallModule("Calls: tbl"), "wall-tested",
		overlay(wallFixture, completeTest("var m struct{ Calls []int }\n\tif len(m.Calls) != 3 {\n\t\tt.Error(1)\n\t}"))),
	tf("a home whose completeness test takes no T", "kernel/jobs/operate/m_test.go", wallModule("Calls: tbl"), "wall-tested",
		overlay(wallFixture, map[string]string{"kernel/jobs/operate/c_test.go": head + "func TestTheCallTableNamesEveryQuery() {}\n"})),
	tf("a home whose table entries run the queries they name", "kernel/jobs/operate/m_test.go", wallModule("Calls: tbl"), "",
		overlay(wallFixture, overlay(completeTest(completeBody), entries("runA", "runB")))),
	tf("a home whose table entry runs another query", "kernel/jobs/operate/m_test.go", wallModule("Calls: tbl"), "wall-tested",
		overlay(wallFixture, overlay(completeTest(completeBody), entries("runB", "runB")))),
	tf("a home whose table entry runs nothing of the package", "kernel/jobs/operate/m_test.go", wallModule("Calls: tbl"), "wall-tested",
		overlay(wallFixture, overlay(completeTest(completeBody), entries("missing", "runB")))),
	tf("a module's table assigned later", "modules/m/m_test.go", head+"import (\n\t\"example.test/fx/internal/testlib/wall\"\n\t\"example.test/fx/modules/notes/notescalls\"\n)\n\nfunc f() {\n\tvar m wall.Module\n\tm.Calls = notescalls.Calls()[:0]\n}\n", "wall-tested", wallFixture),
	tf("a module's table assigned from the generated call", "modules/notes/m_test.go", head+"import (\n\t\"example.test/fx/internal/testlib/wall\"\n\t\"example.test/fx/internal/testlib/modulecalls/notes/notescalls\"\n)\n\nfunc f() {\n\tvar m wall.Module\n\tm.Calls = notescalls.Calls()\n}\n", "", wallFixture),
	tf("a door's function that uses the caller's context", "kernel/api/internal/door/a.go", head+"import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy\"\n)\n\nfunc f(ctx context.Context) {\n\ttenancy.InOrg(func(inner context.Context) { _, _ = ctx, inner })\n}\n", "door-context", tenancyFixture),
	tf("a door's function that makes a root context", "kernel/api/internal/door/a.go", head+"import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy\"\n)\n\nfunc f() {\n\ttenancy.InOrg(func(inner context.Context) { _, _ = context.Background(), inner })\n}\n", "door-context", tenancyFixture),
	tf("a door's function that makes a todo context", "kernel/api/internal/door/a.go", head+"import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy\"\n)\n\nfunc f() {\n\ttenancy.InOrg(func(inner context.Context) { _, _ = context.TODO(), inner })\n}\n", "door-context", tenancyFixture),
	tf("the kernel-work door's function that uses the caller's context", "kernel/jobs/operate/a.go", head+"import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy/admin\"\n)\n\nfunc f(ctx context.Context) {\n\tadmin.Global(func(inner context.Context) { _, _ = ctx, inner })\n}\n", "door-context", tenancyFixture),
	tf("a door's function that uses only its own context", "kernel/api/internal/door/a.go", head+"import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy\"\n)\n\nfunc f(ctx context.Context) {\n\ttenancy.InOrg(func(inner context.Context) { _ = inner })\n\t_ = ctx\n}\n", "", tenancyFixture),
	tf("a door's function that shadows the outer name with its own parameter", "kernel/api/internal/door/a.go", head+"import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy\"\n)\n\nfunc f(ctx context.Context) {\n\ttenancy.InOrg(func(ctx context.Context) { _ = ctx })\n}\n", "", tenancyFixture),
	tf("a local function called Global", "modules/m/a.go", head+"func Global() {}\n\nfunc f() { Global() }\n", "", nil),
}

// waitFixture is a tree with the waiting part, so the fixtures can use what the rule about retries names.
var waitFixture = map[string]string{
	"kernel/wait/w.go": "package wait\n\nfunc For() {}\n\nfunc Backoff() {}\n\nfunc Jitter() {}\n\nfunc Every(args ...any) {}\n",
}

// The background work of the kernel is the jobs part's: a retry delay, a wait that is a retry loop, and the read of the whole
// round all stay in the few places that own them.
var jobsFixtures = []dataFixture{
	tf("a periodic function that waits for a retry", "kernel/data/a.go", head+"import \"example.test/fx/kernel/wait\"\n\nfunc f() { wait.Every(func() { wait.Backoff() }) }\n", "every-no-retry", waitFixture),
	tf("a periodic function that is not written in place", "kernel/data/a.go", head+"import \"example.test/fx/kernel/wait\"\n\nfunc g() {}\n\nfunc f() { wait.Every(g) }\n", "every-no-retry", waitFixture),
	tf("a periodic function written in place that does its work", "kernel/data/a.go", head+"import \"example.test/fx/kernel/wait\"\n\nfunc f() { wait.Every(func() {}) }\n", "", waitFixture),
	tf("a back-off written by hand in a module", "modules/m/a.go", head+"import \"example.test/fx/kernel/wait\"\n\nfunc f() { wait.Backoff() }\n", "retry-loop", waitFixture),
	tf("a jitter in the request path", "kernel/api/a.go", head+"import \"example.test/fx/kernel/wait\"\n\nfunc f() { wait.Jitter() }\n", "retry-loop", waitFixture),
	tf("a wait inside a retry loop in a module", "modules/m/a.go", head+"import \"example.test/fx/kernel/wait\"\n\nfunc f() {\n\tfor range 3 {\n\t\twait.For()\n\t}\n}\n", "retry-loop", waitFixture),
	tf("the quota's wait for a slice, in the one file that is home", "kernel/blob/quota.go", "package blob\n\nimport \"example.test/fx/kernel/wait\"\n\nfunc f() {\n\tfor range 3 {\n\t\twait.For()\n\t\twait.Jitter()\n\t}\n}\n", "", waitFixture),
	tf("the same wait in the file beside it", "kernel/blob/grow.go", "package blob\n\nimport \"example.test/fx/kernel/wait\"\n\nfunc f() {\n\tfor range 3 {\n\t\twait.For()\n\t}\n}\n", "retry-loop", waitFixture),
	tf("a wait as a function value", "kernel/a/a.go", head+"import \"example.test/fx/kernel/wait\"\n\nfunc f() any { return wait.For }\n", "retry-loop", waitFixture),
	tf("a back-off in a test of a module", "modules/m/a_test.go", head+"import \"example.test/fx/kernel/wait\"\n\nfunc f() { wait.Backoff() }\n", "retry-loop", waitFixture),
	tf("a back-off in the jobs part", "kernel/jobs/operate/a.go", head+"import \"example.test/fx/kernel/wait\"\n\nfunc f() { wait.Backoff() }\n", "", waitFixture),
	tf("a wait in the data part", "kernel/data/a.go", head+"import \"example.test/fx/kernel/wait\"\n\nfunc f() { wait.For() }\n", "", waitFixture),
	tf("a wait in the waiting part itself", "kernel/wait/b.go", head+"func g() { For() }\n", "", waitFixture),
	tf("read-only global work in the request path", "kernel/api/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() { admin.ReadGlobal() }\n", "global-work", tenancyFixture),
	tf("read-only global work in a module", "modules/m/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() any { return admin.ReadGlobal }\n", "tenancy-admin", tenancyFixture),
	tf("the directory's door in a module", "modules/m/a.go", head+"import \"example.test/fx/kernel/tenancy/directory\"\n\nfunc f(d *directory.Door) { d.Write() }\n", "directory-door", tenancyFixture),
	tf("the directory's door in the request path", "kernel/api/a.go", head+"import \"example.test/fx/kernel/tenancy/directory\"\n\nfunc f(d *directory.Door) { d.Read() }\n", "directory-door", tenancyFixture),
	tf("an Organization's transaction of the directory's door in the server's wiring", "cmd/server/a.go", head+"import \"example.test/fx/kernel/tenancy/directory\"\n\nfunc f(d *directory.Door) { d.Org() }\n", "directory-org", tenancyFixture),
	tf("an Organization's transaction of the directory's door in the identity part", "kernel/access/a.go", head+"import \"example.test/fx/kernel/tenancy/directory\"\n\nfunc f(d *directory.Door) { d.Org() }\n", "", tenancyFixture),
	tf("the directory's door in the key part", "kernel/crypt/a.go", head+"import \"example.test/fx/kernel/tenancy/directory\"\n\nfunc f(d *directory.Door) { d.Touch() }\n", "directory-door", tenancyFixture),
	tf("the directory's door in a test of a module", "modules/m/a_test.go", head+"import _ \"example.test/fx/kernel/tenancy/directory\"\n", "directory-door", tenancyFixture),
	tf("the directory's door in the identity part", "kernel/access/a.go", head+"import \"example.test/fx/kernel/tenancy/directory\"\n\nfunc f(d *directory.Door) { d.Write() }\n", "", tenancyFixture),
	tf("the directory's door made by the server's wiring", "cmd/server/a.go", head+"import \"example.test/fx/kernel/tenancy/directory\"\n\nfunc f() any { return directory.New() }\n", "", tenancyFixture),
	tf("the directory's door in its own package's production code", "kernel/tenancy/directory/b.go", "package directory\n\nfunc g() any { return New() }\n", "", tenancyFixture),
	tf("the directory door's function that uses the caller's context", "kernel/access/a.go", head+"import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy/directory\"\n)\n\nfunc f(ctx context.Context, d *directory.Door) {\n\td.Write(func(inner context.Context) { _, _ = ctx, inner })\n}\n", "door-context", tenancyFixture),
	tf("the directory door's read function that makes a root context", "kernel/access/a.go", head+"import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy/directory\"\n)\n\nfunc f(d *directory.Door) {\n\td.Read(func(inner context.Context) { _, _ = context.Background(), inner })\n}\n", "door-context", tenancyFixture),
	tf("the directory door's bookkeeping function that uses the caller's context", "kernel/access/a.go", head+"import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy/directory\"\n)\n\nfunc f(ctx context.Context, d *directory.Door) {\n\td.Touch(func(inner context.Context) { _, _ = ctx, inner })\n}\n", "door-context", tenancyFixture),
	tf("read-only global work in the jobs part", "kernel/jobs/operate/a.go", head+"import \"example.test/fx/kernel/tenancy/admin\"\n\nfunc f() { admin.ReadGlobal() }\n", "", tenancyFixture),
}

var dataFixtures = slices.Concat(coreDataFixtures, tenancyFixtures, jobsFixtures, operateFixtures, recordsFixtures, workFixtures, surfaceFixtures, keepFixtures, escapeFixtures, kernelOnlyFixtures)

var coreDataFixtures = []dataFixture{
	df("a statement run on a struct", "kernel/a/a.go", "import \"context\"\n\ntype db struct{}\n\nfunc (db) Exec(ctx context.Context, sql string, args ...any) error { return nil }\n\nfunc f(ctx context.Context, d db) { _ = d.Exec(ctx, \"x\") }\n", "statement-call"),
	df("a statement run through an interface", "kernel/a/a.go", "import \"context\"\n\ntype runner interface {\n\tExec(ctx context.Context, sql string, args ...any) error\n}\n\nfunc f(ctx context.Context, r runner) { _ = r.Exec(ctx, \"x\") }\n", "statement-call"),
	df("a statement run through a type parameter", "kernel/a/a.go", "import \"context\"\n\nfunc f[T interface {\n\tExec(ctx context.Context, sql string, args ...any) error\n}](ctx context.Context, t T) {\n\t_ = t.Exec(ctx, \"x\")\n}\n", "statement-call"),
	df("a statement run through a method value", "kernel/a/a.go", "import \"context\"\n\ntype db struct{}\n\nfunc (db) Query(ctx context.Context, sql string) error { return nil }\n\nfunc f(d db) { run := d.Query; _ = run }\n", "statement-call"),
	df("a statement run through an embedded type", "kernel/a/a.go", "import \"context\"\n\ntype db struct{}\n\nfunc (db) QueryRow(ctx context.Context, sql string) error { return nil }\n\ntype wrapper struct{ db }\n\nfunc f(ctx context.Context, w wrapper) { _ = w.QueryRow(ctx, \"x\") }\n", "statement-call"),
	df("a statement run in the data layer", "kernel/data/a.go", "import \"context\"\n\ntype db struct{}\n\nfunc (db) Exec(ctx context.Context, sql string, args ...any) error { return nil }\n\nfunc f(ctx context.Context, d db) { _ = d.Exec(ctx, \"x\") }\n", ""),
	df("a statement run in the tenancy part, which has no home yet", "kernel/tenancy/a.go", "import \"context\"\n\ntype db struct{}\n\nfunc (db) Exec(ctx context.Context, sql string, args ...any) error { return nil }\n\nfunc f(ctx context.Context, d db) { _ = d.Exec(ctx, \"x\") }\n", "statement-call"),
	{banFixture{"a statement run in a file sqlc writes", "kernel/data/internal/dbq/ledger.sql.go", "// Code generated by sqlc. DO NOT EDIT.\n\n" + head + "import \"context\"\n\ntype db struct{}\n\nfunc (db) Exec(ctx context.Context, sql string, args ...any) error { return nil }\n\nfunc f(ctx context.Context, d db) { _ = d.Exec(ctx, \"x\") }\n", ""}, nil},
	{banFixture{"a statement run in a hand-written file with a generated header", "kernel/a/db/mine.go", "// Code generated by sqlc. DO NOT EDIT.\n\n" + head + "import \"context\"\n\ntype db struct{}\n\nfunc (db) Exec(ctx context.Context, sql string, args ...any) error { return nil }\n\nfunc f(ctx context.Context, d db) { _ = d.Exec(ctx, \"x\") }\n", "statement-call"}, nil},
	df("a method reached by a computed name", "kernel/a/a.go", "import \"reflect\"\n\nfunc f(x any) { _ = reflect.ValueOf(x).MethodByName(\"E\" + \"xec\") }\n", "reflection"),
	df("a method listed by index", "kernel/a/a.go", "import \"reflect\"\n\nfunc f(x any) { _ = reflect.ValueOf(x).Method(0) }\n", "reflection"),
	df("a reflected call", "kernel/a/a.go", "import \"reflect\"\n\nfunc f(v reflect.Value) { v.Call(nil) }\n", "reflection"),
	df("a field by name", "kernel/a/a.go", "import \"reflect\"\n\nfunc f(v reflect.Value) { _ = v.FieldByName(\"x\") }\n", "reflection"),
	df("reflection that names nothing", "kernel/a/a.go", "import \"reflect\"\n\nfunc f(x any) { _ = reflect.TypeOf(x).Kind() }\n", ""),
	df("the unbound option in a module", "modules/m/a.go", "import \"example.test/fx/kernel/data\"\n\nfunc f() any { return data.TxOptions{Unbound: true} }\n", "unbound-transaction", map[string]string{"kernel/data/d.go": "package data\n\ntype TxOptions struct{ Unbound bool }\n"}),
	df("the unbound option set by assignment", "kernel/a/a.go", "import \"example.test/fx/kernel/data\"\n\nfunc f(o *data.TxOptions) { o.Unbound = true }\n", "unbound-transaction", map[string]string{"kernel/data/d.go": "package data\n\ntype TxOptions struct{ Unbound bool }\n"}),
	df("the unbound option in the wiring, which has no home yet", "cmd/server/a.go", "import \"example.test/fx/kernel/data\"\n\nfunc f() any { return data.TxOptions{Unbound: true} }\n", "unbound-transaction", map[string]string{"kernel/data/d.go": "package data\n\ntype TxOptions struct{ Unbound bool }\n"}),
	df("a method that is not a statement", "kernel/a/a.go", "type db struct{}\n\nfunc (db) Exec(name string) error { return nil }\n\nfunc f(d db) { _ = d.Exec(\"x\") }\n", ""),
	df("embedded script by directory", "kernel/a/a.go", "import _ \"embed\"\n\n//go:embed scripts\nvar s string\n", "embedded-sql", map[string]string{"kernel/a/scripts/x.sql": "-- x\n"}),
	df("embedded script by wildcard", "kernel/a/a.go", "import \"embed\"\n\n//go:embed all:*\nvar s embed.FS\n", "embedded-sql", map[string]string{"kernel/a/x.sql": "-- x\n"}),
	df("embedded script nested in a directory", "kernel/a/a.go", "import _ \"embed\"\n\n//go:embed all:assets\nvar s string\n", "embedded-sql", map[string]string{"kernel/a/assets/deep/x.sql": "-- x\n"}),
	df("embedded text that is not SQL", "kernel/a/a.go", "import _ \"embed\"\n\n//go:embed assets\nvar s string\n", "", map[string]string{"kernel/a/assets/x.txt": "x\n"}),
	df("embedded script", "kernel/a/a.go", "import _ \"embed\"\n\n//go:embed scripts/*.sql\nvar s string\n", "embedded-sql", map[string]string{"kernel/a/scripts/x.sql": "-- x\n"}),
	df("embedded migrations", "modules/m/a.go", "import _ \"embed\"\n\n//go:embed migrations/*.sql\nvar s string\n", "", map[string]string{"modules/m/migrations/0001_x.sql": "-- x\n"}),
	df("embedded script in its home", "kernel/data/a.go", "import _ \"embed\"\n\n//go:embed setup/*.sql\nvar s string\n", "", map[string]string{"kernel/data/setup/x.sql": "-- x\n"}),
	df("a low-level driver package in the data layer", "kernel/data/a.go", "import _ \"github.com/jackc/pgproto3/v2\"\n", "driver-paths"),
	df("an old driver major in the data layer", "kernel/data/a.go", "import _ \"github.com/jackc/pgx/v4\"\n", "driver-paths"),
	df("a listed driver path in the data layer", "kernel/data/a.go", "import _ \"github.com/jackc/pgx/v5/pgconn\"\n", ""),
	{banFixture{"a low-level driver package in a file sqlc writes", "kernel/data/internal/dbq/ledger.sql.go", "// Code generated by sqlc. DO NOT EDIT.\n\n" + head + "import _ \"github.com/jackc/pgproto3/v2\"\n", "driver-paths"}, nil},
	df("a wrapper library in product code", "kernel/a/a.go", "import _ \"github.com/jmoiron/sqlx\"\n", "database-driver"),
	df("a third-party driver in product code", "modules/m/a.go", "import _ \"github.com/jackc/pgconn\"\n", "database-driver"),
	df("driver in product code", "kernel/a/a.go", "import _ \"github.com/jackc/pgx/v5\"\n", "database-driver"),
	df("driver subpackage in product code", "kernel/a/a.go", "import _ \"github.com/jackc/pgx/v5/pgxpool\"\n", "database-driver"),
	df("database/sql in a module", "modules/m/a.go", "import _ \"database/sql\"\n", "database-driver"),
	df("driver in a test of a module", "modules/m/a_test.go", "import _ \"github.com/jackc/pgx/v5\"\n", "database-driver"),
	df("driver in the data layer", "kernel/data/d.go", "import _ \"github.com/jackc/pgx/v5\"\n", ""),
	{banFixture{"driver in a file sqlc writes", "kernel/data/internal/dbq/ledger.sql.go", "// Code generated by sqlc. DO NOT EDIT.\n\n" + head + "import _ \"github.com/jackc/pgx/v5\"\n", ""}, nil},
	{banFixture{"driver in a hand-written file with a generated header", "kernel/a/db/mine.go", "// Code generated by sqlc. DO NOT EDIT.\n\n" + head + "import _ \"github.com/jackc/pgx/v5\"\n", "database-driver"}, nil},
	{banFixture{"sql in a file sqlc writes", "kernel/data/internal/dbq/ledger.sql.go", "// Code generated by sqlc. DO NOT EDIT.\n\n" + head + "const q = \"SELECT 1 FROM things\"\n", ""}, nil},
	{banFixture{"sql in a hand-written file with a generated header", "kernel/a/db/mine.go", "// Code generated by sqlc. DO NOT EDIT.\n\n" + head + "const q = \"SELECT 1 FROM things\"\n", "sql-text"}, nil},
	df("sql in the data layer", "kernel/data/d.go", "const q = \"SELECT 1 FROM things\"\n", ""),
	df("sql select", "kernel/a/a.go", "const q = \"SELECT id FROM things WHERE a = $1\"\n", "sql-text"),
	df("sql select in lower case", "kernel/a/a.go", "const q = \"select * from things\"\n", "sql-text"),
	df("sql select of a function", "kernel/a/a.go", "const q = `select now()`\n", "sql-text"),
	df("sql insert", "kernel/a/a.go", "const q = \"INSERT INTO things (a) VALUES ($1)\"\n", "sql-text"),
	df("sql update", "kernel/a/a.go", "const q = \"update things set a = 1\"\n", "sql-text"),
	df("sql delete", "kernel/a/a.go", "const q = \"DELETE FROM things\"\n", "sql-text"),
	df("sql with", "kernel/a/a.go", "const q = \"WITH t AS (SELECT 1) SELECT * FROM t\"\n", "sql-text"),
	df("sql ddl", "kernel/a/a.go", "const q = \"CREATE TABLE things (id uuid)\"\n", "sql-text"),
	df("sql alter", "kernel/a/a.go", "const q = \"ALTER ROLE app SET statement_timeout = 1\"\n", "sql-text"),
	df("sql grant", "kernel/a/a.go", "const q = \"GRANT SELECT ON things TO app\"\n", "sql-text"),
	df("sql set", "kernel/a/a.go", "const q = \"SET LOCAL lock_timeout = '2s'\"\n", "sql-text"),
	df("sql after a comment", "kernel/a/a.go", "const q = `-- name: x\nSELECT * FROM things`\n", "sql-text"),
	df("sql built by joining strings", "kernel/a/a.go", "func q(w string) string { return \"SELECT \" + w }\n\nconst a = \"SELECT\"\n", "sql-text"),
	df("sql in a test", "kernel/a/a_test.go", "const q = \"SELECT 1 FROM things\"\n", "sql-text"),
	df("a sentence that starts with select", "kernel/a/a.go", "const m = \"select a file to open\"\n\nconst n = \"update the record\"\n", ""),
}

func TestDataBansRefuseViolationsAndPassCompliantCode(t *testing.T) {
	rules := repoRuleFile(t)
	for _, f := range dataFixtures {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{f.path: f.src, "internal/testlib/testlib.go": testlibStub}
			for name, body := range f.more {
				files[name] = body
			}
			got, err := scanBans(writeTree(t, files), rules)
			if err != nil {
				t.Fatal(err)
			}
			if f.want == "" && len(got) != 0 {
				t.Fatalf("compliant code was refused: %v", got)
			}
			if f.want != "" && !strings.Contains(strings.Join(got, "\n"), "["+f.want+"]") {
				t.Fatalf("expected a refusal by rule %s, got %v", f.want, got)
			}
		})
	}
}

// entryFixture is a tree with the records part's entry package: the context it reads who acts from, and the type of a kind.
var entryFixture = map[string]string{
	"kernel/records/entry/e.go": "package entry\n\nimport \"context\"\n\ntype Kind string\n\ntype Actor struct{}\n\ntype Call struct{}\n\n" +
		"func WithActor(ctx context.Context, _ Actor) context.Context { return ctx }\n\nfunc WithCall(ctx context.Context, _ Call) context.Context { return ctx }\n",
}

// actorFixture is a tree with the identity part's actor package: the context of a queued notice's name.
var actorFixture = map[string]string{
	"kernel/access/internal/actor/x.go": "package actor\n\nimport \"context\"\n\nfunc Queued(ctx context.Context) context.Context { return ctx }\n",
}

// queues is a file that names, in the context, who queued a notice.
var queues = head + "import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/access/internal/actor\"\n)\n\n" +
	"func f(ctx context.Context) context.Context { return actor.Queued(ctx) }\n"

// tenancyCallerFixture is a tree with the tenancy part's context of the caller of global work.
var tenancyCallerFixture = map[string]string{
	"kernel/tenancy/t.go": "package tenancy\n\nimport \"context\"\n\ntype CellCaller struct{}\n\n" +
		"func WithCellCaller(ctx context.Context, _ CellCaller) context.Context { return ctx }\n",
}

// namesCaller is a file that names the caller of global work in the context.
var namesCaller = head + "import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/tenancy\"\n)\n\n" +
	"func f(ctx context.Context) context.Context { return tenancy.WithCellCaller(ctx, tenancy.CellCaller{}) }\n"

// walkFixture is a tree with the cell's walk of every Organization.
var walkFixture = map[string]string{
	"kernel/tenancy/internal/core/c.go": "package core\n\ntype Cell struct{}\n\nfunc (c *Cell) Walk() error { return nil }\n",
}

// walks is a file that walks every Organization of the cell.
var walks = head + "import (\n\t\"example.test/fx/kernel/tenancy/internal/core\"\n)\n\n" +
	"func f(c *core.Cell) error { return c.Walk() }\n"

// stamps is a file that puts an actor, or a call, in the context.
func stamps(call string) string {
	return head + "import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/records/entry\"\n)\n\nfunc f(ctx context.Context) context.Context { return " + call + " }\n"
}

// kinds is a file that makes a kind of entry from the expression.
func kinds(expr string) string {
	return head + "import \"example.test/fx/kernel/records/entry\"\n\nconst done = \"x.done\"\n\nfunc f(s string) entry.Kind { _ = s; return " + expr + " }\n"
}

var recordsFixtures = []dataFixture{
	tf("a module that says who is acting", "modules/evil/a.go", stamps("entry.WithActor(ctx, entry.Actor{})"), "actor-context", entryFixture),
	tf("a module that says which request is served", "modules/evil/a.go", stamps("entry.WithCall(ctx, entry.Call{})"), "actor-context", entryFixture),
	tf("a module's test that says who is acting", "modules/m/a_test.go", stamps("entry.WithActor(ctx, entry.Actor{})"), "actor-context", entryFixture),
	tf("the tenancy part says who is acting", "kernel/tenancy/a.go", stamps("entry.WithActor(ctx, entry.Actor{})"), "actor-context", entryFixture),
	tf("the records part says who is acting", "kernel/records/a.go", stamps("entry.WithActor(ctx, entry.Actor{})"), "actor-context", entryFixture),
	tf("the request path outside its door", "kernel/api/a.go", stamps("entry.WithActor(ctx, entry.Actor{})"), "actor-context", entryFixture),
	tf("the API part's door says who is acting", "kernel/api/internal/door/a.go", stamps("entry.WithCall(entry.WithActor(ctx, entry.Actor{}), entry.Call{})"), "", entryFixture),
	tf("a test of the API part says who is acting", "kernel/api/a_test.go", stamps("entry.WithActor(ctx, entry.Actor{})"), "actor-context", entryFixture),
	tf("the identity part says who is acting outside its actor package", "kernel/access/a.go", stamps("entry.WithActor(ctx, entry.Actor{})"), "actor-context", entryFixture),
	tf("the identity part's actor package says who is acting", "kernel/access/internal/actor/a.go", stamps("entry.WithActor(ctx, entry.Actor{})"), "", entryFixture),
	tf("the identity part names who queued a notice outside its delivery", "kernel/access/a.go", queues, "actor-queued", actorFixture),
	tf("the delivery of a notice names who queued it", "kernel/access/internal/notice/a.go", queues, "", actorFixture),
	tf("the jobs server says a job is acting", "kernel/jobs/operate/a.go", stamps("entry.WithCall(entry.WithActor(ctx, entry.Actor{}), entry.Call{})"), "", entryFixture),
	tf("the test helper says who is acting", "internal/testlib/actortest/a.go", stamps("entry.WithCall(entry.WithActor(ctx, entry.Actor{}), entry.Call{})"), "", entryFixture),
	tf("a test of the records part says who is acting", "kernel/records/a_test.go", stamps("entry.WithActor(ctx, entry.Actor{})"), "", entryFixture),
	tf("a test of the entry package says which request is served", "kernel/records/entry/a_test.go", stamps("entry.WithCall(ctx, entry.Call{})"), "", entryFixture),
	tf("a test of the tenancy part says who is acting", "kernel/tenancy/a_test.go", stamps("entry.WithActor(ctx, entry.Actor{})"), "", entryFixture),
	tf("the API part names the caller of global work", "kernel/api/internal/door/a.go", namesCaller, "cell-caller", tenancyCallerFixture),
	tf("a module names the caller of global work", "modules/evil/a.go", namesCaller, "cell-caller", tenancyCallerFixture),
	tf("the records part names the caller of global work", "kernel/records/entry/a.go", namesCaller, "", tenancyCallerFixture),
	tf("a module walks every Organization", "modules/evil/a.go", walks, "cell-walk", walkFixture),
	tf("the server's start check walks every Organization", "cmd/server/a.go", walks, "", walkFixture),
	tf("a kind made from text at run time", "modules/m/a.go", kinds("entry.Kind(s)"), "records-kinds", entryFixture),
	tf("a kind made from joined text", "kernel/jobs/a.go", kinds("entry.Kind(done + s)"), "records-kinds", entryFixture),
	tf("a kind made from a constant", "modules/m/a.go", kinds("entry.Kind(done)"), "", entryFixture),
	tf("a kind that is a constant", "modules/m/a.go", kinds("\"x.done\""), "", entryFixture),
	tf("the records part reads a stored kind back", "kernel/records/a.go", kinds("entry.Kind(s)"), "", entryFixture),
	tf("a kind made through an alias of its type", "modules/m/a.go", aliased, "records-kinds", entryFixture),
	tf("a kind made by a generic conversion", "modules/m/a.go", generic("conv[entry.Kind](s)"), "records-kinds", entryFixture),
	tf("a kind made by a generic conversion through an alias", "modules/m/a.go", generic("conv[K](s)"), "records-kinds", entryFixture),
	tf("a kind made by a generic conversion it infers", "modules/m/a.go", inferred, "records-kinds", entryFixture),
	tf("a generic that cannot convert text, given kinds", "modules/m/a.go", generic("first([]entry.Kind{done})"), "", entryFixture),
}

// aliased makes a kind from text through an alias of the kind's type.
var aliased = head + "import \"example.test/fx/kernel/records/entry\"\n\ntype K = entry.Kind\n\nfunc f(s string) entry.Kind { return K(s) }\n"

// generic makes a kind from the expression, with a generic conversion of text and a generic that only compares in reach.
func generic(expr string) string {
	return head + "import \"example.test/fx/kernel/records/entry\"\n\ntype K = entry.Kind\n\nconst done entry.Kind = \"x.done\"\n\n" +
		"func conv[T ~string](s string) T { return T(s) }\n\nfunc first[E comparable](l []E) E { return l[0] }\n\n" +
		"func f(s string) entry.Kind { _ = s; return " + expr + " }\n"
}

// inferred makes a kind with a generic conversion whose type argument is inferred from a pointer to a kind.
var inferred = head + "import \"example.test/fx/kernel/records/entry\"\n\nfunc set[T ~string](p *T, s string) { *p = T(s) }\n\n" +
	"func f(s string) entry.Kind { var k entry.Kind; set(&k, s); return k }\n"
