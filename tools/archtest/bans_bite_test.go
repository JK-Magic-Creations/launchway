package archtest

import (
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

var banFixtures = []banFixture{
	{"sleep", "kernel/a/a.go", head + "import \"time\"\n\nfunc f() { time.Sleep(1) }\n", "sleep"},
	{"sleep through alias", "kernel/a/a.go", head + "import t \"time\"\n\nfunc f() { t.Sleep(1) }\n", "sleep"},
	{"sleep in a test", "kernel/a/a_test.go", head + "import \"time\"\n\nfunc f() { time.Sleep(1) }\n", "sleep"},
	{"sleep in its home", "kernel/internal/wait/w.go", head + "import \"time\"\n\nfunc f() { time.Sleep(1) }\n", ""},
	{"a local named time is not the package", "kernel/a/a.go",
		head + "type clock struct{}\n\nfunc (clock) Sleep(int) {}\n\nfunc f() {\n\ttime := clock{}\n\ttime.Sleep(1)\n}\n", ""},

	{"random", "kernel/a/a.go", head + "import _ \"math/rand\"\n", "random"},
	{"random v2", "kernel/a/a.go", head + "import _ \"math/rand/v2\"\n", "random"},
	{"secure random is fine", "kernel/a/a.go", head + "import _ \"crypto/rand\"\n", ""},

	{"process", "kernel/a/a.go", head + "import _ \"os/exec\"\n", "process"},
	{"process in its home", "kernel/internal/runner/r.go", head + "import _ \"os/exec\"\n", ""},
	{"process in a test", "kernel/a/a_test.go", head + "import _ \"os/exec\"\n", ""},

	{"default client", "kernel/a/a.go", head + "import \"net/http\"\n\nvar c = http.DefaultClient\n", "http-default"},
	{"http get", "kernel/a/a.go", head + "import \"net/http\"\n\nfunc f() { _, _ = http.Get(\"x\") }\n", "http-default"},
	{"bare client", "kernel/a/a.go", head + "import \"net/http\"\n\nvar c = &http.Client{}\n", "http-client"},
	{"client with a timeout is still refused", "kernel/a/a.go", head + "import \"net/http\"\n\nvar c = http.Client{Timeout: 1}\n", "http-client"},
	{"client in its home", "kernel/internal/httpc/c.go", head + "import \"net/http\"\n\nvar c = &http.Client{}\n", ""},

	{"environment", "kernel/a/a.go", head + "import \"os\"\n\nvar v = os.Getenv(\"X\")\n", "environment"},
	{"environment lookup", "kernel/a/a.go", head + "import \"os\"\n\nfunc f() { _, _ = os.LookupEnv(\"X\") }\n", "environment"},
	{"environment in its home", "kernel/internal/config/c.go", head + "import \"os\"\n\nvar v = os.Getenv(\"X\")\n", ""},
	{"environment in a test", "kernel/a/a_test.go", head + "import \"os\"\n\nvar v = os.Getenv(\"X\")\n", ""},

	{"root context", "kernel/a/a.go", head + "import \"context\"\n\nvar c = context.Background()\n", "root-context"},
	{"todo context", "kernel/a/a.go", head + "import \"context\"\n\nvar c = context.TODO()\n", "root-context"},
	{"root context in main", "cmd/x/main.go", "package main\n\nimport \"context\"\n\nvar c = context.Background()\n\nfunc main() {}\n", ""},
	{"root context in a test", "kernel/a/a_test.go", head + "import \"context\"\n\nvar c = context.Background()\n", ""},

	{"error text contains", "kernel/a/a.go",
		head + "import \"strings\"\n\nfunc f(err error) bool { return strings.Contains(err.Error(), \"x\") }\n", "error-text"},
	{"error text compared", "kernel/a/a.go", head + "func f(err error) bool { return err.Error() == \"x\" }\n", "error-text"},
	{"error text in a variable", "kernel/a/a.go",
		head + "import \"strings\"\n\nfunc f(err error) bool {\n\tmsg := err.Error()\n\treturn strings.HasPrefix(msg, \"x\")\n}\n", "error-text"},
	{"error text switch", "kernel/a/a.go", head + "func f(err error) {\n\tswitch err.Error() {\n\tcase \"x\":\n\t}\n}\n", "error-text"},
	{"error text in a test", "kernel/a/a_test.go",
		head + "import \"strings\"\n\nfunc f(err error) bool { return strings.Contains(err.Error(), \"x\") }\n", "error-text"},
	{"error text printed", "kernel/a/a.go", head + "import \"fmt\"\n\nfunc f(err error) string { return fmt.Sprint(err.Error()) }\n", ""},

	{"go statement", "kernel/a/a.go", head + "func f() { go func() {}() }\n", "goroutine"},
	{"go statement in jobs", "kernel/jobs/j.go", head + "func f() { go func() {}() }\n", ""},
	{"go statement in a test", "kernel/a/a_test.go", head + "func f() { go func() {}() }\n", ""},

	{"nolint", "kernel/a/a.go", head + "//nolint:errcheck\nfunc f() {}\n", "nolint"},
	{"nolint with a space", "kernel/a/a.go", head + "// nolint\nfunc f() {}\n", "nolint"},
	{"nolint in a test", "kernel/a/a_test.go", head + "func f() {} //nolint:all\n", "nolint"},
	{"nolint in a block comment", "kernel/a/a.go", head + "/* nolint */\nfunc f() {}\n", "nolint"},
	{"nosec", "kernel/a/a.go", head + "// #nosec G104\nfunc f() {}\n", "nosec"},
	{"nosec at the end of a line", "kernel/a/a.go", head + "func f() {} // reason #nosec\n", "nosec"},
	{"a comment that only mentions the word", "kernel/a/a.go", head + "// the word is banned only as a directive\nfunc f() {}\n", ""},

	{"skip", "kernel/a/a_test.go", head + "import \"testing\"\n\nfunc TestA(t *testing.T) { t.Skip(\"x\") }\n", "skip"},
	{"skipf", "kernel/a/a_test.go", head + "import \"testing\"\n\nfunc TestA(t *testing.T) { t.Skipf(\"x\") }\n", "skip"},
	{"skip now", "kernel/a/a_test.go", head + "import \"testing\"\n\nfunc TestA(b *testing.B) { b.SkipNow() }\n", "skip"},
	{"skip in a helper", "internal/testlib/t.go", head + "import \"testing\"\n\nfunc N(t testing.TB) { t.Skip() }\n", "skip"},

	{"dot import", "kernel/a/a.go", head + "import . \"fmt\"\n\nfunc f() { Println() }\n", "dot-import"},
	{"dot import in a test", "kernel/a/a_test.go", head + "import . \"fmt\"\n\nfunc f() { Println() }\n", "dot-import"},

	{"edition", "kernel/a/a.go", head + "type Edition int\n", "feature-words"},
	{"licence", "kernel/a/a.go", head + "func hasLicence() bool { return true }\n", "feature-words"},
	{"license", "kernel/a/a.go", head + "var license = 1\n", "feature-words"},
	{"entitlement", "kernel/a/a.go", head + "var entitlements = 1\n", "feature-words"},
	{"tier", "kernel/a/a.go", head + "var tier = 1\n", "feature-words"},
	{"the words in a comment are allowed", "kernel/a/a.go", head + "// edition tier entitlement licence\nfunc f() {}\n", ""},
}

func TestEveryRuleHasAFixtureThatIsRefused(t *testing.T) {
	covered := map[string]bool{}
	for _, f := range banFixtures {
		covered[f.want] = true
	}
	for _, r := range repoRules(t) {
		if !covered[r.ID] {
			t.Errorf("rule %s has no fixture that proves it refuses a violation", r.ID)
		}
	}
}

func TestBansRefuseViolationsAndPassCompliantCode(t *testing.T) {
	rules := repoRules(t)
	for _, f := range banFixtures {
		t.Run(f.name, func(t *testing.T) {
			got, err := scanBans(writeTree(t, map[string]string{f.path: f.src}), rules)
			if err != nil {
				t.Fatal(err)
			}
			if f.want == "" {
				if len(got) != 0 {
					t.Fatalf("compliant code was refused: %v", got)
				}
				return
			}
			if len(got) == 0 || !strings.Contains(got[0], "["+f.want+"]") {
				t.Fatalf("expected a refusal by rule %s, got %v", f.want, got)
			}
		})
	}
}

func TestScanRefusesUnparsableFiles(t *testing.T) {
	if _, err := scanBans(writeTree(t, map[string]string{"a.go": "package"}), repoRules(t)); err == nil {
		t.Fatal("a file that does not parse must fail the scan, not pass it")
	}
}

func TestScanSeesFilesInEveryDirectory(t *testing.T) {
	files, err := goFiles(writeTree(t, map[string]string{
		"a/b/c/d.go": "package d\n", "node_modules/x/y.go": "package y\n", ".cache/z.go": "package z\n"}))
	if err != nil || len(files) != 1 || files[0] != "a/b/c/d.go" {
		t.Fatalf("got %v, %v", files, err)
	}
}

func TestImportNames(t *testing.T) {
	for in, want := range map[string]string{"time": "time", "net/http": "http", "math/rand/v2": "rand"} {
		if got := importName(in); got != want {
			t.Errorf("importName(%q) = %q, want %q", in, got, want)
		}
	}
}
