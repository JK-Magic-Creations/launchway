package archtest

import (
	"slices"
	"strings"
	"testing"
)

// banFixture is a small Go file and the rule it must be refused by, or "" when
// the file is compliant and must pass.
type banFixture struct {
	name string
	path string
	src  string
	want string
}

const head = "package p\n\n"

func imp(paths ...string) string {
	var b strings.Builder
	b.WriteString(head + "import (\n")
	for _, p := range paths {
		b.WriteString("\t\"" + p + "\"\n")
	}
	return b.String() + ")\n\n"
}

// body wraps statements in a function after the imports.
func body(statements string, paths ...string) string {
	return imp(paths...) + "func f() {\n\t" + statements + "\n}\n"
}

const (
	code = "kernel/a/a.go"
	test = "kernel/a/a_test.go"
)

var banFixtures = slices.Concat(waitFixtures, processFixtures, httpFixtures, textFixtures, directiveFixtures, testFixtures, shapeFixtures, engineFixtures, moreFixtures)

var waitFixtures = []banFixture{
	{"sleep", code, body("time.Sleep(1)", "time"), "sleep"},
	{"sleep through alias", code, head + "import t \"time\"\n\nfunc f() { t.Sleep(1) }\n", "sleep"},
	{"sleep in a test", test, body("time.Sleep(1)", "time"), "sleep"},
	{"sleep as a function value", code, imp("time") + "func f() func(time.Duration) { return time.Sleep }\n", "sleep"},
	{"sleep in its home", "kernel/wait/w.go", body("time.Sleep(1)", "time"), ""},
	{"sleep in a package under its home", "kernel/wait/sub/w.go", body("time.Sleep(1)", "time"), "sleep"},
	{"sleep in a windows-only file", "kernel/a/a_windows.go", body("time.Sleep(1)", "time"), "sleep"},
	{"a local named time is not the package", code,
		head + "type clock struct{}\n\nfunc (clock) Sleep(int) {}\n\nfunc f() {\n\ttime := clock{}\n\ttime.Sleep(1)\n}\n", ""},
	{"after", code, body("<-time.After(1)", "time"), "timers"},
	{"new timer", code, body("_ = time.NewTimer(1)", "time"), "timers"},
	{"tick", code, body("_ = time.Tick(1)", "time"), "timers"},
	{"new ticker", code, body("_ = time.NewTicker(1)", "time"), "timers"},
	{"after func", code, body("_ = time.AfterFunc(1, nil)", "time"), "timers"},
	{"context after func", code, imp("context") + "func f(ctx context.Context) { _ = context.AfterFunc(ctx, nil) }\n", "timers"},
	{"timer in the wait home", "kernel/wait/w.go", body("_ = time.NewTimer(1)", "time"), ""},
	{"now", code, body("_ = time.Now()", "time"), "clock"},
	{"since", code, imp("time") + "func f(t time.Time) { _ = time.Since(t) }\n", "clock"},
	{"until", code, imp("time") + "func f(t time.Time) { _ = time.Until(t) }\n", "clock"},
	{"now in a test", test, body("_ = time.Now()", "time"), ""},
	{"now in the clock home", "kernel/clock/c.go", body("_ = time.Now()", "time"), ""},
	{"random", code, imp("math/rand") + "var _ = rand.Int\n", "random"},
	{"random v2 (a package under math/rand)", code, head + "import _ \"math/rand/v2\"\n", "random"},
	{"secure random is fine", code, head + "import _ \"crypto/rand\"\n", ""},
	{"root context", code, body("_ = context.Background()", "context"), "root-context"},
	{"root context in the cleanup package", "internal/testlib/cleanup/c.go", body("_ = context.Background()", "context"), ""},
	{"root context in the test helpers", "internal/testlib/c.go", body("_ = context.Background()", "context"), "root-context"},
	{"root context in another package under the test helpers", "internal/testlib/wall/c.go", body("_ = context.Background()", "context"), "root-context"},
	{"todo context", code, body("_ = context.TODO()", "context"), "root-context"},
	{"root context in main", "cmd/x/main.go", "package main\n\nimport \"context\"\n\nfunc main() { _ = context.Background() }\n", ""},
	{"root context in a test", test, body("_ = context.Background()", "context"), ""},
	{"detached context", code, imp("context") + "func f(ctx context.Context) { _ = context.WithoutCancel(ctx) }\n", "context-detach"},
	{"go statement", code, head + "func f() { go func() {}() }\n", "goroutine"},
	{"go statement in spawn", "kernel/spawn/s.go", head + "func f() { go func() {}() }\n", ""},
	{"go statement in a test", test, head + "func f() { go func() {}() }\n", ""},
	{"wait group go", code, imp("sync") + "func f(wg *sync.WaitGroup) { wg.Go(func() {}) }\n", "waitgroup-go"},
	{"wait group go through an embedded struct", code,
		imp("sync") + "type S struct{ sync.WaitGroup }\n\nfunc (s *S) f() { s.Go(func() {}) }\n", "waitgroup-go"},
	{"wait group go in spawn", "kernel/spawn/s.go", imp("sync") + "func f(wg *sync.WaitGroup) { wg.Go(func() {}) }\n", ""},
	{"wait group without go", code, imp("sync") + "func f(wg *sync.WaitGroup) { wg.Wait() }\n", ""},
	{"errgroup", code, head + "import _ \"golang.org/x/sync/errgroup\"\n", "errgroup"},
	{"errgroup in spawn", "kernel/spawn/s.go", head + "import _ \"golang.org/x/sync/errgroup\"\n", ""},
}

