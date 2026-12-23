package archtest

import (
	"slices"
	"strings"
	"testing"
)

// The fixtures of the rules that look through the type checker at more than one file: a stand-in for a home is
// written next to the code that uses it.
const (
	clockHome = "package clock\n\ntype Clock interface{}\n\nfunc Real() Clock { return nil }\n"
	spawnHome = "package spawn\n\ntype Task struct{}\n\nfunc Go() *Task { return &Task{} }\n"
	peerHome  = "package httpclient\n\nfunc WithPeer() {}\n"
	procHome  = "package proc\n\ntype Script string\n\nfunc RunLong() {}\n\nfunc Stream() {}\n"
)

func files(kv ...string) map[string]string {
	out := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}

var crossFixtures = []treeFixture{
	{"a peer's client made by a module", files("kernel/httpclient/h.go", peerHome, "modules/m/a.go", imp(fx+"/kernel/httpclient")+"func f() { httpclient.WithPeer() }\n"), "[peer-client]"},
	{"a peer's client made where the certificates are", files("kernel/httpclient/h.go", peerHome, "kernel/cellpeer/a.go", imp(fx+"/kernel/httpclient")+"func f() { httpclient.WithPeer() }\n"), ""},
	{"the real clock in a library", files("kernel/clock/c.go", clockHome, "kernel/a/a.go", imp(fx+"/kernel/clock")+"func f() clock.Clock { return clock.Real() }\n"), "[clock-real]"},
	{"the real clock in a test", files("kernel/clock/c.go", clockHome, "kernel/a/a_test.go", imp(fx+"/kernel/clock")+"func f() clock.Clock { return clock.Real() }\n"), "[clock-real]"},
	{"the real clock in main", files("kernel/clock/c.go", clockHome, "cmd/x/main.go", "package main\n\nimport \""+fx+"/kernel/clock\"\n\nfunc main() { _ = clock.Real() }\n"), ""},
	{"the real clock in its home", files("kernel/clock/c.go", clockHome, "kernel/clock/d.go", "package clock\n\nfunc other() Clock { return Real() }\n"), ""},
	{"a task whose result is dropped", files("kernel/spawn/s.go", spawnHome, "kernel/a/a.go", imp(fx+"/kernel/spawn")+"func f() { spawn.Go() }\n"), "[spawn-result]"},
	{"a task assigned to blank", files("kernel/spawn/s.go", spawnHome, "kernel/a/a.go", imp(fx+"/kernel/spawn")+"func f() { _ = spawn.Go() }\n"), "[spawn-result]"},
	{"a deferred task", files("kernel/spawn/s.go", spawnHome, "kernel/a/a.go", imp(fx+"/kernel/spawn")+"func f() { defer spawn.Go() }\n"), "[spawn-result]"},
	{"a task in a blank variable", files("kernel/spawn/s.go", spawnHome, "kernel/a/a.go", imp(fx+"/kernel/spawn")+"var _ = spawn.Go()\n"), "[spawn-result]"},
	{"a task held then blanked", files("kernel/spawn/s.go", spawnHome, "kernel/a/a.go", imp(fx+"/kernel/spawn")+"func f() { t := spawn.Go(); _ = t }\n"), "[spawn-result]"},
	{"a task held then blanked through a conversion", files("kernel/spawn/s.go", spawnHome, "kernel/a/a.go", imp(fx+"/kernel/spawn")+"func f() { t := spawn.Go(); _ = any(t) }\n"), "[spawn-result]"},
	{"a task held then blanked inside a literal", files("kernel/spawn/s.go", spawnHome, "kernel/a/a.go", imp(fx+"/kernel/spawn")+"func f() { t := spawn.Go(); _ = []any{t} }\n"), "[spawn-result]"},
	{"a task held then waited on", files("kernel/spawn/s.go", spawnHome, "kernel/a/a.go", imp(fx+"/kernel/spawn")+"func f() { t := spawn.Go(); _ = t.Wait() }\n"), ""},
	{"a task that is kept", files("kernel/spawn/s.go", spawnHome, "kernel/a/a.go", imp(fx+"/kernel/spawn")+"func f() *spawn.Task { t := spawn.Go(); return t }\n"), ""},
	{"a script built from a variable", files("kernel/proc/p.go", procHome, "kernel/a/a.go", imp(fx+"/kernel/proc")+"func f(s string) proc.Script { return proc.Script(s) }\n"), "[script-conversion]"},
	{"a script from a constant", files("kernel/proc/p.go", procHome, "kernel/a/a.go", imp(fx+"/kernel/proc")+"const c = \"echo\"\n\nfunc f() proc.Script { return proc.Script(c) }\n"), ""},
	{"a script literal", files("kernel/proc/p.go", procHome, "kernel/a/a.go", imp(fx+"/kernel/proc")+"func f() proc.Script { return \"echo\" }\n"), ""},
	{"a long process in the kernel", files("kernel/proc/p.go", procHome, "kernel/a/a.go", imp(fx+"/kernel/proc")+"func f() { proc.RunLong() }\n"), "[process-long]"},
	{"a long process in a module's test", files("kernel/proc/p.go", procHome, "modules/m/a_test.go", imp(fx+"/kernel/proc")+"func f() { proc.RunLong() }\n"), "[process-long]"},
	{"a long process as a value in a judge package that is not the sandbox", files("kernel/proc/p.go", procHome, "tools/judge/gate/a.go", imp(fx+"/kernel/proc")+"func f() any { return proc.RunLong }\n"), "[process-long]"},
	{"a long process in the judge's sandbox", files("kernel/proc/p.go", procHome, "tools/judge/sandbox/a.go", imp(fx+"/kernel/proc")+"func f() { proc.RunLong() }\n"), ""},
	{"a streamed process in the kernel", files("kernel/proc/p.go", procHome, "kernel/a/a.go", imp(fx+"/kernel/proc")+"func f() { proc.Stream() }\n"), "[process-stream]"},
	{"a streamed process in a module's test", files("kernel/proc/p.go", procHome, "modules/m/a_test.go", imp(fx+"/kernel/proc")+"func f() { proc.Stream() }\n"), "[process-stream]"},
	{"a streamed process as a value in a tool", files("kernel/proc/p.go", procHome, "tools/t/a.go", imp(fx+"/kernel/proc")+"func f() any { return proc.Stream }\n"), "[process-stream]"},
	{"a streamed process in a command's main", files("kernel/proc/p.go", procHome, "cmd/x/main.go", "package main\n\nimport \""+fx+"/kernel/proc\"\n\nfunc main() { proc.Stream() }\n"), ""},
	{"a streamed process in its home", files("kernel/proc/p.go", procHome+"\nfunc g() { Stream() }\n"), ""},
	{"a long process in its home", files("kernel/proc/p.go", procHome+"\nfunc g() { RunLong() }\n"), ""},
	{"a script converted in its home", files("kernel/proc/p.go", procHome+"\nfunc f(s string) Script { return Script(s) }\n"), ""},
	{"a package variable assigned in another package", files("kernel/a/a.go", imp("errors")+"var ErrX = errors.New(\"x\")\n",
		"kernel/b/b.go", imp(fx+"/kernel/a")+"func f() { p.ErrX = nil }\n"), "package-var"},
	{"a package variable assigned in a test", files("kernel/a/a.go", imp("errors")+"var ErrX = errors.New(\"x\")\n",
		"kernel/a/a_test.go", head+"func f() { ErrX = nil }\n"), "package-var"},
	{"a package variable whose address is taken", files("kernel/a/a.go", imp("errors")+"var ErrX = errors.New(\"x\")\n",
		"kernel/a/b.go", head+"func g() { _ = &ErrX }\n"), "package-var"},
	{"a package variable that is incremented", files("kernel/a/a.go", imp("regexp")+"var re = regexp.MustCompile(\"x\")\n", "kernel/a/b.go", head+"func g() { re = nil }\n"), "package-var"},
	{"a package variable only read", files("kernel/a/a.go", imp("errors")+"var ErrX = errors.New(\"x\")\n", "kernel/b/b.go", imp(fx+"/kernel/a")+"func f() error { return p.ErrX }\n"), ""},
	{"a table in another file that is empty", files("kernel/a/a_test.go", imp("testing")+"func TestA(t *testing.T) {\n\tfor _, c := range cases {\n\t\tt.Error(c)\n\t}\n}\n",
		"kernel/a/b_test.go", head+"var cases = []string{}\n"), "[empty-table]"},
	{"a helper in another file that never fails", files("kernel/a/a_test.go", imp("testing")+"func TestA(t *testing.T) { quiet(t) }\n",
		"kernel/a/b_test.go", imp("testing")+"func quiet(t testing.TB) { t.Log(\"x\") }\n"), "[test-assertion]"},
	{"a helper in another file that fails", files("kernel/a/a_test.go", imp("testing")+"func TestA(t *testing.T) { loud(t) }\n",
		"kernel/a/b_test.go", imp("testing")+"func loud(t testing.TB) { t.Fatal(\"x\") }\n"), ""},
	{"a helper that only calls a helper that never fails", files("kernel/a/a_test.go", imp("testing")+"func TestA(t *testing.T) { outer(t) }\n\nfunc outer(t testing.TB) { inner(t) }\n\nfunc inner(t testing.TB) { t.Log(\"x\") }\n"), "[test-assertion]"},
	{"a helper that calls itself", files("kernel/a/a_test.go", imp("testing")+"func TestA(t *testing.T) { again(t) }\n\nfunc again(t testing.TB) { again(t) }\n"), "[test-assertion]"},
	{"a vendor directory", files("vendor/x/x.go", "package x\n"), "a vendor directory"},
	{"a vendor directory with no code", files("kernel/a/a.go", "package a\n", "kernel/a/vendor/readme.txt", "x\n"), "a vendor directory"},
}

