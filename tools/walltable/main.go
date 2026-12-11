// Command walltable writes the call table of each generated query package named on the command line (a directory of the
// repository), to calls.go in a sibling directory named for the package with "calls" added: notesdb gets notesdbcalls.
// With -check it writes nothing and fails when a file differs from what it would write, as `make generated` needs.
// Usage: walltable [-check] QUERY_DIR...
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"

	"golang.org/x/tools/go/packages"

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
	if err := flags.Parse(args); err != nil || flags.NArg() == 0 {
		errOut.Println("usage: walltable [-check] QUERY_DIR...")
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
	status := 0
	for _, dir := range flags.Args() {
		if msg := table(root, dir, *check); msg != "" {
			errOut.Println(msg)
			status = 1
		} else {
			out.Printf("walltable: %s\n", dir)
		}
	}
	return status
}

// table writes (or checks) the table of one package and returns what is wrong, or "".
func table(root *os.Root, dir string, check bool) string {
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
	target := filepath.ToSlash(filepath.Join(dir+"calls", "calls.go"))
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