var processFixtures = []banFixture{
	{"process", code, head + "import _ \"os/exec\"\n", "process"},
	{"process in its home", "kernel/proc/r.go", head + "import _ \"os/exec\"\n", ""},
	{"process in a test", test, head + "import _ \"os/exec\"\n", ""},
	{"process in a package under its home", "kernel/proc/sub/r.go", head + "import _ \"os/exec\"\n", "process"},
	{"start process", code, body("_, _ = os.StartProcess(\"x\", nil, nil)", "os"), "process-start"},
	{"fork exec", code, body("_, _ = syscall.ForkExec(\"x\", nil, nil)", "syscall"), "process-start"},
	{"exec", code, body("_ = syscall.Exec(\"x\", nil, nil)", "syscall"), "process-start"},
	{"environment", code, body("_ = os.Getenv(\"X\")", "os"), "environment"},
	{"environment lookup", code, body("_, _ = os.LookupEnv(\"X\")", "os"), "environment"},
	{"environment list", code, body("_ = os.Environ()", "os"), "environment"},
	{"environment expand", code, body("_ = os.ExpandEnv(\"x\")", "os"), "environment"},
	{"environment set", code, body("_ = os.Setenv(\"X\", \"1\")", "os"), "environment"},
	{"environment unset", code, body("_ = os.Unsetenv(\"X\")", "os"), "environment"},
	{"syscall environment", code, body("_, _ = syscall.Getenv(\"X\")", "syscall"), "environment"},
	{"syscall environment list", code, body("_ = syscall.Environ()", "syscall"), "environment"},
	{"environment as a function value", code, imp("os") + "func f() func(string) string { return os.Getenv }\n", "environment"},
	{"environment in its home", "internal/testlib/c.go", body("_ = os.Getenv(\"X\")", "os"), ""},
	{"environment in a test", test, body("_ = os.Getenv(\"X\")", "os"), ""},
}

