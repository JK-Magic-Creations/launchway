package gate_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/gate"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

var errTree = errors.New("no tree")

// files is the tree every fake export writes.
func files() map[string]string {
	return map[string]string{"scripts/second.sh": "exit 0\n", "scripts/run.sh": "run\n", "quality/rules.json": "{}\n", "app.txt": "x\n", "go.mod": "module m\n"}
}

func writeFiles(dir string, f map[string]string) error {
	for name, body := range f {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			return err
		}
	}
	return executable(filepath.Join(dir, "scripts", "run.sh"))
}

// executable adds the owner's execute bit to a file.
func executable(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return os.Chmod(path, info.Mode().Perm()|0o100)
}

func expected() []gate.Expected {
	return []gate.Expected{
		{Path: "quality/rules.json", Mode: "100644"},
		{Path: "scripts/run.sh", Mode: "100755"},
		{Path: "scripts/second.sh", Mode: "100644"},
	}
}

func protected() []string { return []string{"scripts/", "quality/", "Makefile"} }

// reference is the judge's own export of the base's protected files.
func reference(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := writeFiles(dir, files()); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestIntact(t *testing.T) {
	ref := reference(t)
	cases := map[string]struct {
		do   func(dir string) error
		want string
	}{
		"untouched": {func(string) error { return nil }, ""},
		"a rewritten file": {func(d string) error {
			return os.WriteFile(filepath.Join(d, "scripts/second.sh"), []byte("exit 1\n"), 0o600)
		}, "scripts/second.sh"},
		"a deleted file": {func(d string) error { return os.Remove(filepath.Join(d, "scripts/second.sh")) }, "scripts/second.sh"},
		"a file made a link to the same content": {func(d string) error {
			p := filepath.Join(d, "scripts/second.sh")
			if err := os.Rename(p, filepath.Join(d, "same.sh")); err != nil {
				return err
			}
			return os.Symlink("../same.sh", p)
		}, "scripts/second.sh"},
		"a file added in a protected directory": {func(d string) error { return os.WriteFile(filepath.Join(d, "scripts/extra.sh"), nil, 0o600) }, "scripts/extra.sh"},
		"a protected file made executable":      {func(d string) error { return executable(filepath.Join(d, "scripts/second.sh")) }, "scripts/second.sh (mode)"},
		"an execute bit removed":                {func(d string) error { return os.Chmod(filepath.Join(d, "scripts/run.sh"), 0o600) }, "scripts/run.sh (mode)"},
		"a link added in a protected directory": {func(d string) error { return os.Symlink("/", filepath.Join(d, "quality/root")) }, "quality/root"},
		"a protected file the base lacks":       {func(d string) error { return os.WriteFile(filepath.Join(d, "Makefile"), nil, 0o600) }, "Makefile"},
		"an unprotected file changed":           {func(d string) error { return os.WriteFile(filepath.Join(d, "app.txt"), nil, 0o600) }, ""},
	}
	for name, c := range cases {
		dir := t.TempDir()
		if err := writeFiles(dir, files()); err != nil {
			t.Fatal(err)
		}
		if err := c.do(dir); err != nil {
			t.Fatal(err)
		}
		if got := gate.Intact(dir, ref, expected(), protected()); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

// fake is a sandbox that records each spec and answers from a script. act runs with the host directories the spec
// mounts, as the command would see them.
type fake struct {
	mu    sync.Mutex
	specs []sandbox.Spec
	act   func(spec sandbox.Spec, host func(target string) string) (sandbox.Result, error)
}

func (f *fake) Run(_ context.Context, spec sandbox.Spec) (sandbox.Result, error) {
	f.mu.Lock()
	f.specs = append(f.specs, spec)
	f.mu.Unlock()
	host := func(target string) string {
		for _, m := range spec.Mounts {
			if m.Target == target {
				return m.Source
			}
		}
		return ""
	}
	if f.act == nil {
		return sandbox.Result{}, nil
	}
	return f.act(spec, host)
}

func runner(t *testing.T, f *fake) *gate.Runner {
	t.Helper()
	layout := gate.Layout{GoRoot: t.TempDir(), Tools: t.TempDir(), BuildWarm: t.TempDir(), Modules: t.TempDir(), Objects: t.TempDir()}
	return &gate.Runner{
		Sandbox: f,
		Tree:    func(_ context.Context, dir string) error { return writeFiles(dir, files()) },
		ModFiles: func(_ context.Context, dir string) error {
			return writeFiles(dir, map[string]string{"go.mod": "module m\n", "scripts/run.sh": ""})
		},
		Work:      t.TempDir(),
		Layout:    layout,
		Env:       []string{"JUDGE_COMMIT=abc"},
		Expected:  expected(),
		Reference: reference(t),
		Protected: protected(),
	}
}

func isMake(spec sandbox.Spec) bool { return spec.Program == "make" }

func TestRunnerRunsEachGateInAFreshSandbox(t *testing.T) {
	f := &fake{act: func(spec sandbox.Spec, _ func(string) string) (sandbox.Result, error) {
		if isMake(spec) && spec.Args[len(spec.Args)-1] == "second" {
			return sandbox.Result{ExitCode: 2, Stderr: []byte("second failed")}, nil
		}
		return sandbox.Result{Stdout: []byte("ok")}, nil
	}}
	r := runner(t, f)
	results, err := r.Run(t.Context(), []string{"first", "second", "test"})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 || results[0].Failed() || !results[1].Failed() || results[1].Integrity() || string(results[1].Output) != "second failed" {
		t.Fatalf("results %+v", results)
	}
	if sources := checkGateSpecs(t, f.specs); len(sources) != 3 || len(slices.Compact(slices.Sorted(slices.Values(sources)))) != 3 {
		t.Fatalf("the gates did not each have a tree of their own: %q", sources)
	}
	if entries, err := os.ReadDir(r.Work); err != nil || len(entries) != 0 {
		t.Errorf("the directories of the gates were left behind: %v %v", entries, err)
	}
}

// checkGateSpecs checks the sandbox of each gate and returns the source directories they had.
func checkGateSpecs(t *testing.T, specs []sandbox.Spec) []string {
	t.Helper()
	var sources []string
	for _, spec := range specs {
		if !isMake(spec) {
			continue
		}
		if !slices.Equal(spec.Args[:3], []string{"SHELL=/bin/sh", "MAKEFLAGS=", "--no-print-directory"}) || spec.Dir != gate.SourceDir {
			t.Errorf("the make command: %v in %s", spec.Args, spec.Dir)
		}
		for _, m := range spec.Mounts {
			if (m.Target == gate.SourceDir || m.Target == gate.SourceDir+"/bin/tools") && m.Access != sandbox.ReadOnly {
				t.Errorf("%s is writable in the verdict run", m.Target)
			}
			if m.Target == gate.SourceDir {
				sources = append(sources, m.Source)
			}
		}
		if want := spec.Args[3] == "test"; spec.Network != want {
			t.Errorf("gate %s: network %v", spec.Args[3], spec.Network)
		}
		if len(spec.Overlays) != 2 {
			t.Errorf("the caches are not overlays: %+v", spec.Overlays)
		}
	}
	return sources
}

// The proxy and certificate variables the judge was given reach the gates and the trusted steps that have the network,
// and nothing else.
func TestTheNetworkVariablesReachOnlyTheStepsWithTheNetwork(t *testing.T) {
	f := &fake{}
	r := runner(t, f)
	r.Layout.NetworkEnv = []string{"HTTPS_PROXY=http://proxy.example.invalid:3128"}
	if _, err := r.Run(t.Context(), []string{"first", "test"}); err != nil {
		t.Fatal(err)
	}
	tr := gate.Trusted{Sandbox: f, Tree: func(_ context.Context, dir string) error { return writeFiles(dir, files()) }, Work: t.TempDir(),
		GoRoot: t.TempDir(), NetworkEnv: r.Layout.NetworkEnv}
	if err := tr.Tools(t.Context(), t.TempDir(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Gates(t.Context(), t.TempDir(), false); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, s := range f.specs {
		if has := slices.Contains(s.Env, r.Layout.NetworkEnv[0]); has != s.Network {
			t.Errorf("%s %v: network %v, the proxy variable given %v", s.Program, s.Args, s.Network, has)
		} else if has {
			seen++
		}
	}
	if seen != 2 {
		t.Errorf("%d steps with the network had the variable, want the test gate and make tools", seen)
	}
	if !slices.Equal(gate.NetworkVars(), []string{"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "SSL_CERT_FILE", "SSL_CERT_DIR"}) {
		t.Errorf("the variables a step with the network may be given changed: %q", gate.NetworkVars())
	}
}

// Every gate, check and trusted step runs with the limits; a gate that went past one failed, whatever its exit status,
// and its output says which limit.
func TestAGatePastALimitFails(t *testing.T) {
	f := &fake{act: func(spec sandbox.Spec, _ func(string) string) (sandbox.Result, error) {
		if isMake(spec) && spec.Args[len(spec.Args)-1] == "first" {
			return sandbox.Result{Stdout: []byte("allocating\n"), Breach: sandbox.BreachMemory}, nil
		}
		return sandbox.Result{}, nil
	}}
	r := runner(t, f)
	results, err := r.Run(t.Context(), []string{"first", "second"})
	if err != nil {
		t.Fatal(err)
	}
	if !results[0].Failed() || !strings.Contains(string(results[0].Output), "went past its memory limit") || results[1].Failed() {
		t.Fatalf("results %+v", results)
	}
	tr := gate.Trusted{Sandbox: f, Tree: func(_ context.Context, dir string) error { return writeFiles(dir, files()) }, Work: t.TempDir(), GoRoot: t.TempDir()}
	if err := tr.Tools(t.Context(), t.TempDir(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	for _, s := range f.specs {
		if s.Limits != gate.Limits() {
			t.Errorf("%s %v ran with the limits %+v", s.Program, s.Args, s.Limits)
		}
	}
	f.act = func(sandbox.Spec, func(string) string) (sandbox.Result, error) {
		return sandbox.Result{Breach: sandbox.BreachProcesses}, nil
	}
	if err := tr.Tools(t.Context(), t.TempDir(), t.TempDir()); !errors.Is(err, gate.ErrTrusted) {
		t.Fatalf("a trusted step past a limit: %v", err)
	}
	small := sandbox.Limits{Memory: 1, Processes: 1}
	r.Layout.Limits, f.specs = small, nil
	if _, err := r.Run(t.Context(), []string{"second"}); err != nil {
		t.Fatal(err)
	}
	if f.specs[0].Limits != small {
		t.Errorf("the layout's limits were not used: %+v", f.specs[0].Limits)
	}
}

func TestOnlyTheDeclaredGatesHaveTheNetwork(t *testing.T) {
	if got := gate.NetworkGates(); !slices.Equal(got, []string{"test", "vulncheck", "web-audit"}) {
		t.Fatalf("the gates with the network changed: %q", got)
	}
	for _, g := range []string{"fmt", "lint", "arch", "secrets", "licenses", "check", "first", "web-test", "web-build", "web-dependencies", "web-e2e"} {
		if gate.NeedsNetwork(g) {
			t.Errorf("%s has the network", g)
		}
	}
}

func TestEnvironmentIsFixed(t *testing.T) {
	f := &fake{}
	r := runner(t, f)
	if _, err := r.Run(t.Context(), []string{"first"}); err != nil {
		t.Fatal(err)
	}
	env := f.specs[0].Env
	for _, want := range []string{"HOME=" + gate.HomeDir, "TMPDIR=" + gate.TempDir, "GOROOT=" + gate.GoRoot, "GOCACHE=" + gate.BuildCache,
		"GOMODCACHE=" + gate.ModCache, "GOTOOLCHAIN=local", "GOENV=off", "GOWORK=off", "GOVCS=*:off", "LAUNCHWAY_JUDGE=1",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "JUDGE_COMMIT=abc"} {
		if !slices.Contains(env, want) {
			t.Errorf("the environment lacks %s: %q", want, env)
		}
	}
	for _, e := range env {
		name, _, _ := strings.Cut(e, "=")
		if name == "SHELL" || name == "MAKEFLAGS" || name == "MAKEFILES" || name == "GOFLAGS" || name == "GATE_SKIP" {
			t.Errorf("the environment holds %s", e)
		}
	}
}

func TestRunnerStopsAtTheFirstTouch(t *testing.T) {
	f := &fake{act: func(spec sandbox.Spec, host func(string) string) (sandbox.Result, error) {
		if isMake(spec) && spec.Args[3] == "first" {
			return sandbox.Result{}, os.WriteFile(filepath.Join(host(gate.SourceDir), "scripts/second.sh"), []byte("cp saved\n"), 0o600)
		}
		return sandbox.Result{}, nil
	}}
	results, err := runner(t, f).Run(t.Context(), []string{"first", "second"})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Touched != "scripts/second.sh" {
		t.Fatalf("results %+v", results)
	}
}

// The directories of the source that a gate's work writes into (gate.SourceWrites) are a fresh copy for each gate and
// each trusted step, over the export; the rest of the source stays read-only. What a gate wrote there at a protected
// path is found after it, and what it wrote elsewhere in the copy is its own.
// webUpper is the upper directory of the copy of web/ that spec has, or "".
func webUpper(spec sandbox.Spec) string {
	for _, o := range spec.Overlays {
		if o.Target == gate.SourceDir+"/web" {
			return o.Upper
		}
	}
	return ""
}

// writeInWeb is a gate that writes, in its copy of web/, the path that writes names for it (a directory made empty
// when the path ends in a slash), and fails when it has no copy.
func writeInWeb(writes map[string]string) func(sandbox.Spec, func(string) string) (sandbox.Result, error) {
	return func(spec sandbox.Spec, _ func(string) string) (sandbox.Result, error) {
		dir := webUpper(spec)
		if !isMake(spec) {
			return sandbox.Result{}, nil
		}
		if dir == "" {
			return sandbox.Result{ExitCode: 1, Stderr: []byte("no copy of web")}, nil
		}
		w := writes[spec.Args[len(spec.Args)-1]]
		if w == "" {
			return sandbox.Result{}, nil
		}
		p := filepath.Join(dir, filepath.FromSlash(w))
		if strings.HasSuffix(w, "/") {
			return sandbox.Result{}, os.Mkdir(p, 0o750)
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			return sandbox.Result{}, err
		}
		return sandbox.Result{}, os.WriteFile(p, []byte("written\n"), 0o600)
	}
}

func TestAGateWritesOnlyItsCopyOfTheWritableDirectories(t *testing.T) {
	if got := gate.SourceWrites(); !slices.Equal(got, []string{"web"}) {
		t.Fatalf("the writable directories of the source are %q; a change of the list is reviewed here", got)
	}
	tree := files()
	tree["web/package.json"], tree["web/gates/format.ts"], tree["web/src/app.ts"] = "{}\n", "x\n", "y\n"
	f := &fake{act: writeInWeb(map[string]string{
		"first":  "node_modules",
		"second": "src/api/contract.gen.ts",
		"third":  "gates/format.ts",
		"fourth": "public/",
	})}
	r := runner(t, f)
	r.Tree = func(_ context.Context, dir string) error { return writeFiles(dir, tree) }
	r.Protected = append(protected(), "web/package.json", "web/gates/", "web/public/")
	r.Expected = append(expected(), gate.Expected{Path: "web/package.json", Mode: "100644"}, gate.Expected{Path: "web/gates/format.ts", Mode: "100644"})
	ref := reference(t)
	if err := writeFiles(ref, map[string]string{"web/package.json": "{}\n", "web/gates/format.ts": "x\n", "scripts/run.sh": "run\n"}); err != nil {
		t.Fatal(err)
	}
	r.Reference = ref
	results, err := r.Run(t.Context(), []string{"first", "second", "third"})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 || results[0].Integrity() || results[1].Integrity() || results[2].Touched != "web/gates/format.ts" {
		t.Fatalf("results %+v", results)
	}
	if results, err = r.Run(t.Context(), []string{"fourth"}); err != nil || results[0].Touched != "web/public" {
		t.Fatalf("an emptied protected directory: %+v %v", results, err)
	}
	for _, s := range f.specs {
		if dir := webUpper(s); dir == "" && s.Program == "make" {
			t.Errorf("%v ran with no copy of web", s.Args)
		}
	}
	tr := gate.Trusted{Sandbox: f, Tree: func(_ context.Context, dir string) error { return writeFiles(dir, tree) }, Work: t.TempDir(), GoRoot: t.TempDir()}
	f.specs = nil
	if err := tr.Tools(t.Context(), t.TempDir(), t.TempDir()); err != nil {
		t.Fatalf("a trusted step with no copy of web: %v", err)
	}
}

// The web packages of the tool store are a fresh writable copy for each gate (vite writes its temporary files beside
// them); the rest of the store stays read-only, and a store with no web packages gets no copy.
func TestAGateHasAWritableCopyOfTheWebPackages(t *testing.T) {
	f := &fake{}
	r := runner(t, f)
	if _, err := r.Run(t.Context(), []string{"first"}); err != nil {
		t.Fatal(err)
	}
	packages := filepath.Join(r.Layout.Tools, "web", "node_modules")
	if err := os.MkdirAll(packages, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(t.Context(), []string{"second"}); err != nil {
		t.Fatal(err)
	}
	var copies []string
	for _, s := range f.specs {
		for _, o := range s.Overlays {
			if o.Target == gate.SourceDir+"/bin/tools/web/node_modules" && o.Lower == packages {
				copies = append(copies, s.Args[len(s.Args)-1])
			}
		}
	}
	if !slices.Equal(copies, []string{"second"}) {
		t.Fatalf("the gates with a copy of the web packages: %q, want only the one whose store has them", copies)
	}
}

func TestModulesAreVerifiedFromGitAfterEachGate(t *testing.T) {
	var seen []byte
	f := &fake{act: func(spec sandbox.Spec, host func(string) string) (sandbox.Result, error) {
		if spec.Program == "go" {
			var err error
			seen, err = os.ReadFile(filepath.Join(host(gate.SourceDir), "go.mod"))
			return sandbox.Result{ExitCode: 1, Stderr: []byte("dep: dir has been modified")}, err
		}
		// the gate rewrites go.mod in its own tree; the check must not read it
		return sandbox.Result{}, os.WriteFile(filepath.Join(host(gate.SourceDir), "go.mod"), []byte("module evil\n"), 0o600)
	}}
	results, err := runner(t, f).Run(t.Context(), []string{"first", "second"})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !strings.Contains(results[0].Modules, "has been modified") {
		t.Fatalf("results %+v", results)
	}
	if string(seen) != "module m\n" {
		t.Fatalf("the check read a go.mod that is not the one from Git: %q", seen)
	}
	spec := f.specs[1]
	if slices.ContainsFunc(spec.Mounts, func(m sandbox.Mount) bool { return m.Target == gate.SourceDir && m.Access == sandbox.Writable }) || spec.Network {
		t.Fatalf("the check of the modules: %+v", spec)
	}
}

func TestTheChecksAfterAGateRun(t *testing.T) {
	r := runner(t, &fake{})
	calls := 0
	r.After = func(context.Context) string {
		calls++
		if calls == 2 {
			return "a gate tool changed while the gates ran"
		}
		return ""
	}
	results, err := r.Run(t.Context(), []string{"a", "b", "c"})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[1].Other != "a gate tool changed while the gates ran" || !results[1].Integrity() {
		t.Fatalf("results %+v", results)
	}
}

func TestOwnRunHasAWritableCopyOfTheTools(t *testing.T) {
	f := &fake{}
	r := runner(t, f)
	r.OwnTools = true
	if _, err := r.Run(t.Context(), []string{"first"}); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(f.specs[0].Overlays, func(o sandbox.Overlay) bool {
		return o.Target == gate.SourceDir+"/bin/tools" && o.Lower == r.Layout.Tools
	}) {
		t.Fatalf("no overlay of the tools: %+v", f.specs[0].Overlays)
	}
}

func TestARunThatCannotStartIsAnError(t *testing.T) {
	r := runner(t, &fake{act: func(sandbox.Spec, func(string) string) (sandbox.Result, error) { return sandbox.Result{}, errTree }})
	if _, err := r.Run(t.Context(), []string{"first"}); !errors.Is(err, errTree) {
		t.Fatalf("got %v", err)
	}
	r = runner(t, &fake{})
	r.Tree = func(context.Context, string) error { return errTree }
	if _, err := r.Run(t.Context(), []string{"first"}); !errors.Is(err, errTree) {
		t.Fatalf("an export that fails: %v", err)
	}
}

func TestTrustedSteps(t *testing.T) {
	f := &fake{act: func(spec sandbox.Spec, _ func(string) string) (sandbox.Result, error) {
		if slices.Contains(spec.Args, "gates") {
			return sandbox.Result{Stdout: []byte("fmt vet test\n")}, nil
		}
		return sandbox.Result{}, nil
	}}
	// An export makes its directory and refuses one that is there, as the judge's does.
	tr := gate.Trusted{Sandbox: f, Tree: func(_ context.Context, dir string) error {
		if _, err := os.Stat(dir); err == nil {
			return errors.New("the directory for an export exists already")
		}
		return writeFiles(dir, files())
	}, Work: t.TempDir(), GoRoot: t.TempDir()}
	store, warm, mods := t.TempDir(), t.TempDir(), t.TempDir()
	if err := tr.Tools(t.Context(), store, mods); err != nil {
		t.Fatal(err)
	}
	list, err := tr.Gates(t.Context(), store, false)
	if err != nil || !slices.Equal(list, []string{"fmt", "vet", "test"}) {
		t.Fatalf("gates %q %v", list, err)
	}
	if err := tr.Warm(t.Context(), store, warm, mods); err != nil {
		t.Fatal(err)
	}
	if err := tr.Modules(t.Context(), tr.Tree, mods); err != nil {
		t.Fatal(err)
	}
	checkTrustedNetwork(t, f.specs)
	// The whole module graph is fetched: a gate with no network (tidy) reads the modules of the dependencies' tests.
	if !slices.ContainsFunc(f.specs, func(s sandbox.Spec) bool {
		return s.Program == "go" && slices.Equal(s.Args, []string{"mod", "download", "-modfile=" + gate.ModFileDir + "/go.mod", "all"})
	}) {
		t.Error("the module step does not download the whole module graph")
	}
	f.act = func(sandbox.Spec, func(string) string) (sandbox.Result, error) {
		return sandbox.Result{Stdout: []byte("fmt; rm -rf /\n")}, nil
	}
	if _, err := tr.Gates(t.Context(), store, true); !errors.Is(err, gate.ErrGateName) {
		t.Fatalf("a gate list with a name that is not a gate: %v", err)
	}
	f.act = func(sandbox.Spec, func(string) string) (sandbox.Result, error) {
		return sandbox.Result{ExitCode: 2}, nil
	}
	if list, err := tr.Gates(t.Context(), store, true); err != nil || list != nil {
		t.Fatalf("a Makefile with no gates target: %q %v", list, err)
	}
	if err := tr.Tools(t.Context(), store, mods); !errors.Is(err, gate.ErrTrusted) {
		t.Fatalf("a failed tool build: %v", err)
	}
}

// checkTrustedNetwork checks that the steps that fetch have the network and the ones that only read do not.
func checkTrustedNetwork(t *testing.T, specs []sandbox.Spec) {
	t.Helper()
	for _, spec := range specs {
		if spec.Args[len(spec.Args)-1] == "gates" || slices.Contains(spec.Args, "-n") {
			if spec.Network {
				t.Errorf("the gate list was read with the network")
			}
			continue
		}
		if !spec.Network {
			t.Errorf("a trusted step has no network: %v", spec.Args)
		}
	}
}

// Nothing a gate may write is shared with another gate or outlives it: each writable mount and each overlay's upper
// and work directory of a gate, its checks included, is a directory of that gate alone, gone when the gate ends. The
// database's socket directory, which every gate of a run sees, is read-only to them.
func TestNothingWritableIsSharedBetweenGatesOrOutlivesOne(t *testing.T) {
	f := &fake{}
	r := runner(t, f)
	r.Layout.Database = t.TempDir()
	if _, err := r.Run(t.Context(), []string{"first", "second"}); err != nil {
		t.Fatal(err)
	}
	owner := map[string]string{} // a writable directory, and the gate that wrote it
	for _, s := range f.specs {
		gateName := s.Args[len(s.Args)-1]
		var writable []string
		for _, m := range s.Mounts {
			if m.Access == sandbox.Writable {
				writable = append(writable, m.Source)
			}
		}
		for _, o := range s.Overlays {
			writable = append(writable, o.Upper, o.Work)
		}
		for _, w := range writable {
			if rel, err := filepath.Rel(r.Work, w); err != nil || rel == "." || strings.HasPrefix(rel, "..") {
				t.Errorf("%s %v writes %s, which is not a directory of its own run", s.Program, s.Args, w)
			}
			if _, err := os.Stat(w); err == nil {
				t.Errorf("%s, written by %s %v, outlives it", w, s.Program, s.Args)
			}
			if s.Program == "make" {
				if other, ok := owner[w]; ok && other != gateName {
					t.Errorf("%s is writable to both %s and %s", w, other, gateName)
				}
				owner[w] = gateName
			}
		}
	}
	if len(owner) == 0 {
		t.Fatal("no gate ran")
	}
}
