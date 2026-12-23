package archtest

// workFixture is a tree with the unit of work, the raw door of the tenancy part and the entry package's tally.
var workFixture = overlay(tenancyFixture, map[string]string{
	"kernel/work/w.go": "package work\n\nimport \"context\"\n\ntype Unit struct{}\n\ntype Ref struct{}\n\ntype Start struct{}\n\ntype Kernel struct{}\n\n" +
		"func Begin(ctx context.Context, _ Start) (*Unit, error) { return nil, nil }\n\nfunc NewRef() Ref { return Ref{} }\n\n" +
		"func KernelOf(ctx context.Context, u *Unit) (Kernel, error) { return Kernel{}, nil }\n",
	"kernel/records/entry/e.go": "package entry\n\nimport \"context\"\n\ntype Tally struct{}\n\n" +
		"func NewTally() *Tally { return nil }\n\nfunc WithTally(ctx context.Context, _ *Tally) context.Context { return ctx }\n\n" +
		"func Tallied(ctx context.Context) {}\n",
})

// usesWork is a file that imports the unit of work and the context and declares the given code.
func usesWork(code string) string {
	return head + "import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/work\"\n)\n\nvar _ context.Context\n\n" + code + "\n"
}

// usesEntry is a file that imports the entry package and the context and declares the given code.
func usesEntry(code string) string {
	return head + "import (\n\t\"context\"\n\n\t\"example.test/fx/kernel/records/entry\"\n)\n\nvar _ context.Context\n\n" + code + "\n"
}

// opensDoor is a file that opens the raw door of an Organization.
var opensDoor = head + "import \"example.test/fx/kernel/tenancy\"\n\nfunc f() { tenancy.InOrg() }\n"

// opensReading is a file that opens the read-only door of the reports.
var opensReading = head + "import \"example.test/fx/kernel/tenancy\"\n\nfunc f() { tenancy.ReadOrg() }\n"

