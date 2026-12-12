// Command inventory writes docs/reference/data-inventory.md from the classes declared in the migrations and the kinds of store
// registered in quality/stores.json. With -check it writes nothing and fails when the committed page differs from what it would write,
// as `make generated` needs. A declaration that breaks a rule stops it: the page is only made from a set that passes.
// Usage: inventory [-check]
package main

import (
	"bytes"
	"flag"
	"io"
	"os"
	"path/filepath"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"
	"github.com/jk-magic-creations/launchway-kernel/tools/internal/sink"
	"github.com/jk-magic-creations/launchway-kernel/tools/migcheck"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run returns 0 when the page was written (or is current, with -check), 1 when it is stale or cannot be made, and 2 on a usage error.
func run(args []string, stdout, stderr io.Writer) int {
	out, errOut := sink.New(stdout), sink.New(stderr)
	code := judge(args, out, errOut)
	if out.Err() != nil || errOut.Err() != nil {
		return 1
	}
	return code
}

func judge(args []string, out, errOut *sink.Sink) int {
	flags := flag.NewFlagSet("inventory", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	check := flags.Bool("check", false, "write nothing; fail when the page is stale")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		errOut.Println("usage: inventory [-check]")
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
	want, problems, err := migcheck.Inventory(root.Name())
	if err != nil {
		errOut.Println("inventory: " + report.Text(err))
		return 1
	}
	if len(problems) > 0 {
		for _, p := range problems {
			errOut.Println("inventory: " + p.String())
		}
		errOut.Println("inventory: the declarations break the rules above, so there is nothing true to write down")
		return 1
	}
	target := filepath.ToSlash(migcheck.InventoryPath)
	if *check {
		have, rerr := root.ReadFile(target)
		if rerr != nil {
			errOut.Println("inventory: " + target + " is missing (run make data-inventory): " + report.Text(rerr))
			return 1
		}
		if !bytes.Equal(have, want) {
			errOut.Println("inventory: " + target + " is stale: it differs from what the declarations say now (run make data-inventory)")
			return 1
		}
		out.Println("inventory: " + target + " is current")
		return 0
	}
	if err = root.WriteFile(target, want, 0o600); err != nil {
		errOut.Println("inventory: " + report.Text(err))
		return 1
	}
	out.Println("inventory: wrote " + target)
	return 0
}