var httpFixtures = []banFixture{
	{"default client", code, imp("net/http") + "func f() any { return http.DefaultClient }\n", "http-default"},
	{"default transport", code, imp("net/http") + "func f() any { return http.DefaultTransport }\n", "http-default"},
	{"http get", code, body("_, _ = http.Get(\"x\")", "net/http"), "http-default"},
	{"http head", code, body("_, _ = http.Head(\"x\")", "net/http"), "http-default"},
	{"http post", code, body("_, _ = http.Post(\"x\", \"y\", nil)", "net/http"), "http-default"},
	{"http post form", code, body("_, _ = http.PostForm(\"x\", nil)", "net/http"), "http-default"},
	{"bare client", code, imp("net/http") + "func f() any { return &http.Client{} }\n", "http-client"},
	{"client with a timeout is still refused", code, imp("net/http") + "func f() any { return http.Client{Timeout: 1} }\n", "http-client"},
	{"client from new", code, body("_ = new(http.Client)", "net/http"), "http-client"},
	{"client from var", code, body("var c http.Client\n\t_ = c", "net/http"), "http-client"},
	{"client through an alias", code, imp("net/http") + "type C = http.Client\n", "http-client"},
	{"client in an embedded struct", code, imp("net/http") + "type S struct{ http.Client }\n", "http-client"},
	{"transport", code, imp("net/http") + "func f() any { return &http.Transport{} }\n", "http-transport"},
	{"client in its home", "kernel/httpclient/c.go", imp("net/http") + "func f() any { return &http.Client{} }\n", ""},
	{"client in a test", test, imp("net/http") + "func f() any { return &http.Client{} }\n", "http-client"},
	{"http request is fine", code, imp("net/http") + "func f() (*http.Request, error) { return http.NewRequest(\"GET\", \"x\", nil) }\n", ""},
}

var textFixtures = []banFixture{
	{"error text contains", code, imp("strings") + "func f(err error) bool { return strings.Contains(err.Error(), \"x\") }\n", "error-text"},
	{"error text compared", code, head + "func f(err error) bool { return err.Error() == \"x\" }\n", "error-text"},
	{"error text in a variable", code,
		imp("strings") + "func f(err error) bool {\n\tmsg := err.Error()\n\treturn strings.HasPrefix(msg, \"x\")\n}\n", "error-text"},
	{"error text declared with var", code,
		imp("strings") + "func f(err error) bool {\n\tvar msg = err.Error()\n\treturn strings.HasPrefix(msg, \"x\")\n}\n", "error-text"},
	{"error text switch", code, head + "func f(err error) {\n\tswitch err.Error() {\n\tcase \"x\":\n\t}\n}\n", "error-text"},
	{"error text in a test", test, imp("strings") + "func f(err error) bool { return strings.Contains(err.Error(), \"x\") }\n", "error-text"},
	{"error text lowered then matched", code,
		imp("strings") + "func f(err error) bool { return strings.Contains(strings.ToLower(err.Error()), \"x\") }\n", "error-text"},
	{"error text through a regular expression", code,
		imp("regexp") + "func f(re *regexp.Regexp, err error) bool { return re.MatchString(err.Error()) }\n", "error-text"},
	{"error printed then compared", code, imp("fmt") + "func f(err error) bool { return fmt.Sprint(err) == \"x\" }\n", "error-text"},
	{"error formatted then compared", code, imp("fmt") + "func f(err error) bool { return fmt.Sprintf(\"%v\", err) == \"x\" }\n", "error-text"},
	{"error formatted into a variable and matched", code,
		imp("fmt", "strings") + "func f(err error) bool {\n\tmsg := fmt.Sprintf(\"%s\", err)\n\treturn strings.Contains(msg, \"x\")\n}\n", "error-text"},
	{"error text compared for inequality", code, head + "func f(err error) bool { return err.Error() != \"x\" }\n", "error-text"},
	{"error text with something added then compared", code, head + "func f(err error) bool { return err.Error()+\"!\" == \"x!\" }\n", "error-text"},
	{"error text in bytes", code, imp("bytes") + "func f(err error) bool { return bytes.Contains([]byte(err.Error()), []byte(\"x\")) }\n", "error-text"},
	{"error text passed along a loop", code,
		head + "func f(err error) bool {\n\tvar a, b string\n\tfor i := 0; i < 2; i++ {\n\t\tb = a\n\t\ta = err.Error()\n\t}\n\treturn b == \"x\"\n}\n", "error-text"},
	{"error text printed", code, imp("fmt") + "func f(err error) string { return fmt.Sprint(err.Error()) }\n", "error-text"},
	{"error formatted and returned", code, imp("fmt") + "func f(err error) string { return fmt.Sprintf(\"%v\", err) }\n", "error-text"},
	{"another Error method is not error text", code, head + "type e struct{}\n\nfunc (e) Error() string { return \"\" }\n\nfunc f(x struct{ Error func() string }) bool { return x.Error() == \"\" }\n", ""},
}

