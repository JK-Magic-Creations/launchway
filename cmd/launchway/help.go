package main

import (
	"errors"
	"fmt"
	"os"
)

// Help on every command, with no server and no sign-in (docs/development/interface-quality.md).

// prepareHelp handles a request for help: the commands that have their own text print it and exit 0; the others
// get stand-in credentials so that they get as far as printing their flags. It says whether help was asked for.
func prepareHelp(command string, args []string) bool {
	if !helpRequested(command, args) {
		return false
	}
	if text, ok := helpTexts[command]; ok {
		fmt.Print(text)
		os.Exit(0)
	}
	allowHelpWithoutCredentials()
	return true
}

// exitAfter ends the program with the error's exit code. Asking for help is not a mistake: a flag set that printed
// its help asks for exit 2, which is for a command written wrongly, so help exits 0.
func exitAfter(err error, helping bool) {
	var ex exitErr
	if helping && errors.As(err, &ex) && int(ex) == exitUsage {
		os.Exit(0)
	}
	exitOn(err)
}

// helpTexts are the commands whose arguments are not parsed as flags only: asking for help prints this, and runs nothing.
var helpTexts = map[string]string{
	"import": importHelpText(),
	"init": `Usage: launchway init [--write] [--force]

Proposes the pipeline file for the repository in the current directory from what it holds (go.mod,
pyproject.toml, package.json, pom.xml, build.gradle, Chart.yaml, a Dockerfile, an index.html), as a use of
one of the starters that ship with Launchway. Without --write it only prints the file; --write saves it
as .launchway/pipeline.yaml, and --force replaces one that is there. Exits 1 when nothing fits.
`,
	"validate": `Usage: launchway validate [file] [--project NAME] [--library NAME=DIRECTORY ...] [--resolved]

Checks a pipeline file (default .launchway/pipeline.yaml) and prints each problem with its file, line and
path, one per line. Exits 0 if the file is valid, 1 if it has problems. With --project NAME the server you
are signed in to checks it for that Repository as well: its libraries, the limits the installation sets, and
what the Repository must have for the pipeline to work.

The starters that ship with Launchway (uses: launchway/go-service) are expanded here with no server and no
--library. With --library NAME=DIRECTORY (once for each library the pipeline uses) the templates are expanded from those
directories, with no server: the same parse and expansion a server does, so the same problems come out, each
with the file and line of the template it is in. --resolved prints the resolved pipeline as JSON. Which
libraries and environments a server allows is the server's to say: add --project against a server for that.
`,
	"graph": `Usage: launchway graph [file]

Prints a pipeline's graph (steps and what each needs) as JSON. The file defaults to .launchway/pipeline.yaml.
Exits 0, or 1 if the file has problems.
`,
}

// helpRequested says whether the arguments ask for help: -h, -help or --help before any "--". The commands that
// start a server or a runner, and those that already answer help themselves, are left alone.
func helpRequested(command string, args []string) bool {
	switch command {
	case "server", "runner", "run", "help", "--help", "-h", "version", "--version", "-v":
		return false
	}
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "-h" || a == "-help" || a == "--help" {
			return true
		}
	}
	return false
}

// allowHelpWithoutCredentials lets a client command get as far as printing its flags: the stand-ins are never
// used, because help makes no request.
func allowHelpWithoutCredentials() {
	if os.Getenv("LAUNCHWAY_SERVER") == "" {
		_ = os.Setenv("LAUNCHWAY_SERVER", "http://127.0.0.1:1")
	}
	if os.Getenv("LAUNCHWAY_TOKEN") == "" {
		_ = os.Setenv("LAUNCHWAY_TOKEN", "help")
	}
}