var workFixtures = []dataFixture{
	tf("a module opens the door of the reports", "modules/m/a.go", opensReading, "org-read", workFixture),
	tf("the API part opens the door of the reports", "kernel/api/a.go", opensReading, "org-read", workFixture),
	tf("the unit's own package opens the door of the reports", "kernel/work/a.go", opensReading, "org-read", workFixture),
	tf("the server program opens the door of the reports", "cmd/server/a.go", opensReading, "", workFixture),
	tf("a module opens the raw door", "modules/m/a.go", opensDoor, "org-door", workFixture),
	tf("a module's test opens the raw door", "modules/m/a_test.go", opensDoor, "org-door", workFixture),
	tf("the API part outside its door opens the raw door", "kernel/api/a.go", opensDoor, "org-door", workFixture),
	tf("the API part's door opens the raw door", "kernel/api/internal/door/a.go", opensDoor, "", workFixture),
	tf("the jobs server opens the raw door", "kernel/jobs/operate/a.go", opensDoor, "", workFixture),
	tf("a test of the API part opens the raw door", "kernel/api/a_test.go", opensDoor, "", workFixture),
	tf("the helper of the tests of units opens the raw door", "internal/testlib/worktest/a.go", opensDoor, "", workFixture),

	tf("a module makes a unit", "modules/m/a.go", usesWork("func f(ctx context.Context) { _, _ = work.Begin(ctx, work.Start{}) }"), "work-mint", workFixture),
	tf("a kernel part makes a unit", "kernel/blob/a.go", usesWork("func f(ctx context.Context) { _, _ = work.Begin(ctx, work.Start{}) }"), "work-mint", workFixture),
	tf("a module makes the reference of a job", "modules/m/a.go", usesWork("func f() { _ = work.NewRef() }"), "work-mint", workFixture),
	tf("the API part's door makes a unit", "kernel/api/internal/door/a.go", usesWork("func f(ctx context.Context) { _, _ = work.Begin(ctx, work.Start{}) }"), "", workFixture),
	tf("the jobs server makes a unit and a reference", "kernel/jobs/operate/a.go", usesWork("func f(ctx context.Context) { _, _ = work.Begin(ctx, work.Start{}); _ = work.NewRef() }"), "", workFixture),

	tf("a module takes the unit's raw transaction", "modules/m/a.go", usesWork("func f(ctx context.Context, u *work.Unit) { _, _ = work.KernelOf(ctx, u) }"), "unit-kernel", workFixture),
	tf("the store of objects takes the unit's raw transaction", "kernel/blob/a.go", usesWork("func f(ctx context.Context, u *work.Unit) { _, _ = work.KernelOf(ctx, u) }"), "", workFixture),

	tf("a module keeps a unit in a field", "modules/m/a.go", usesWork("type keeper struct{ u *work.Unit }\n\nfunc use() { _ = keeper{} }"), "unit-keep", workFixture),
	tf("a module keeps a unit in a field of a slice", "modules/m/a.go", usesWork("type keeper struct{ us []*work.Unit }\n\nfunc use() { _ = keeper{} }"), "unit-keep", workFixture),
	tf("a module keeps a unit in a struct that holds one", "modules/m/a.go", usesWork("type inner struct{ u *work.Unit }\n\ntype outer struct{ in inner }\n\nfunc use() { _ = outer{} }"), "unit-keep", workFixture),
	tf("a module keeps a unit in a package variable", "modules/m/a.go", usesWork("var kept *work.Unit\n\nfunc f(u *work.Unit) { kept = u }"), "unit-keep", workFixture),
	tf("a module sends a unit on a channel", "modules/m/a.go", usesWork("func f(u *work.Unit) { c := make(chan *work.Unit, 1); c <- u }"), "unit-keep", workFixture),
	tf("a module hands a unit to a goroutine", "modules/m/a.go", usesWork("func g(*work.Unit) {}\n\nfunc f(u *work.Unit) { go g(u) }"), "unit-keep", workFixture),
	tf("a module's goroutine closes over a unit", "modules/m/a.go", usesWork("func f(u *work.Unit) { go func() { _ = u }() }"), "unit-keep", workFixture),
	tf("a module returns a unit", "modules/m/a.go", usesWork("func f(u *work.Unit) *work.Unit { return u }"), "unit-keep", workFixture),
	tf("a module's test keeps a unit in a field", "modules/m/a_test.go", usesWork("type keeper struct{ u *work.Unit }\n\nfunc use() { _ = keeper{} }"), "unit-keep", workFixture),
	tf("a module takes a unit and passes it down", "modules/m/a.go", usesWork("func g(*work.Unit) {}\n\nfunc f(u *work.Unit) { v := u; g(v) }"), "", workFixture),
	tf("a module keeps a handler that takes a unit", "modules/m/a.go", usesWork("type kind struct{ run func(context.Context, *work.Unit) error }\n\nfunc use() { _ = kind{} }"), "", workFixture),
	tf("the unit's own package keeps a unit", "kernel/work/a.go", usesWork("type End struct{ u *work.Unit }\n\nfunc use() { _ = End{} }"), "", workFixture),

	tf("a module makes a tally", "modules/m/a.go", usesEntry("func f() { _ = entry.NewTally() }"), "entry-tally", workFixture),
	tf("a kernel part sets a tally", "kernel/jobs/operate/a.go", usesEntry("func f(ctx context.Context) { _ = entry.WithTally(ctx, nil) }"), "entry-tally", workFixture),
	tf("the unit sets its tally", "kernel/work/a.go", usesEntry("func f(ctx context.Context) { _ = entry.WithTally(ctx, entry.NewTally()) }"), "", workFixture),
	tf("a module marks a tally", "modules/m/a.go", usesEntry("func f(ctx context.Context) { entry.Tallied(ctx) }"), "entry-tallied", workFixture),
	tf("the API part marks a tally", "kernel/api/a.go", usesEntry("func f(ctx context.Context) { entry.Tallied(ctx) }"), "entry-tallied", workFixture),
	tf("the recorder marks a tally", "kernel/records/a.go", usesEntry("func f(ctx context.Context) { entry.Tallied(ctx) }"), "", workFixture),
}
