package main

import (
	"io"
	"os"
	"strconv"

	"github.com/jk-magic-creations/launchway-kernel/station/container"
	"github.com/jk-magic-creations/launchway-kernel/station/sandbox"
)

// sandboxMap is what a container of the Station's own image runs before a step may install packages: it reads who its root is on the
// machine. No program of the step's image is asked, as it could answer what it likes.
func sandboxMap(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		return say(stderr, exitFailed, "launchway-sandbox: the user is not named\n")
	}
	uid, err := strconv.Atoi(args[0])
	if err != nil {
		return say(stderr, exitFailed, "launchway-sandbox: %v\n", err)
	}
	text, err := os.ReadFile("/proc/self/uid_map")
	if err == nil {
		err = sandbox.CheckUIDMap(string(text), uid)
	}
	if err != nil {
		return say(stderr, exitFailed, "launchway-sandbox: %v\n", err)
	}
	return exitOK
}

// sandboxOwn gives the workspace a step left back to the user the container's root is, which is the Station's on the machine.
func sandboxOwn(stderr io.Writer) int {
	if err := sandbox.Own(container.OwnedDir, 0, 0); err != nil {
		return say(stderr, exitFailed, "launchway-sandbox: %v\n", err)
	}
	return exitOK
}
