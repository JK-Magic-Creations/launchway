// Command walltable writes the call table of each module's generated query package, to calls.go in a directory named for the
// package with "calls" added: notesdb gets notesdbcalls. The table of a module's queries (modules/<module>/.../<pkg>) is
// written under the test library, to internal/testlib/modulecalls/<module>/<pkg>calls, so that only tests can import it (the
// import rule "test helpers are for test files only"); the table of a queries package of the test library itself is written
// beside it.
// With -check it writes nothing and fails when a file differs from what it would write, as `make generated` needs.
// The packages are found, not listed: every output directory of sqlc.yaml that quality/rules.json does not name as a system
// or fixture query directory (migrations.query_dirs) is a module's, so a module's queries cannot be left out of the check.
// Usage: walltable [-check]
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"
	"github.com/jk-magic-creations/launchway-kernel/tools/internal/sink"
	"github.com/jk-magic-creations/launchway-kernel/tools/walltable/gen"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run returns 0 when every table was written (or is current, with -check), 1 when one is stale or cannot be made, and 2 on
// a usage error.
func run(args []string, stdout, stderr io.Writer) int {
	out, errOut := sink.New(stdout), sink.New(stderr)
	code := judge(args, out, errOut)
	if out.Err() != nil || errOut.Err() != nil {
		return 1
	}
	return code
}

func judge(args []string, out, errOut *sink.Sink) int {
	flags := flag.NewFlagSet("walltable", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	check := flags.Bool("check", false, "write nothing; fail when a table is stale")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		errOut.Println("usage: walltable [-check]")
		return 2
	}
	root, err := os.OpenRoot(".")
	if err != nil {
		errOut.Println(report.Text(err))
		return 1
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			errOut.Println(report.Text(cerr))
		}
	}()
	dirs, err := modulePackages(root)
	if err != nil {
		errOut.Println(report.Text(err))
		return 1
	}
	if len(dirs) == 0 {
		errOut.Println("walltable: sqlc.yaml names no module's queries: a check that sees nothing passes nothing")
		return 1
	}
	targets, msg := tableDirs(dirs)
	if msg != "" {
		errOut.Println(msg)
		return 1
	}
	status := 0
	for _, dir := range dirs {
		if msg := table(root, dir, targets[dir], *check); msg != "" {
			errOut.Println(msg)
			status = 1
		} else {
			out.Printf("walltable: %s\n", dir)
		}
	}
	for _, msg := range strays(root, targets) {
		errOut.Println(msg)
		status = 1
	}
	return status
}

// strays are the files under the directory of the modules' tables that the tool does not write: a table left by a module that is
// gone, a file beside a table, a table written by hand. Only the tool writes there, so nothing there escapes generation.
func strays(root *os.Root, targets map[string]string) []string {
	want := map[string]bool{}
	for _, dir := range targets {
		want[path.Join(dir, "calls.go")] = true
	}
	var out []string
	err := fs.WalkDir(root.FS(), moduleCalls, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || want[name] {
			return err
		}
		out = append(out, fmt.Sprintf("walltable: %s is under %s and the tool did not write it: remove it, or add its queries to sqlc.yaml (run make generate)", name, moduleCalls))
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		out = append(out, "walltable: "+report.Text(err))
	}
	return out
}

// Where the tables go: a module's under the test library, one directory for each module.
const (
	modulesDir  = "modules"
	testLibrary = "internal/testlib"
	moduleCalls = "internal/testlib/modulecalls"
)

