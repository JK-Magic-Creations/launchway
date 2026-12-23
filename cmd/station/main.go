// Command station is the Station program: it joins a pool of a server and takes work from it. Every setting is a flag; nothing is read
// from the environment. Its identity is kept in the directory the --state-dir flag names, and its join code is read from a file or
// from standard input, never from a flag, so it does not show in the process list.
//
// The Station starts this program itself, with the word read-report, to read one test report of a step in a process of its own.
//
// Exit codes: 0 when the command ends as asked, 1 for a failure, 2 for a usage error, and 3 when the server no longer accepts the
// Station's credential (it was revoked, or its key was moved): the Station must then join again.
package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/flight"
)

// version is the version of the program.
const version = "development"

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
		return usage(stderr)
	}
	switch args[0] {
	case "join":
		return join(args[1:], stdin, stderr, clk)
	case "run":
		return runCommand(args[1:], stderr, clk)
	case "netguard":
		// What a holder container runs, started by the Station itself (--block-metadata); not for people.
		return netguard(stdout, stderr)
	case "sandbox-map":
		// What a container of the Station's own image runs before a step may install packages; not for people.
		return sandboxMap(args[1:], stderr)
	case "sandbox-own":
		// The same, to give a step's workspace back after it; not for people.
		return sandboxOwnHere(args[1:], stderr)
	case "rotate-key":
		return rotateKey(args[1:], stderr, clk)
	case flight.ReportCommand:
		return flight.ServeReport(context.Background(), args[1:], stdin, stdout, wait.Real(), os.Exit)
	case "version":
		if len(args) != 1 {
			return usage(stderr)
		}
		return say(stdout, exitOK, "station %s\n", version)
	default:
		return usage(stderr)
	}
}

// usage writes the usage of the program, for a command it does not know or a use it does not take.
func usage(w io.Writer) int {
	return say(w, exitUsage, `usage:
  station join --state-dir DIR --server URL --organization SLUG --join-code-file PATH|- [--rejoin]
  station run --state-dir DIR --executor container|kubernetes --work-dir DIR --git PATH [--max-items N] [--grace DURATION] [executor flags]
  station rotate-key --state-dir DIR
  station version

every command takes --ca-file PATH (a private certificate authority) and --log-format text|json; version takes no other flag
`)
}

// say writes the text of the program's output and returns code. A text that cannot be written is a failure, since the person who runs
// the program could not read what happened.
func say(w io.Writer, code int, format string, args ...any) int {
	if _, err := fmt.Fprintf(w, format, args...); err != nil {
		return exitFailed
	}
	return code
}