var directiveFixtures = []banFixture{
	{"nolint", code, head + "//nolint:errcheck\nfunc f() {}\n", "nolint"},
	{"nolint with a space", code, head + "// nolint:errcheck\nfunc f() {}\n", "nolint"},
	{"bare nolint with a space", code, head + "// nolint\nfunc f() {}\n", "nolint"},
	{"nolint in a test", test, head + "func f() {} //nolint:all\n", "nolint"},
	{"nolint with a reason", code, head + "//nolint // because\nfunc f() {}\n", "nolint"},
	{"prose that starts with the word", code, head + "// nolint is banned as a directive\nfunc f() {}\n", ""},
	{"prose that mentions the directive", code, head + "// the //nolint form is banned\nfunc f() {}\n", ""},
	{"a block comment with the directive text is not a directive", code, head + "/*nolint:errcheck*/\nfunc f() {}\n", ""},
	{"a block comment is not a directive", code, head + "/* nolint */\nfunc f() {}\n", ""},
	{"a name that only starts with nolint", code, head + "//nolinting is not a directive\nfunc f() {}\n", ""},
	{"nosec", code, head + "// #nosec G104\nfunc f() {}\n", "nosec"},
	{"nosec at the end of a line", code, head + "func f() {} // reason #nosec\n", "nosec"},
	{"lint ignore", code, head + "//lint:ignore SA1000 reason\nfunc f() {}\n", "lint-directive"},
	{"revive disable", code, head + "//revive:disable:exported\nfunc f() {}\n", "lint-directive"},
	{"golangci-lint directive", code, head + "//golangci-lint:disable\nfunc f() {}\n", "lint-directive"},
	{"build ignore", "kernel/a/ignored.go", "//go:build ignore\n\npackage p\n", "build-ignore"},
	{"plus build ignore", "kernel/a/ignored.go", "// +build ignore\n\npackage p\n", "build-ignore"},
	{"linkname", code, head + "import _ \"unsafe\"\n\n//go:linkname f runtime.f\nfunc f()\n", "linkname"},
	{"generated header", "kernel/a/gen.go", "// Code generated by a tool. DO NOT EDIT.\n\npackage p\n", "generated-header"},
	{"a comment that says generated is fine", code, head + "// Code generated here by hand is not a header.\nfunc f() {}\n", ""},
	{"dot import", code, head + "import . \"fmt\"\n\nfunc f() { Println() }\n", "dot-import"},
	{"dot import in a test", test, head + "import . \"fmt\"\n\nfunc f() { Println() }\n", "dot-import"},
}

