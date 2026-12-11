// Command covercheck judges a `go test -cover` report, read from standard input,
// against the coverage floor of the rules file. Usage: covercheck RULES_FILE < REPORT
package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/jk-magic-creations/launchway-kernel/tools/covercheck/check"
	"github.com/jk-magic-creations/launchway-kernel/tools/internal/sink"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run returns the exit code: 0 when every package meets the floor, 1 when one does not
// (or output cannot be written), 2 on a usage or read error.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	out, errOut := sink.New(stdout), sink.New(stderr)
	code := judge(args, stdin, out, errOut)
	if out.Err() != nil || errOut.Err() != nil {
		return 1
	}
	return code
}

func judge(args []string, stdin io.Reader, out, errOut *sink.Sink) int {
	if len(args) != 1 {
		errOut.Println("usage: covercheck RULES_FILE < REPORT")
		return 2
	}
	floor, err := readFloor(args[0])
	if err != nil {
		errOut.Println(err)
		return 2
	}
	exempt, err := generatedOnly(args[0])
	if err != nil {
		errOut.Println(err)
		return 2
	}
	res, err := check.Check(stdin, floor, exempt)
	if err != nil {
		errOut.Println(err)
		return 2
	}
	for _, p := range res.Problems {
		errOut.Println(p)
	}
	if len(res.Problems) > 0 {
		return 1
	}
	out.Printf("covercheck: %d packages at or above %.0f%%\n", res.Measured, floor)
	return 0
}

func readFloor(path string) (floor float64, err error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return 0, fmt.Errorf("open the rules directory: %w", err)
	}
	defer func() {
		if closeErr := root.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("close the rules directory: %w", closeErr)
		}
	}()
	file, err := root.Open(filepath.Base(path))
	if err != nil {
		return 0, fmt.Errorf("open the rules file: %w", err)
	}
	floor, err = check.FloorFromRules(file)
	if closeErr := file.Close(); err == nil && closeErr != nil {
		err = fmt.Errorf("close the rules file: %w", closeErr)
	}
	return floor, err
}

// generatedOnly says, for a package of the report, whether every Go file in its directory is on the generated-files list
// of the rules file: such a package holds nothing a person wrote and is exercised by the tests of its callers. One
// hand-written file (a test file too) in the directory, or a directory with no Go file, and the floor applies. The
// repository root is the parent of the rules file's directory.
func generatedOnly(rulesPath string) (func(string) bool, error) {
	rootDir := filepath.Dir(filepath.Dir(filepath.Clean(rulesPath)))
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, fmt.Errorf("open the repository root: %w", err)
	}
	rel, err := filepath.Rel(rootDir, filepath.Clean(rulesPath))
	if err != nil {
		return nil, fmt.Errorf("place the rules file: %w", err)
	}
	rules, err := root.Open(rel)
	if err != nil {
		return nil, fmt.Errorf("open the rules file: %w", err)
	}
	listed, err := check.GeneratedFromRules(rules)
	if cerr := rules.Close(); err == nil && cerr != nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	mod, err := fs.ReadFile(root.FS(), "go.mod")
	if err != nil {
		return nil, fmt.Errorf("read go.mod: %w", err)
	}
	parsed := modfile.ModulePath(mod)
	if parsed == "" {
		return nil, fmt.Errorf("go.mod names no module")
	}
	return func(pkg string) bool {
		dir, ok := strings.CutPrefix(pkg, parsed+"/")
		if !ok {
			return false
		}
		entries, rerr := fs.ReadDir(root.FS(), dir)
		if rerr != nil {
			return false
		}
		goFiles := 0
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
				continue
			}
			goFiles++
			if !slices.Contains(listed, dir+"/"+e.Name()) {
				return false
			}
		}
		return goFiles > 0
	}, nil
}
