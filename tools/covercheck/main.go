// Command covercheck judges a `go test -cover` report, read from standard input,
// against the coverage floor. Usage: covercheck < REPORT
package main

import (
	"io"
	"os"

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
	if len(args) != 0 {
		errOut.Println("usage: covercheck < REPORT")
		return 2
	}
	res, err := check.Check(stdin, check.Floor)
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
	out.Printf("covercheck: %d packages at or above %.0f%%\n", res.Measured, check.Floor)
	return 0
}