var testFixtures = []banFixture{
	{"skip", test, imp("testing") + "func TestA(t *testing.T) { t.Skip(\"x\") }\n", "skip"},
	{"skipf", test, imp("testing") + "func TestA(t *testing.T) { t.Skipf(\"x\") }\n", "skip"},
	{"skip now", test, imp("testing") + "func helper(b *testing.B) { b.SkipNow() }\n", "skip"},
	{"skip in a helper", "internal/testlib/t.go", imp("testing") + "func N(t testing.TB) { t.Skip() }\n", "skip"},
	{"skipf on a testing.TB", "internal/testlib/t.go", imp("testing") + "func N(t testing.TB) { t.Skipf(\"x\") }\n", "skip"},
	{"skip now on a testing.TB", "internal/testlib/t.go", imp("testing") + "func N(t testing.TB) { t.SkipNow() }\n", "skip"},
	{"skip as a method value", test, imp("testing") + "func helper(t *testing.T) func() { s := t.SkipNow; return s }\n", "skip"},
	{"skip through an embedded test value", test, imp("testing") + "type S struct{ *testing.T }\n\nfunc (s S) f() { s.Skip() }\n", "skip"},
	{"another Skip method is fine", test, head + "type lexer struct{}\n\nfunc (lexer) Skip() {}\n\nfunc f(l lexer) { l.Skip() }\n", ""},
	{"short mode", test, imp("testing") + "func f() bool { return testing.Short() }\n", "skip"},
	{"test main exits with zero", test, imp("os", "testing") + "func TestMain(m *testing.M) {\n\tm.Run()\n\tos.Exit(0)\n}\n", "testmain-exit"},
	{"test main exits with a stored result", test, imp("os", "testing") + "func TestMain(m *testing.M) {\n\tcode := m.Run()\n\tos.Exit(code)\n}\n", "testmain-exit"},
	{"test main exits in a closure", test, imp("os", "testing") + "func TestMain(m *testing.M) {\n\tdefer func() { os.Exit(m.Run() * 0) }()\n}\n", "testmain-exit"},
	{"test main exits with the run result", test, imp("os", "testing") + "func TestMain(m *testing.M) { os.Exit(m.Run()) }\n", ""},
	{"a test that only logs", test, imp("testing") + "func TestA(t *testing.T) { t.Log(\"x\") }\n", "test-assertion"},
	{"an empty test", test, imp("testing") + "func TestA(t *testing.T) {}\n", "test-assertion"},
	{"a test that ignores its argument", test, imp("testing") + "func TestA(t *testing.T) { _ = t }\n", "test-assertion"},
	{"a test with an unnamed argument", test, imp("testing") + "func TestA(*testing.T) {}\n", "test-assertion"},
	{"a test that asserts", test, imp("testing") + "func TestA(t *testing.T) { t.Error(\"x\") }\n", ""},
	{"a test that fails with Fail", test, imp("testing") + "func TestA(t *testing.T) { t.Fail() }\n", ""},
	{"a function that only looks like a test", test, imp("testing") + "func helper(t *testing.T) {}\n", ""},
	{"a test that fails fast", test, imp("testing") + "func TestA(t *testing.T) { t.Fatalf(\"x\") }\n", ""},
	{"a test that fails by name", test, imp("testing") + "func TestA(t *testing.T) { t.FailNow() }\n", ""},
	{"a test with a helper", test, imp("testing") + "func check(t testing.TB) { t.Fatal(\"x\") }\n\nfunc TestA(t *testing.T) { check(t) }\n", ""},
	{"a test with a helper that takes the test", test, imp("testing") + "func check(t *testing.T) { t.Fatal(\"x\") }\n\nfunc TestA(t *testing.T) { check(t) }\n", ""},
	{"a test with an asserting subtest", test, imp("testing") + "func TestA(t *testing.T) { t.Run(\"x\", func(t *testing.T) { t.Fatal(\"x\") }) }\n", ""},
	{"a test with a test helper package call", "kernel/a/a_test.go", imp("testing", fx+"/internal/testlib") + "func TestA(t *testing.T) { testlib.Check(t) }\n", ""},
	{"a function that is not a test", test, imp("testing") + "func TestHelper(t *testing.T, x int) {}\n", ""},
}

