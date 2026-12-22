// Command doccheck refuses broken relative links and anchors in the Markdown under a directory, and names and source
// paths that a page of what is built quotes and the directory does not hold.
// Usage: doccheck DIRECTORY
package main

import (
	"os"

	"io"

	"github.com/jk-magic-creations/launchway-kernel/tools/doccheck/check"
	"github.com/jk-magic-creations/launchway-kernel/tools/internal/sink"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run returns 0 when every link resolves, 1 when one does not (or output cannot be written),
// 2 on a usage or read error.
func run(args []string, stdout, stderr io.Writer) int {
	out, errOut := sink.New(stdout), sink.New(stderr)
	code := judge(args, out, errOut)
	if out.Err() != nil || errOut.Err() != nil {
		return 1
	}
	return code
}

func judge(args []string, out, errOut *sink.Sink) int {
	if len(args) != 1 {
		errOut.Println("usage: doccheck DIRECTORY")
		return 2
	}
	problems, err := check.Links(args[0])
	if err != nil {
		errOut.Println(err)
		return 2
	}
	quotes, err := check.Quotes(args[0])
	if err != nil {
		errOut.Println(err)
		return 2
	}
	problems = append(problems, quotes...)
	for _, p := range problems {
		errOut.Println(p)
	}
	if len(problems) > 0 {
		return 1
	}
	out.Println("doccheck: every relative link resolves and every quoted name is there")
	return 0
}