func TestCrossFileBansRefuseViolations(t *testing.T) {
	rules := repoRuleFile(t)
	for _, c := range crossFixtures {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			tree := withLib(c.files)
			got := strings.Join(mustBans(t, tree, rules), "\n")
			if layout := treeFindings(t, tree); layout != "" {
				got += "\n" + layout
			}
			if c.want == "" && strings.TrimSpace(got) != "" {
				t.Fatalf("a compliant tree was refused:\n%s", got)
			}
			if c.want != "" && !strings.Contains(got, c.want) {
				t.Fatalf("expected %q, got:\n%s", c.want, got)
			}
		})
	}
}

func withLib(files map[string]string) map[string]string {
	out := map[string]string{"internal/testlib/testlib.go": testlibStub}
	for k, v := range files {
		out[k] = v
	}
	return out
}

func mustBans(t *testing.T, files map[string]string, rules ruleFile) []string {
	t.Helper()
	got, err := scanBans(writeTree(t, files), rules)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// testlibStub is the stand-in for the test helper package in the fixtures: Check fails, Quiet never does.
const testlibStub = "package testlib\n\nimport \"testing\"\n\nfunc Check(t testing.TB) { t.Fatal(\"x\") }\n\nfunc Quiet(t testing.TB) { t.Log(\"x\") }\n"

var moreFixtures = slices.Concat(environmentFixtures, exitFixtures, httpMoreFixtures, errorTextFixtures, testShapeFixtures, packageVarFixtures)

var environmentFixtures = []banFixture{
	{"gettimeofday", code, body("_ = syscall.Gettimeofday(nil)", "syscall"), "clock"},
	{"syscall time", code, body("_, _ = syscall.Time(nil)", "syscall"), "clock"},
	{"nanosleep", code, body("_ = syscall.Nanosleep(nil, nil)", "syscall"), "sleep"},
	{"syscall setenv", code, body("_ = syscall.Setenv(\"a\", \"b\")", "syscall"), "environment"},
	{"syscall unsetenv", code, body("_ = syscall.Unsetenv(\"a\")", "syscall"), "environment"},
	{"syscall clearenv", code, body("syscall.Clearenv()", "syscall"), "environment"},
	{"clearenv", code, body("os.Clearenv()", "os"), "environment"},
	{"syscall start process", code, body("_, _, _ = syscall.StartProcess(\"x\", nil, nil)", "syscall"), "process-start"},
	{"the environment as a file", code, body("_ = \"/proc/self/environ\""), "environ-file"},
	{"the environment of a thread as a file", code, body("_ = \"/proc/thread-self/environ\""), "environ-file"},
	{"the environment of another process", code, body("_ = \"/proc/1234/environ\""), "environ-file"},
	{"the environment file by joined constants", code, imp() + "const p = \"/proc/\" + \"self/environ\"\n", "environ-file"},
	{"a path that only starts like it", code, body("_ = \"/environments\""), ""},
	{"the environment file in a file no platform builds", "kernel/a/never.go", "//go:build linux && windows\n\npackage p\n\nconst c = \"/proc/self/environ\"\n", "environ-file"},
	{"the environment file in a test", test, body("_ = \"/proc/self/environ\""), ""},
}

var exitFixtures = []banFixture{
	{"log fatal", code, body("log.Fatal(\"x\")", "log"), "log-exit"},
	{"log fatalf", code, body("log.Fatalf(\"x\")", "log"), "log-exit"},
	{"log fatalln", code, body("log.Fatalln(\"x\")", "log"), "log-exit"},
	{"log panic", code, body("log.Panic(\"x\")", "log"), "log-exit"},
	{"log panicf", code, body("log.Panicf(\"x\")", "log"), "log-exit"},
	{"log panicln", code, body("log.Panicln(\"x\")", "log"), "log-exit"},
	{"a logger that is fatal", code, imp("log") + "func f(l *log.Logger) { l.Fatal(\"x\") }\n", "log-exit"},
	{"a logger that is fatal with a format", code, imp("log") + "func f(l *log.Logger) { l.Fatalf(\"x\") }\n", "log-exit"},
	{"a logger that is fatal with a line", code, imp("log") + "func f(l *log.Logger) { l.Fatalln(\"x\") }\n", "log-exit"},
	{"a logger that panics plainly", code, imp("log") + "func f(l *log.Logger) { l.Panic(\"x\") }\n", "log-exit"},
	{"a logger that panics with a line", code, imp("log") + "func f(l *log.Logger) { l.Panicln(\"x\") }\n", "log-exit"},
	{"a logger that panics", code, imp("log") + "func f(l *log.Logger) { l.Panicf(\"x\") }\n", "log-exit"},
	{"log fatal in a test", test, body("log.Fatal(\"x\")", "log"), "log-exit"},
	{"log print is fine", code, body("log.Print(\"x\")", "log"), ""},
	{"exit in a library", code, body("os.Exit(1)", "os"), "process-exit"},
	{"syscall exit in a library", code, body("syscall.Exit(1)", "syscall"), "process-exit"},
	{"exit as a value", code, imp("os") + "func f() func(int) { return os.Exit }\n", "process-exit"},
	{"exit in main", "cmd/x/main.go", "package main\n\nimport \"os\"\n\nfunc main() { os.Exit(1) }\n", ""},
	{"goexit", code, body("runtime.Goexit()", "runtime"), "goexit"},
	{"goexit in a test", test, body("runtime.Goexit()", "runtime"), "goexit"},
	{"recover", code, head + "func f() { _ = recover() }\n", "recover"},
	{"an address range of one's own", code, imp("net/netip") + "func f() { _ = netip.MustParsePrefix(\"10.0.0.0/8\") }\n", "one-address-list"},
	{"a range written through the parser", code, imp("net/netip") + "func f() { _, _ = netip.ParsePrefix(\"10.0.0.0/8\") }\n", "one-address-written"},
	{"an address written through the parser", code, imp("net/netip") + "const a = \"10.0.0.1\"\n\nfunc f() { _, _ = netip.ParseAddr(a) }\n", "one-address-written"},
	{"a network written through the older parser", code, imp("net") + "func f() { _, _, _ = net.ParseCIDR(\"10.0.0.0/8\") }\n", "one-address-written"},
	{"a list of written ranges", code, imp("net/netip") + "func f() {\n\tfor _, s := range []string{\"10.0.0.0/8\"} {\n\t\t_, _ = netip.ParsePrefix(s)\n\t}\n}\n", "one-address-written"},
	{"an address from four numbers", code, imp("net") + "func f() { _ = net.IPv4(10, 0, 0, 1) }\n", "one-address-list"},
	{"a network written as a struct", code, imp("net") + "func f(ip net.IP) { _ = net.IPNet{IP: ip} }\n", "one-address-written"},
	{"a range an operator gave", code, imp("net/netip") + "func f(s string) { _, _ = netip.ParsePrefix(s) }\n", ""},
	{"an address built from bytes", code, imp("net/netip") + "func f() { _ = netip.AddrFrom4([4]byte{10}) }\n", "one-address-list"},
	{"a range built from an address", code, imp("net/netip") + "func f(a netip.Addr) { _ = netip.PrefixFrom(a, 8) }\n", "one-address-list"},
	{"files matched by a pattern", code, imp("path/filepath") + "func f(p string) { _, _ = filepath.Glob(p) }\n", "one-matcher"},
	{"a matcher of one's own", code, imp("path") + "func f() { _, _ = path.Match(\"a\", \"b\") }\n", "one-matcher"},
	{"recover in a deferred closure", code, head + "func f() { defer func() { _ = recover() }() }\n", "recover"},
	{"recover in a test", test, head + "func f() { defer func() { _ = recover() }() }\n", "recover"},
	{"recover in spawn", "kernel/spawn/s.go", head + "func f() { _ = recover() }\n", ""},
	{"recover in invariant", "kernel/invariant/i.go", head + "func f() { _ = recover() }\n", ""},
	{"recover in the test helpers", "internal/testlib/t.go", head + "func f() { _ = recover() }\n", ""},
	{"a local named recover", code, head + "func f() { recover := 1; _ = recover }\n", ""},
	{"expression library by its current path", code, head + "import _ \"cel.dev/cel-go/cel\"\n", "expression-library"},
	{"expression library by its current path in its home", "kernel/expression/e.go", head + "import _ \"cel.dev/cel-go/cel\"\n", ""},
}

var httpMoreFixtures = []banFixture{
	{"a reverse proxy", code, head + "import _ \"net/http/httputil\"\n", "http-proxy"},
	{"a reverse proxy in its home", "kernel/httpclient/p.go", head + "import _ \"net/http/httputil\"\n", ""},
	{"a round tripper type", code, imp("net/http") + "func f(rt http.RoundTripper) { _ = rt }\n", "http-transport"},
	{"a file transport on a file system", code, imp("net/http") + "func f() any { return http.NewFileTransportFS(nil) }\n", "http-transport"},
	{"a file transport", code, imp("net/http") + "func f() any { return http.NewFileTransport(nil) }\n", "http-transport"},
	{"a transport implemented", code, imp("net/http") + "type rt struct{}\n\nfunc (rt) RoundTrip(*http.Request) (*http.Response, error) { return nil, nil }\n", "http-roundtripper"},
	{"a transport implemented on a pointer", code, imp("net/http") + "type rt struct{}\n\nfunc (*rt) RoundTrip(r *http.Request) (*http.Response, error) { return nil, nil }\n", "http-roundtripper"},
	{"a transport in a test", test, imp("net/http") + "type rt struct{}\n\nfunc (rt) RoundTrip(*http.Request) (*http.Response, error) { return nil, nil }\n", "http-roundtripper"},
	{"a transport in its home", "kernel/httpclient/t.go", imp("net/http") + "type rt struct{}\n\nfunc (rt) RoundTrip(*http.Request) (*http.Response, error) { return nil, nil }\n", ""},
	{"a RoundTrip of another shape", code, head + "type rt struct{}\n\nfunc (rt) RoundTrip(string) {}\n", ""},
	{"a client in a parameter", code, imp("net/http") + "func f(c *http.Client) { _ = c }\n", ""},
	{"a client in a result", code, imp("net/http") + "func f() *http.Client { return nil }\n", ""},
	{"a client as a field", code, imp("net/http") + "type s struct{ c *http.Client }\n", ""},
	{"a client variable", code, imp("net/http") + "var _ *http.Client = nil\n", ""},
	{"a client value in a field", code, imp("net/http") + "type s struct{ c http.Client }\n", "http-client"},
	{"a client slice", code, imp("net/http") + "type s []http.Client\n", "http-client"},
	{"a client literal by pointer", code, imp("net/http") + "func f() *http.Client { return &http.Client{} }\n", "http-client"},
	{"a client timeout set", code, imp("net/http") + "func f(c *http.Client) { c.Timeout = 1 }\n", "http-client"},
	{"a client timeout read", code, imp("net/http") + "func f(c *http.Client) any { return c.Timeout }\n", "http-client"},
	{"a client transport set", code, imp("net/http") + "func f(c *http.Client) { c.Transport = nil }\n", "http-client"},
	{"a client redirect policy set", code, imp("net/http") + "func f(c *http.Client) { c.CheckRedirect = nil }\n", "http-client"},
	{"a client jar set", code, imp("net/http") + "func f(c *http.Client) { c.Jar = nil }\n", "http-client"},
	{"a client timeout in its home", "kernel/httpclient/c.go", imp("net/http") + "func f(c *http.Client) { c.Timeout = 1 }\n", ""},
	{"another type's Timeout field", code, head + "type s struct{ Timeout int }\n\nfunc f(x s) int { return x.Timeout }\n", ""},
	{"a client method is fine", code, imp("net/http") + "func f(c *http.Client, r *http.Request) { _, _ = c.Do(r) }\n", ""},
}

var errorTextFixtures = []banFixture{
	{"error text returned from a function", code, head + "func f(err error) string { return err.Error() }\n", "error-text"},
	{"error text assigned", code, head + "func f(err error) {\n\tmsg := err.Error()\n\t_ = msg\n}\n", "error-text"},
	{"error text joined", code, head + "func f(err error) string { return \"x: \" + err.Error() }\n", "error-text"},
	{"error text of a typed error", code, head + "type e struct{}\n\nfunc (e) Error() string { return \"\" }\n\nfunc f(x e) string { return x.Error() }\n", "error-text"},
	{"error text in a helper that returns it", code, head + "func text(err error) string { return err.Error() }\n\nfunc f(err error) bool { return text(err) == \"x\" }\n", "error-text"},
	{"error text in a method that is not Error", code, head + "type e struct{ err error }\n\nfunc (x e) Text() string { return x.err.Error() }\n", "error-text"},
	{"error text in a closure inside Error", code, head + "type e struct{ err error }\n\nfunc (x e) Error() string {\n\tf := func() string { return x.err.Error() }\n\treturn f()\n}\n", "error-text"},
	{"error text in a function value", code, head + "var _ = func(err error) string { return err.Error() }\n", "error-text"},
	{"an error handed to sprintf", code, imp("fmt") + "func f(err error) string { return fmt.Sprintf(\"%v\", err) }\n", "error-text"},
	{"an error handed to sprint", code, imp("fmt") + "func f(err error) string { return fmt.Sprint(err) }\n", "error-text"},
	{"an error handed to sprintln", code, imp("fmt") + "func f(err error) string { return fmt.Sprintln(err) }\n", "error-text"},
	{"an error handed to fprintf", code, imp("fmt", "io") + "func f(w io.Writer, err error) { _, _ = fmt.Fprintf(w, \"%v\", err) }\n", "error-text"},
	{"an error handed to fprint", code, imp("fmt", "io") + "func f(w io.Writer, err error) { _, _ = fmt.Fprint(w, err) }\n", "error-text"},
	{"an error handed to fprintln", code, imp("fmt", "io") + "func f(w io.Writer, err error) { _, _ = fmt.Fprintln(w, err) }\n", "error-text"},
	{"an error handed to append", code, imp("fmt") + "func f(b []byte, err error) []byte { return fmt.Append(b, err) }\n", "error-text"},
	{"an error handed to appendf", code, imp("fmt") + "func f(b []byte, err error) []byte { return fmt.Appendf(b, \"%v\", err) }\n", "error-text"},
	{"an error handed to appendln", code, imp("fmt") + "func f(b []byte, err error) []byte { return fmt.Appendln(b, err) }\n", "error-text"},
	{"a typed error handed to sprintf", code, imp("fmt") + "type e struct{}\n\nfunc (e) Error() string { return \"\" }\n\nfunc f(x e) string { return fmt.Sprintf(\"%v\", x) }\n", "error-text"},
	{"an error wrapped with %w", code, imp("fmt") + "func f(err error) error { return fmt.Errorf(\"x: %w\", err) }\n", ""},
	{"error text to the structured logger", code, imp("log/slog") + "func f(err error) { slog.Error(\"x\", slog.String(\"err\", err.Error())) }\n", ""},
	{"error text to a logger method", code, imp("log/slog") + "func f(l *slog.Logger, err error) { l.Info(err.Error()) }\n", ""},
	{"error text to the plain logger", code, imp("log") + "func f(err error) { log.Print(err.Error()) }\n", ""},
	{"error text to a test's Errorf", test, imp("testing") + "func f(t *testing.T, err error) { t.Errorf(\"%s\", err.Error()) }\n", ""},
	{"error text to a test's Fatal", test, imp("testing") + "func f(t testing.TB, err error) { t.Fatal(err.Error()) }\n", ""},
	{"error text in the Error method of an error type", code, head + "type e struct{ err error }\n\nfunc (x *e) Error() string { return \"x: \" + x.err.Error() }\n", ""},
	{"error text in a field of an error type", code, head + "type e struct{ msg string }\n\nfunc (*e) Error() string { return \"\" }\n\nfunc f(err error) error { return &e{msg: err.Error()} }\n", ""},
	{"error text assigned to a field of an error type", code, head + "type e struct{ msg string }\n\nfunc (*e) Error() string { return \"\" }\n\nfunc f(x *e, err error) { x.msg = err.Error() }\n", ""},
	{"error text in a field of another type", code, head + "type d struct{ msg string }\n\nfunc f(err error) d { return d{msg: err.Error()} }\n", "error-text"},
	{"error text nested in a call that is not a logger", code, imp("strings") + "func f(err error) { println(strings.ToLower(err.Error())) }\n", "error-text"},
	{"error text handed to a testing method that is not a recorder", test, imp("testing") + "func f(t *testing.T, err error) { t.Run(err.Error(), nil) }\n", "error-text"},
	{"error text in a function that is named Error and has no receiver", code, head + "func Error(err error) string { return err.Error() }\n", "error-text"},
	{"error text in the home that reads it", "tools/internal/report/r.go", head + "func Text(err error) string { return err.Error() }\n", ""},
}

var testShapeFixtures = []banFixture{
	{"skip by a generic testing value", test, imp("testing") + "func f[T testing.TB](t T) { t.Skip() }\n", "skip"},
	{"skip on a fuzz target", test, imp("testing") + "func f(f *testing.F) { f.Skip() }\n", "skip"},
	{"skip on a benchmark by name", test, imp("testing") + "func f(b *testing.B) { b.Skipf(\"x\") }\n", "skip"},
	{"an interface with skip", code, head + "type s interface{ Skip(args ...any) }\n", "interface-escape"},
	{"an interface with skipf", code, head + "type s interface{ Skipf(string, ...any) }\n", "interface-escape"},
	{"an interface with skip now", code, head + "type s interface{ SkipNow() }\n", "interface-escape"},
	{"an interface with go", code, head + "type s interface{ Go(func()) }\n", "interface-escape"},
	{"an interface that embeds the testing interface", code, imp("testing") + "type s interface {\n\ttesting.TB\n\tx()\n}\n", "interface-escape"},
	{"an inline interface with skip", code, head + "func f(s interface{ Skip() }) { _ = s }\n", "interface-escape"},
	{"an interface with other methods", code, head + "type s interface{ Run() }\n", ""},
	{"a testing value passed to the testing interface", test, imp("testing") + "func g(t testing.TB) { _ = t }\n\nfunc f(t *testing.T) { g(t) }\n", ""},
	{"a helper that takes the testing interface", test, imp("testing") + "func f(t testing.TB) { _ = t }\n", ""},
	{"a flag lookup", code, imp("flag") + "func f() any { return flag.Lookup(\"x\") }\n", "test-flags"},
	{"a flag lookup of the short flag", code, imp("flag") + "func f() any { return flag.Lookup(\"test.short\") }\n", "test-flag-names"},
	{"a flag lookup in a test", test, imp("flag") + "func f() any { return flag.Lookup(\"x\") }\n", "test-flags"},
	{"a flag set lookup", code, imp("flag") + "func f() any { return flag.CommandLine.Lookup(\"x\") }\n", "test-flags"},
	{"a flag visit", code, imp("flag") + "func f() { flag.Visit(nil) }\n", "test-flags"},
	{"a flag visit all", code, imp("flag") + "func f() { flag.VisitAll(nil) }\n", "test-flags"},
	{"a flag set visit without all", code, imp("flag") + "func f(s *flag.FlagSet) { s.Visit(nil) }\n", "test-flags"},
	{"a flag set visit", code, imp("flag") + "func f(s *flag.FlagSet) { s.VisitAll(nil) }\n", "test-flags"},
	{"the arguments in a library", code, imp("os") + "func f() []string { return os.Args }\n", "test-flags"},
	{"the arguments in main", "cmd/x/main.go", "package main\n\nimport \"os\"\n\nfunc main() { _ = os.Args }\n", ""},
	{"the name of a test flag", code, head + "const c = \"test.run\"\n", "test-flag-names"},
	{"the name of the skip flag", code, head + "const c = \"test.skip\"\n", "test-flag-names"},
	{"the name of the list flag", code, head + "const c = \"test.list\"\n", "test-flag-names"},
	{"a method found by name", code, imp("reflect") + "func f(x any) { reflect.ValueOf(x).MethodByName(\"Skip\") }\n", "reflect-methods"},
	{"a method found by index", code, imp("reflect") + "func f(x any) { reflect.ValueOf(x).Method(0) }\n", "reflect-methods"},
	{"a type method found by name", code, imp("reflect") + "func f(x any) { reflect.TypeOf(x).MethodByName(\"Skip\") }\n", "reflect-methods"},
	{"a type method found by index", code, imp("reflect") + "func f(x any) { reflect.TypeOf(x).Method(0) }\n", "reflect-methods"},
	{"a test main that does not run", test, imp("os", "testing") + "func TestMain(m *testing.M) { os.Exit(0) }\n", "testmain-exit"},
	{"a test main that runs something first", test, imp("os", "testing") + "func TestMain(m *testing.M) {\n\tprintln()\n\tos.Exit(m.Run())\n}\n", "testmain-exit"},
	{"a test main that only runs", test, imp("testing") + "func TestMain(m *testing.M) { m.Run() }\n", "testmain-exit"},
	{"a test main that returns", test, imp("testing") + "func TestMain(m *testing.M) {}\n", "testmain-exit"},
	{"a test main that exits with a sum", test, imp("os", "testing") + "func TestMain(m *testing.M) { os.Exit(m.Run() + 0) }\n", "testmain-exit"},
	{"a test that fails only under a false condition", test, imp("testing") + "func TestA(t *testing.T) {\n\tif false {\n\t\tt.Error(\"x\")\n\t}\n}\n", "test-assertion"},
	{"a test that fails only under a constant false expression", test, imp("testing") + "const off = 1 > 2\n\nfunc TestA(t *testing.T) {\n\tif off {\n\t\tt.Fatal(\"x\")\n\t}\n}\n", "test-assertion"},
	{"a test that fails only in a loop that never runs", test, imp("testing") + "func TestA(t *testing.T) {\n\tfor false {\n\t\tt.Error(\"x\")\n\t}\n}\n", "test-assertion"},
	{"a test that fails after a return", test, imp("testing") + "func TestA(t *testing.T) {\n\treturn\n\tt.Error(\"x\")\n}\n", "test-assertion"},
	{"a test that fails after a panic", test, imp("testing") + "func TestA(t *testing.T) {\n\tpanic(\"x\")\n\tt.Error(\"x\")\n}\n", "test-assertion"},
	{"a test that fails in a closure it never calls", test, imp("testing") + "func TestA(t *testing.T) {\n\tf := func() { t.Error(\"x\") }\n\t_ = f\n}\n", "test-assertion"},
	{"a test that fails in a goroutine closure", test, imp("testing") + "func TestA(t *testing.T) {\n\tgo func() { t.Error(\"x\") }()\n}\n", "test-assertion"},
	{"a test that fails in the else of a false condition", test, imp("testing") + "func TestA(t *testing.T) {\n\tif false {\n\t} else {\n\t\tt.Error(\"x\")\n\t}\n}\n", ""},
	{"a test that fails under a true condition", test, imp("testing") + "func TestA(t *testing.T) {\n\tif true {\n\t\tt.Error(\"x\")\n\t}\n}\n", ""},
	{"a test that fails in a closure it calls", test, imp("testing") + "func TestA(t *testing.T) {\n\tfunc() { t.Error(\"x\") }()\n}\n", ""},
	{"a test that defers a failure", test, imp("testing") + "func TestA(t *testing.T) {\n\tdefer t.Error(\"x\")\n}\n", ""},
	{"a test that fails in a switch case", test, imp("testing") + "func TestA(t *testing.T) {\n\tswitch {\n\tdefault:\n\t\tt.Error(\"x\")\n\t}\n}\n", ""},
	{"a test that fails in a loop", test, imp("testing") + "func TestA(t *testing.T) {\n\tfor i := 0; i < 1; i++ {\n\t\tt.Error(\"x\")\n\t}\n}\n", ""},
	{"a test that fails in a subtest function", test, imp("testing") + "func sub(t *testing.T) { t.Error(\"x\") }\n\nfunc TestA(t *testing.T) { t.Run(\"x\", sub) }\n", ""},
	{"a test that names a helper without calling it", "kernel/a/a_test.go", imp("testing", fx+"/internal/testlib") + "func TestA(t *testing.T) { _ = testlib.Check }\n", "test-assertion"},
	{"a test that calls a helper that never fails", "kernel/a/a_test.go", imp("testing", fx+"/internal/testlib") + "func TestA(t *testing.T) { testlib.Quiet(t) }\n", "test-assertion"},
	{"a test with a helper that has no testing value", test, imp("testing") + "func check() {}\n\nfunc TestA(t *testing.T) { check() }\n", "test-assertion"},
	{"a test that fails after a goto", test, imp("testing") + "func TestA(t *testing.T) {\n\tgoto end\n\tt.Error(\"x\")\nend:\n}\n", "test-assertion"},
	{"a test that fails after a break", test, imp("testing") + "func TestA(t *testing.T) {\n\tfor {\n\t\tbreak\n\t\tt.Error(\"x\")\n\t}\n}\n", "test-assertion"},
	{"a test that fails only in a cleanup closure", test, imp("testing") + "func TestA(t *testing.T) {\n\tt.Cleanup(func() { t.Error(\"x\") })\n}\n", "test-assertion"},
	{"a test with an if and else and no failure", test, imp("testing") + "func TestA(t *testing.T) {\n\tn := 1\n\tif n > 0 {\n\t} else {\n\t}\n}\n", "test-assertion"},
	{"a test with an if that has an init and no failure", test, imp("testing") + "func TestA(t *testing.T) {\n\tif n := 1; n > 5 {\n\t}\n}\n", "test-assertion"},
	{"a test whose failure is guarded by a constant-false variable", test, imp("testing") + "func TestA(t *testing.T) {\n\tok := 1 > 2\n\tif ok {\n\t\tt.Fatal(\"x\")\n\t}\n}\n", "test-assertion"},
	{"a test whose failure is guarded by a variable that is written again", test, imp("testing") + "func TestA(t *testing.T) {\n\tok := 1 > 2\n\tok = len(t.Name()) > 0\n\tif ok {\n\t\tt.Fatal(\"x\")\n\t}\n}\n", ""},
	{"a test whose failure is guarded by a variable last set to false", test, imp("testing") + "func TestA(t *testing.T) {\n\tok := 2 > 1\n\tok = 1 > 2\n\tif ok {\n\t\tt.Fatal(\"x\")\n\t}\n}\n", ""},
	{"a test whose failure is guarded by a variable whose address is taken", test, imp("testing") + "func set(b *bool) { *b = true }\n\nfunc TestA(t *testing.T) {\n\tok := 1 > 2\n\tset(&ok)\n\tif ok {\n\t\tt.Fatal(\"x\")\n\t}\n}\n", ""},
	{"a test whose failure is guarded by a constant-false variable that is negated elsewhere", test, imp("testing") + "func TestA(t *testing.T) {\n\tok := 1 > 2\n\t_ = !ok\n\tif ok {\n\t\tt.Fatal(\"x\")\n\t}\n}\n", "test-assertion"},
	{"a test whose failure is guarded by a constant-true variable", test, imp("testing") + "func TestA(t *testing.T) {\n\tok := 2 > 1\n\tif ok {\n\t\tt.Fatal(\"x\")\n\t}\n}\n", ""},
	{"a test that fails in an ordinary condition", test, imp("testing") + "func TestA(t *testing.T) {\n\tn := 1\n\tif n > 5 {\n\t\tt.Error(\"x\")\n\t}\n}\n", ""},
	{"a test that fails in the init of an if", test, imp("testing") + "func fail(t testing.TB) bool { t.Error(\"x\"); return true }\n\nfunc TestA(t *testing.T) {\n\tif ok := fail(t); ok {\n\t}\n}\n", ""},
	{"a test that fails in the condition of an if", test, imp("testing") + "func fail(t testing.TB) bool { t.Error(\"x\"); return true }\n\nfunc TestA(t *testing.T) {\n\tif fail(t) {\n\t}\n}\n", ""},
	{"a test with a helper that reaches the test through a variable", test, imp("testing") + "var gt *testing.T\n\nfunc check() { gt.Error(\"x\") }\n\nfunc TestA(t *testing.T) { check() }\n", "test-assertion"},
	{"a test that only calls a function of the standard library that takes the test", test, imp("testing", "testing/synctest") + "func TestA(t *testing.T) { synctest.Test(t, func(*testing.T) {}) }\n", "test-assertion"},
	{"a test with a table copied from a full one", test, imp("testing") + "func TestA(t *testing.T) {\n\tfull := []int{1}\n\tcases := full\n\tfor _, c := range cases {\n\t\tt.Error(c)\n\t}\n}\n", ""},
	{"a test with an empty table and other assignments", test, imp("testing") + "func TestA(t *testing.T) {\n\tn := 0\n\tn = 1\n\t_ = n\n\tcases := []int{}\n\tfor _, c := range cases {\n\t\tt.Error(c)\n\t}\n}\n", "empty-table"},
	{"a test with a table of cases that is empty", test, imp("testing") + "func TestA(t *testing.T) {\n\tfor _, c := range []int{} {\n\t\tt.Error(c)\n\t}\n}\n", "empty-table"},
	{"a test with an empty table in a variable", test, imp("testing") + "func TestA(t *testing.T) {\n\tcases := []int{}\n\tfor _, c := range cases {\n\t\tt.Error(c)\n\t}\n}\n", "empty-table"},
	{"a test with an empty map table", test, imp("testing") + "func TestA(t *testing.T) {\n\tfor name := range map[string]int{} {\n\t\tt.Error(name)\n\t}\n}\n", "empty-table"},
	{"a test with a table that is filled later", test, imp("testing") + "func TestA(t *testing.T) {\n\tcases := []int{}\n\tcases = append(cases, 1)\n\tfor _, c := range cases {\n\t\tt.Error(c)\n\t}\n}\n", ""},
	{"a test with a table of one case", test, imp("testing") + "func TestA(t *testing.T) {\n\tfor _, c := range []int{1} {\n\t\tt.Error(c)\n\t}\n}\n", ""},
	{"an empty table outside a test file", code, head + "func f() {\n\tfor range []int{} {\n\t}\n}\n", ""},
}

var packageVarFixtures = []banFixture{
	{"an error made with a constant", code, imp("errors") + "var ErrX = errors.New(\"x\")\n", ""},
	{"an error made with a named constant", code, imp("errors") + "const msg = \"x\"\n\nvar ErrX = errors.New(msg)\n", ""},
	{"an error made with a variable", code, imp("errors") + "func f(msg string) { _ = errors.New(msg) }\n\nvar ErrX = errors.New(text())\n\nfunc text() string { return \"x\" }\n", "package-var"},
	{"a regular expression made with a constant", code, imp("regexp") + "var re = regexp.MustCompile(\"x\")\n", ""},
	{"a regular expression made with a variable", code, imp("regexp") + "func pat() string { return \"x\" }\n\nvar re = regexp.MustCompile(pat())\n", "package-var"},
	{"a regular expression made with a posix compile", code, imp("regexp") + "var re = regexp.MustCompilePOSIX(\"x\")\n", "package-var"},
	{"a value made once", code, imp("sync") + "var once = sync.OnceValue(func() int { return 1 })\n", ""},
	{"values made once", code, imp("sync") + "var once = sync.OnceValues(func() (int, error) { return 1, nil })\n", ""},
	{"a value made once by a named function", code, imp("sync") + "func make1() int { return 1 }\n\nvar once = sync.OnceValue(make1)\n", "package-var"},
	{"a function made once", code, imp("sync") + "var once = sync.OnceFunc(func() {})\n", "package-var"},
	{"a blank variable that calls", code, head + "func g() int { return 1 }\n\nvar _ = g()\n", "package-var"},
	{"a typed blank variable that calls", code, imp("fmt") + "func g() fmt.Stringer { return nil }\n\nvar _ fmt.Stringer = g()\n", "package-var"},
	{"a package variable assigned in the same package", code, imp("errors") + "var ErrX = errors.New(\"x\")\n\nfunc f() { ErrX = nil }\n", "package-var"},
	{"a package variable changed through a field", code, imp("regexp") + "var re = regexp.MustCompile(\"x\")\n\nfunc f() { *re = regexp.Regexp{} }\n", "package-var"},
	{"a package variable given an operator assignment", code, imp("errors") + "var ErrX = errors.New(\"x\")\n\nfunc f() { ErrX, _ = nil, 1 }\n", "package-var"},
	{"a package variable ranged into", code, imp("errors") + "var ErrX = errors.New(\"x\")\n\nfunc f(l []error) {\n\tfor ErrX = range l {\n\t}\n}\n", "package-var"},
	{"a package variable with its address taken", code, imp("errors") + "var ErrX = errors.New(\"x\")\n\nfunc f() *error { return &ErrX }\n", "package-var"},
}

// An interface declared where it is allowed still cannot take a testing value or a wait group.
func TestInterfaceEscapeFollowsAValueIntoAnInterface(t *testing.T) {
	const iface = "package b\n\ntype Skipper interface{ Skip(args ...any) }\n\ntype Goer interface{ Go(func()) }\n"
	cases := []struct{ name, src string }{
		{"an argument", "func use(s b.Skipper) {}\n\nfunc f(t *testing.T) { use(t) }\n"},
		{"a variadic argument", "func use(s ...b.Skipper) {}\n\nfunc f(t *testing.T) { use(t) }\n"},
		{"a variable declaration", "func f(t *testing.T) { var s b.Skipper = t; _ = s }\n"},
		{"an assignment", "func f(t *testing.T, s b.Skipper) { s = t; _ = s }\n"},
		{"a conversion", "func f(t *testing.T) { _ = b.Skipper(t) }\n"},
		{"a benchmark", "func f(t *testing.B) { _ = b.Skipper(t) }\n"},
		{"a fuzz target", "func f(t *testing.F) { _ = b.Skipper(t) }\n"},
		{"a wait group", "func f(w *sync.WaitGroup) { var g b.Goer = w; _ = g }\n"},
		{"a wait group value", "func f(w sync.WaitGroup) { _ = b.Goer(&w) }\n"},
	}
	r := rule{ID: "interface-escape", Kind: "ifacemethod", Targets: []string{"Skip", "SkipNow", "Skipf", "Go"}, Scope: "all", Home: []string{"kernel/b"}, Reason: "r", Use: "u"}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := imp("sync", "testing", fx+"/kernel/b") + c.src
			src = strings.Replace(src, "package p", "package a", 1)
			root := writeTree(t, map[string]string{"kernel/b/b.go": iface, "kernel/a/a.go": src})
			s, err := scanTree(root, repoRuleFile(t))
			if err != nil {
				t.Fatal(err)
			}
			if got := banFindings(s, []rule{r}); len(got) == 0 {
				t.Fatal("a testing value or a wait group went into an interface unseen")
			}
		})
	}
}