// tableDirs is the directory of the table of each queries package, or what is wrong: a package that is neither a module's nor
// the test library's has no place for its table, and two packages whose tables would be one directory are refused.
func tableDirs(dirs []string) (map[string]string, string) {
	out, owner := map[string]string{}, map[string]string{}
	for _, dir := range dirs {
		var target string
		parts := strings.Split(dir, "/")
		switch {
		case dir == testLibrary || strings.HasPrefix(dir, testLibrary+"/"):
			target = dir + "calls"
		case len(parts) >= 3 && parts[0] == modulesDir:
			target = path.Join(moduleCalls, parts[1], path.Base(dir)+"calls")
		default:
			return nil, fmt.Sprintf("walltable: %s is a queries package of no module: a module's queries are in its directory under %s/<module>/, and the kernel's are named in quality/rules.json (migrations.query_dirs)", dir, modulesDir)
		}
		if other, taken := owner[target]; taken {
			return nil, fmt.Sprintf("walltable: %s and %s would share the table %s: give the packages of one module different names", other, dir, target)
		}
		owner[target], out[dir] = dir, target
	}
	return out, ""
}

// table writes (or checks) the table of one package into its directory and returns what is wrong, or "".
func table(root *os.Root, dir, tableDir string, check bool) string {
	cfg := &packages.Config{Mode: packages.NeedName | packages.NeedTypes | packages.NeedModule | packages.NeedImports | packages.NeedDeps | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypesInfo, Dir: root.Name()}
	pkgs, err := packages.Load(cfg, "./"+path.Clean(dir))
	if err != nil || len(pkgs) != 1 {
		return fmt.Sprintf("walltable: load %s: %d packages, %s", dir, len(pkgs), textOf(err))
	}
	if len(pkgs[0].Errors) > 0 {
		return fmt.Sprintf("walltable: %s does not compile: %s", dir, pkgs[0].Errors[0].Msg)
	}
	name := pkgs[0].Name + "calls"
	want, err := gen.Render(pkgs[0], name)
	if err != nil {
		return "walltable: " + report.Text(err)
	}
	target := filepath.ToSlash(filepath.Join(tableDir, "calls.go"))
	if check {
		have, rerr := root.ReadFile(target)
		if rerr != nil {
			return fmt.Sprintf("walltable: %s is missing (run make generate): %s", target, report.Text(rerr))
		}
		if !bytes.Equal(have, want) {
			return fmt.Sprintf("walltable: %s is stale: it differs from what the generator writes now (run make generate)", target)
		}
		return ""
	}
	if err = root.MkdirAll(path.Dir(target), 0o750); err != nil {
		return "walltable: " + report.Text(err)
	}
	if err = root.WriteFile(target, want, 0o600); err != nil {
		return "walltable: " + report.Text(err)
	}
	return ""
}

// textOf is the text of an error that may be nil, for a line of the report.
func textOf(err error) string {
	if err == nil {
		return "no error"
	}
	return report.Text(err)
}

// modulePackages are the output directories of sqlc.yaml that are a module's: all but the ones the rules file lists.
func modulePackages(root *os.Root) ([]string, error) {
	text, err := root.ReadFile("sqlc.yaml")
	if err != nil {
		return nil, err
	}
	var cfg struct {
		SQL []struct {
			Gen struct {
				Go struct {
					Out string `yaml:"out"`
				} `yaml:"go"`
			} `yaml:"gen"`
		} `yaml:"sql"`
	}
	if err = yaml.Unmarshal(text, &cfg); err != nil {
		return nil, err
	}
	raw, err := root.ReadFile("quality/rules.json")
	if err != nil {
		return nil, err
	}
	var rules struct {
		Migrations struct {
			QueryDirs []struct {
				Out string `json:"out"`
			} `json:"query_dirs"`
		} `json:"migrations"`
	}
	if err = json.Unmarshal(raw, &rules); err != nil {
		return nil, err
	}
	var own []string
	for _, q := range rules.Migrations.QueryDirs {
		own = append(own, path.Clean(q.Out))
	}
	var out []string
	for _, e := range cfg.SQL {
		if dir := path.Clean(e.Gen.Go.Out); !slices.Contains(own, dir) {
			out = append(out, dir)
		}
	}
	slices.Sort(out)
	return out, nil
}
