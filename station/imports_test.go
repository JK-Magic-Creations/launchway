package station

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// module is the path of the repository's module, the prefix of every package of the repository.
const module = "github.com/jk-magic-creations/launchway-kernel"

// allowed are the packages outside the standard library that the Station program may import: the module's home packages for what
// the rules keep out of ordinary code (goroutines, time, waiting, HTTP, invariants, starting a process) and the signing package both
// ends use; kernel/awsauth and kernel/blob/sigv4 are the one AWS identity and request signature of the server and the Station. kernel/proc is the home for starting a process, as the others are homes for goroutines, time, waiting and HTTP; the
// process-stream ban still lets only a command's main call its Stream, so the Station's streamed runner is made in cmd/station.
var allowed = []string{
	"github.com/google/uuid",
	module + "/kernel/access/stationkey",
	module + "/kernel/awsauth",
	module + "/kernel/blob/sigv4",
	module + "/kernel/clock",
	module + "/kernel/credshape", // a standard-library-only leaf: what a report hides is held to it by a test
	module + "/kernel/httpclient",
	module + "/kernel/pattern", // a standard-library-only leaf: the server and the Station match a name against a pattern the same way
	module + "/kernel/observe", // a standard-library-only leaf, used so that one scrubber protects both programs' logs
	module + "/kernel/invariant",
	module + "/kernel/proc",
	module + "/kernel/spawn",
	module + "/kernel/wait",
}

// TestEveryImportOfTheStationProgramIsAllowed reads the imports of every Go file of the Station tree and of its command, tests
// included, and refuses one that is neither the standard library, one of the allowed packages, nor part of the Station tree.
func TestEveryImportOfTheStationProgramIsAllowed(t *testing.T) {
	for _, root := range []string{".", filepath.Join("..", "cmd", "station")} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(path) != ".go" {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			for _, spec := range file.Imports {
				p, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return fmt.Errorf("%s: %w", path, err)
				}
				if !allowedImport(path, p) {
					t.Errorf("%s imports %s, which the Station program may not import", path, p)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// kubernetesModules are the Kubernetes client modules the executor in station/kubernetes may import, and only there: the client, the API
// types, the machinery they share and the streams of exec. Nothing else of the Station tree may reach a cluster's client.
var kubernetesModules = []string{"k8s.io/client-go", "k8s.io/api", "k8s.io/apimachinery", "k8s.io/streaming"}

// allowedImport says whether an import of the Station program, made by the file at path, is one it may make: a standard library path has
// no dot in its first element, the Kubernetes client modules only in station/kubernetes, kernel/keys only in station/secrets, and every other path must be on the list or in
// the Station tree itself.
func allowedImport(path, p string) bool {
	first, _, _ := strings.Cut(p, "/")
	if !strings.Contains(first, ".") {
		return true
	}
	if slices.ContainsFunc(kubernetesModules, func(m string) bool { return p == m || strings.HasPrefix(p, m+"/") }) {
		return strings.HasPrefix(filepath.ToSlash(path), "kubernetes/")
	}
	if p == "golang.org/x/sys/unix" { // the netlink numbers of the metadata guard, which only the program's own holder speaks
		return slices.Contains([]string{"../cmd/station/netfilter_linux.go", "../cmd/station/netguard_linux.go"}, filepath.ToSlash(path))
	}
	if p == module+"/kernel/keys" { // the shared form of a secret reference, which imports nothing of the repository, only for the store layer
		return strings.HasPrefix(filepath.ToSlash(path), "secrets/")
	}
	return slices.Contains(allowed, p) || strings.HasPrefix(p, module+"/station/") || p == module+"/station"
}