var shapeFixtures = []banFixture{
	{"edition", code, head + "type Edition int\n", "feature-words"},
	{"a word inside a longer name", code, head + "type HasEditionFlag int\n", "feature-words"},
	{"a snake case word", code, head + "type pricing_tier struct{}\n", "feature-words"},
	{"an acronym before the word", code, head + "type HTTPTier struct{}\n", "feature-words"},
	{"entitlement", code, head + "type entitlements int\n", "feature-words"},
	{"tier", code, head + "type tier int\n", "feature-words"},
	{"paywall", code, head + "type paywall int\n", "feature-words"},
	{"premium", code, head + "type Premium int\n", "feature-words"},
	{"licence is a product feature", code, head + "func hasLicence() bool { return true }\n", ""},
	{"license is a product feature", code, head + "type licenseScan int\n", ""},
	{"a longer word that contains one", code, head + "type Frontier int\n\ntype Editor int\n", ""},
	{"the words in a comment are allowed", code, head + "// edition tier entitlement\nfunc f() {}\n", ""},
	{"an init function", code, head + "func init() {}\n", "init"},
	{"an init method is fine", code, head + "type t struct{}\n\nfunc (t) init() {}\n", ""},
	{"a package variable", code, head + "var x = 1\n", "package-var"},
	{"a package variable without a value", code, head + "var x, y int\n", "package-var"},
	{"a compiled regular expression of a constant", code, imp("regexp") + "var re = regexp.MustCompile(\"x\")\n", ""},
	{"a blank variable that calls", code, head + "func g() int { return 1 }\n\nvar _ = g()\n", "package-var"},
	{"an error made with something else", code, imp("fmt") + "var ErrX = fmt.Errorf(\"x\")\n", "package-var"},
	{"a package variable in a test", test, head + "var cases = []int{1}\n", ""},
	{"a compile-time assertion", code, imp("fmt") + "type s struct{}\n\nfunc (s) String() string { return \"\" }\n\nvar _ fmt.Stringer = s{}\n", ""},
	{"an error value", code, imp("errors") + "var ErrX = errors.New(\"x\")\n", ""},
	{"an embedded value", code, imp("embed") + "//go:embed a.txt\nvar text string\n\nvar _ embed.FS\n", ""},
	{"a constant", code, head + "const c = 1\n", ""},
	{"panic", code, head + "func f() { panic(\"x\") }\n", "panic"},
	{"panic as a value", code, head + "func f() { g := panic; g(1) }\n", "panic"},
	{"panic in a test", test, head + "func f() { panic(\"x\") }\n", ""},
	{"panic in the invariant home", "kernel/invariant/i.go", head + "func f() { panic(\"x\") }\n", ""},
	{"a local named panic", code, head + "func f() { panic := 1; _ = panic }\n", ""},
	{"unsafe", code, head + "import _ \"unsafe\"\n", "unsafe"},
	{"plugin", code, head + "import _ \"plugin\"\n", "unsafe"},
	{"cgo", code, head + "import \"C\"\n", "unsafe"},
}

var engineFixtures = []banFixture{
	{"text template", code, head + "import _ \"text/template\"\n", "expression-engines"},
	{"html template", code, head + "import _ \"html/template\"\n", "expression-engines"},
	{"a package of an engine", code, head + "import _ \"text/template/parse\"\n", "expression-engines"},
	{"expr", code, head + "import _ \"github.com/expr-lang/expr\"\n", "expression-engines"},
	{"the old expr", code, head + "import _ \"github.com/antonmedv/expr\"\n", "expression-engines"},
	{"govaluate", code, head + "import _ \"github.com/Knetic/govaluate\"\n", "expression-engines"},
	{"sprig", code, head + "import _ \"github.com/Masterminds/sprig/v3\"\n", "expression-engines"},
	{"lua", code, head + "import _ \"github.com/yuin/gopher-lua\"\n", "expression-engines"},
	{"javascript goja", code, head + "import _ \"github.com/dop251/goja\"\n", "expression-engines"},
	{"javascript otto", code, head + "import _ \"github.com/robertkrimen/otto\"\n", "expression-engines"},
	{"starlark", code, head + "import _ \"go.starlark.net/starlark\"\n", "expression-engines"},
	{"gojq", code, head + "import _ \"github.com/itchyny/gojq\"\n", "expression-engines"},
	{"opa", code, head + "import _ \"github.com/open-policy-agent/opa/rego\"\n", "expression-engines"},
	{"cel outside its home", code, head + "import _ \"github.com/google/cel-go/cel\"\n", "expression-library"},
	{"cel expr outside its home", code, head + "import _ \"cel.dev/expr\"\n", "expression-library"},
	{"cel in its home", "kernel/expression/e.go", head + "import _ \"github.com/google/cel-go/cel\"\n", ""},
	{"an engine in the expression home is still refused", "kernel/expression/e.go", head + "import _ \"text/template\"\n", "expression-engines"},
}

