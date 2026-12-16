// Command station is the Station program: it joins a pool of a server and takes work from it. Every setting is a flag; nothing is read
// from the environment. Its identity is kept in the directory the --state-dir flag names, and its join code is read from a file or
// from standard input, never from a flag, so it does not show in the process list.
//
// Exit codes: 0 when the command ends as asked, 1 for a failure, 2 for a usage error, and 3 when the server no longer accepts the
// Station's credential (it was revoked, or its key was moved): the Station must then join again.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// version is the version of the program, set at build time.
var version = "development"

const (
	exitOK      = 0
	exitFailed  = 1
	exitUsage   = 2
	exitRefused = 3
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, clock.Real()))
}

// run is the program with its inputs and outputs given, so a test can drive it.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer, clk clock.Clock) int {
	if len(args) == 0 {
		usage(stderr)
		return exitUsage
	}
	switch args[0] {
	case "join":
		return join(args[1:], stdin, stderr, clk)
	case "run":
		return runCommand(args[1:], stderr, clk)
	case "rotate-key":
		return rotateKey(args[1:], stderr, clk)
	case "version":
		if len(args) != 1 {
			usage(stderr)
			return exitUsage
		}
		fmt.Fprintf(stdout, "station %s\n", version)
		return exitOK
	default:
		usage(stderr)
		return exitUsage
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `usage:
  station join --state-dir DIR --server URL --organization SLUG --join-code-file PATH|-
  station run --state-dir DIR [--max-items N] [--grace DURATION]
  station rotate-key --state-dir DIR
  station version

every command takes --ca-file PATH (a private certificate authority) and --log-format text|json; version takes no other flag
`)
}
