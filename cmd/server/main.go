// Command server is a placeholder that proves the repository builds, tests and runs.
// It carries no product code.
package main

import (
	"fmt"
	"io"
	"os"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout))
}

// run writes the placeholder message and returns the process exit code.
func run(args []string, out io.Writer) int {
	if len(args) > 0 {
		return 2
	}
	if _, err := fmt.Fprintln(out, "placeholder: no product code yet"); err != nil {
		return 1
	}
	return 0
}
