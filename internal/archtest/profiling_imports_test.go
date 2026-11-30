package archtest

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Profiles are served by internal/profiling and nowhere else, on a listener of their own, behind a token of their own.
//
//   - net/http/pprof is imported by no package at all: its init registers routes on http.DefaultServeMux, and
//     anything that ever serves that mux (a stray http.ListenAndServe(addr, nil)) would then publish the
//     profiles of the process. internal/profiling uses runtime/pprof and mounts its own handler instead.
//   - runtime/pprof and runtime/trace are imported by internal/profiling only, so a second way to expose a
//     profile cannot appear without this test saying so.
const profilingPackage = "internal/profiling"

var profilingForbidden = map[string]string{
	"net/http/pprof": "registers its routes on http.DefaultServeMux as a side effect of import; use internal/profiling",
	"runtime/pprof":  "profiles are served by internal/profiling only",
	"runtime/trace":  "execution traces are served by internal/profiling only",
}

// profilingViolations lists what a file with this source (in the directory pkg, module-relative) breaks.
func profilingViolations(pkg, name string, src any) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		why, bad := profilingForbidden[p]
		if !bad || (pkg == profilingPackage && p != "net/http/pprof") {
			continue
		}
		out = append(out, name+" imports "+p+": "+why)
	}
	return out, nil
}

func TestProfilingViolationsAreFound(t *testing.T) {
	for _, tc := range []struct {
		pkg, src string
		want     int
	}{
		{"internal/api", `package x; import _ "net/http/pprof"`, 1},
		{"internal/profiling", `package x; import "net/http/pprof"`, 1},
		{"cmd/launchway", `package x; import "runtime/pprof"`, 1},
		{"internal/engine", `package x; import ("runtime/trace"; _ "net/http/pprof")`, 2},
		{"internal/profiling", `package x; import ("runtime/pprof"; "runtime/trace")`, 0},
		{"internal/api", `package x; import "net/http"`, 0},
	} {
		got, err := profilingViolations(tc.pkg, "f.go", tc.src)
		if err != nil || len(got) != tc.want {
			t.Errorf("%s %q: %v, %v; want %d", tc.pkg, tc.src, got, err, tc.want)
		}
	}
}

func TestOnlyTheProfilingPackageServesProfiles(t *testing.T) {
	root := repoRoot(t)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch {
			case path != root && strings.HasPrefix(d.Name(), "."), d.Name() == "node_modules", d.Name() == "vendor", d.Name() == "bin", d.Name() == "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		bad, perr := profilingViolations(filepath.ToSlash(rel), path, nil)
		if perr != nil {
			return nil // a file that does not parse is another test's finding
		}
		for _, b := range bad {
			t.Error(strings.TrimPrefix(b, root+"/"))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The source scan above sees what this repository imports. A dependency can register handlers on the default
// mux too (net/http/pprof and expvar both do, as a side effect of being imported), and nothing in the repository
// would show it. So the dependency graph of the binary is held to the same rule: neither package is in it.
//
// What a profile may carry, for whoever adds to the product: gRPC puts method names in profiler labels, and an
// execution trace would carry the names of tracing spans if spans were ever emitted in a process that serves
// profiles. Neither holds a secret today; a label must never hold a Repository name, a person or a value.
func TestBinaryDependsOnNoPackageThatRegistersDebugHandlers(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "./cmd/launchway")
	cmd.Dir = repoRoot(t)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -deps ./cmd/launchway: %v", err)
	}
	deps := strings.Fields(string(out))
	if len(deps) < 100 {
		t.Fatalf("go list returned %d packages; the check would pass for the wrong reason", len(deps))
	}
	for _, d := range deps {
		if d == "net/http/pprof" || d == "expvar" {
			t.Errorf("the binary depends on %s, which registers handlers on http.DefaultServeMux when imported: find which dependency brings it (go mod why -m / go list -deps -f) and remove it", d)
		}
	}
}