func TestEveryRuleHasAFixtureThatIsRefused(t *testing.T) {
	covered := map[string]bool{}
	for _, f := range banFixtures {
		covered[f.want] = true
	}
	for _, c := range crossFixtures {
		covered[strings.Trim(c.want, "[]")] = true
	}
	for _, f := range dataFixtures {
		covered[f.want] = true
	}
	for _, r := range repoRules(t) {
		if !covered[r.ID] {
			t.Errorf("rule %s has no fixture that proves it refuses a violation", r.ID)
		}
	}
}

func TestBansRefuseViolationsAndPassCompliantCode(t *testing.T) {
	rules := repoRuleFile(t)
	for _, f := range banFixtures {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{f.path: f.src, "internal/testlib/testlib.go": testlibStub}
			got, err := scanBans(writeTree(t, files), rules)
			if err != nil {
				t.Fatal(err)
			}
			if f.want == "" {
				if len(got) != 0 {
					t.Fatalf("compliant code was refused: %v", got)
				}
				return
			}
			if !strings.Contains(strings.Join(got, "\n"), "["+f.want+"]") {
				t.Fatalf("expected a refusal by rule %s, got %v", f.want, got)
			}
		})
	}
}

func TestGeneratedHeaderIsAllowedOnADeclaredOutput(t *testing.T) {
	rules := repoRuleFile(t)
	for i := range rules.Bans {
		if rules.Bans[i].ID == "generated-header" {
			rules.Bans[i].Targets = []string{"kernel/a/gen.go"}
		}
	}
	src := "// Code generated by a tool. DO NOT EDIT.\n\npackage p\n"
	got, err := scanBans(writeTree(t, map[string]string{"kernel/a/gen.go": src, "kernel/a/other.go": src}), rules)
	if err != nil || len(got) != 1 || !strings.Contains(got[0], "other.go") {
		t.Fatalf("got %v, %v: only the undeclared file should be refused", got, err)
	}
}

func TestScanRefusesUnparsableFiles(t *testing.T) {
	if _, err := scanBans(writeTree(t, map[string]string{"a.go": "package"}), repoRuleFile(t)); err == nil {
		t.Fatal("a file that does not parse must fail the scan, not pass it")
	}
	if _, err := scanBans(writeTree(t, map[string]string{"kernel/a/a_windows.go": "package"}), repoRuleFile(t)); err == nil {
		t.Fatal("a platform-specific file that does not parse must fail the scan, not pass it")
	}
}

func TestScanSeesNestedDirectoriesAndTestFiles(t *testing.T) {
	s, err := scanTree(writeTree(t, map[string]string{"a/b/c/d.go": "package d\n", "a/b/c/d_test.go": "package d\n"}), fixtureRules)
	if err != nil || len(s.sources) != 2 {
		t.Fatalf("got %d files, %v; want 2", len(s.sources), err)
	}
}

