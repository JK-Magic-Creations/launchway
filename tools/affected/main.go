// Command affected names the packages whose tests a change can affect, for a feature branch; the joined release runs
// everything. Usage: affected CHANGED_FILES < `go list -json ./...`, run at the root of the repository.
//
// A changed file belongs to the package of its directory, or of the nearest directory above that holds one; that package and
// every package that imports it, directly or through others, its tests included, is affected. Everything is affected when the
// change touches what any test may depend on (the module files, the Makefile, a migration, a test helper, a script, a rule) or
// a file that belongs to no package, since a test may read it by its path.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/sink"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

type pkg struct {
	ImportPath, Dir                    string
	Imports, TestImports, XTestImports []string
	Module                             *struct{ Dir string }
}

// run prints the affected packages, one to a line; 2 on a usage or read error.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	out, errOut := sink.New(stdout), sink.New(stderr)
	code := 0
	names, why, err := answer(args, stdin)
	switch {
	case err != nil:
		errOut.Println("affected: " + err.Error())
		code = 2
	default:
		errOut.Println("affected: " + why)
		for _, n := range names {
			out.Println(n)
		}
	}
	if out.Err() != nil || errOut.Err() != nil {
		return 1
	}
	return code
}

func answer(args []string, stdin io.Reader) (names []string, why string, err error) {
	if len(args) != 1 {
		return nil, "", errors.New("usage: affected CHANGED_FILES < PACKAGES")
	}
	list, err := os.ReadFile(filepath.Clean(args[0]))
	if err != nil {
		return nil, "", err
	}
	var packages []pkg
	for dec := json.NewDecoder(stdin); ; {
		var p pkg
		if err = dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, "", fmt.Errorf("read the list of packages: %w", err)
		}
		packages = append(packages, p)
	}
	if len(packages) == 0 || packages[0].Module == nil {
		return nil, "", errors.New("the list of packages is empty or names no module")
	}
	names, why = affected(strings.Fields(string(list)), packages, packages[0].Module.Dir)
	return names, why, nil
}

// wide says why a changed file affects every package, or nothing when it does not.
func wide(file string) string {
	switch {
	case file == "go.mod" || file == "go.sum" || file == "Makefile":
		return file + " changed"
	case strings.Contains("/"+file, "/migrations/"):
		return "a migration changed"
	case strings.HasPrefix(file, "internal/testlib/"):
		return "a test helper changed"
	case strings.HasPrefix(file, "scripts/") || strings.HasPrefix(file, "quality/"):
		return "a script or a rule of the gates changed"
	}
	return ""
}

func affected(changed []string, packages []pkg, root string) (names []string, why string) {
	at := map[string]string{} // directory in the repository -> import path
	users := map[string][]string{}
	for _, p := range packages {
		names = append(names, p.ImportPath)
		if rel, err := filepath.Rel(root, p.Dir); err == nil {
			at[filepath.ToSlash(rel)] = p.ImportPath
		}
		for _, imported := range slices.Concat(p.Imports, p.TestImports, p.XTestImports) {
			users[imported] = append(users[imported], p.ImportPath)
		}
	}
	slices.Sort(names)
	var todo []string
	for _, file := range changed {
		if reason := wide(file); reason != "" {
			return names, "everything: " + reason
		}
		dir := path.Dir(file)
		for at[dir] == "" && dir != "." {
			dir = path.Dir(dir)
		}
		if at[dir] == "" {
			return names, "everything: " + file + " belongs to no package"
		}
		todo = append(todo, at[dir])
	}
	hit := map[string]bool{}
	for len(todo) > 0 {
		next := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if !hit[next] {
			hit[next] = true
			todo = append(todo, users[next]...)
		}
	}
	var out []string
	for _, n := range names {
		if hit[n] {
			out = append(out, n)
		}
	}
	return out, fmt.Sprintf("%d of %d packages", len(out), len(names))
}
