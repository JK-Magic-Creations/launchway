// Command protect judges a change to the gate files. Usage: protect BASE_DIR HEAD_DIR, where BASE_DIR
// holds the tree at the merge base and HEAD_DIR the tree of the change. It prints each loosening and
// exits 1 if there is any (2 when a tree could not be read). The judge (scripts/ci/judge.sh) builds this command from the base revision
// and runs it, so a change cannot weaken the judge that judges it.
package main

import (
	"io"
	"os"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/sink"
	"github.com/jk-magic-creations/launchway-kernel/tools/protect/check"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run returns 0 when nothing is loosened, 1 when something is, and 2 on a usage or read error.
func run(args []string, stdout, stderr io.Writer) int {
	out, errOut := sink.New(stdout), sink.New(stderr)
	code := judge(args, out, errOut)
	if out.Err() != nil || errOut.Err() != nil {
		return 1
	}
	return code
}

func judge(args []string, out, errOut *sink.Sink) int {
	if len(args) != 2 {
		errOut.Println("usage: protect BASE_DIR HEAD_DIR")
		return 2
	}
	base, err := check.ReadTree(args[0])
	if err != nil {
		errOut.Println(err)
		return 2
	}
	head, err := check.ReadTree(args[1])
	if err != nil {
		errOut.Println(err)
		return 2
	}
	recipes := check.Recipes(base, head)
	for _, r := range recipes {
		out.Println(r)
	}
	findings := check.Compare(base, head)
	for _, f := range findings {
		errOut.Println(f)
	}
	if len(findings) > 0 {
		errOut.Printf("protect: %d loosening(s) of the gates; a change may add rules, targets and gates and make limits stricter, never the reverse\n", len(findings))
		return 1
	}
	if len(recipes) > 0 {
		out.Printf("protect: %d gate recipe line(s) changed, shown above verbatim and not judged here\n", len(recipes))
		return 0
	}
	out.Printf("protect: no gate was loosened (%d protected files compared)\n", len(head))
	return 0
}