var layoutFixtures = []treeFixture{
	{"code in an underscore directory", map[string]string{"kernel/_x/x.go": "package x\n"}, "a directory the go tool ignores"},
	{"code in a dot directory", map[string]string{"kernel/.x/x.go": "package x\n"}, "a directory the go tool ignores"},
	{"code in testdata", map[string]string{"kernel/a/testdata/x.go": "package x\n"}, "a directory the go tool ignores"},
	{"an import of testdata", map[string]string{"kernel/a/a.go": imports(fx + "/kernel/a/testdata/t"), "kernel/a/testdata/t/t.go": "package t\n"},
		"testdata is not code to import"},
	{"a second module", map[string]string{"kernel/a/a.go": "package a\n", "kernel/sub/go.mod": "module example.test/sub\n\ngo 1.27.4\n"}, "the repository is one module"},
	{"a workspace", map[string]string{"kernel/a/a.go": "package a\n", "go.work": "go 1.27.4\n"}, "no go.work"},
	{"a replace directive", map[string]string{"kernel/a/a.go": "package a\n",
		"go.mod": fixtureGoMod + "\nrequire example.test/dep v0.0.0\n\nreplace example.test/dep => ./dep\n"}, "replace example.test/dep"},
	{"an exclude directive", map[string]string{"kernel/a/a.go": "package a\n",
		"go.mod": fixtureGoMod + "\nexclude example.test/dep v0.0.1\n"}, "exclude example.test/dep"},
	{"an ignore directive", map[string]string{"kernel/a/a.go": "package a\n",
		"go.mod": fixtureGoMod + "\nignore ./kernel/hidden\n"}, "go.mod: ignore: only the module, go, toolchain, require and tool directives"},
	{"a godebug directive", map[string]string{"kernel/a/a.go": "package a\n",
		"go.mod": fixtureGoMod + "\ngodebug default=go1.21\n"}, "go.mod: godebug: only the module"},
	{"a custom build tag", map[string]string{"kernel/a/a.go": "//go:build integration\n\npackage a\n"}, "build tag \"integration\""},
	{"the cgo build tag", map[string]string{"kernel/a/a.go": "//go:build cgo\n\npackage a\n"}, "build tag \"cgo\""},
	{"an ignore build tag", map[string]string{"kernel/a/a.go": "//go:build ignore\n\npackage a\n"}, "build tag \"ignore\""},
	{"the scale build tag outside the graph", map[string]string{"kernel/a/a.go": "//go:build scale\n\npackage a\n"}, "build tag \"scale\""},
	{"the scale build tag in the graph's own directory", map[string]string{"kernel/records/graph/a.go": "//go:build scale\n\npackage graph\n"}, ""},
	{"a build constraint that does not parse", map[string]string{"kernel/a/a.go": "//go:build linux &&\n\npackage a\n"}, "does not parse"},
	{"a plus build line", map[string]string{"kernel/a/a.go": "// +build linux\n\npackage a\n"}, "a // +build line"},
	{"a constraint no platform fits", map[string]string{"kernel/a/a.go": "//go:build linux && windows\n\npackage a\n"}, "fits no platform"},
	{"an operating system and architecture constraint", map[string]string{"kernel/a/a.go": "package a\n",
		"kernel/a/b_linux.go": "//go:build linux && (amd64 || arm64) && go1.20\n\npackage a\n", "kernel/a/c_unix.go": "//go:build unix\n\npackage a\n"}, ""},
	{"a platform-specific file is analysed", map[string]string{"kernel/a/a.go": "package a\n", "kernel/a/a_plan9.go": "package a\n"}, ""},
}

func TestLayoutRulesRefuseViolations(t *testing.T) { runTreeFixtures(t, layoutFixtures) }

func TestPlatformsNeededFindsTheFilesEachPlatformSees(t *testing.T) {
	dir := writeTree(t, map[string]string{"a.go": "package a\n", "a_windows.go": "package a\n", "a_plan9.go": "package a\n", "b.go": "//go:build linux && windows\n\npackage a\n"})
	needed, never := platformsNeeded(dir, []string{"a.go", "a_windows.go", "a_plan9.go", "b.go"})
	if len(needed) != 3 || needed[0] != "linux/amd64" || !slices.Equal(never, []string{"b.go"}) {
		t.Fatalf("needed %v, never %v", needed, never)
	}
}
