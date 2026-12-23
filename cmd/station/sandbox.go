package main

import (
	"io"
	"os"
	"path/filepath"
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
	if err = checkMap("/proc/self/uid_map", uid); err != nil {
		return say(stderr, exitFailed, "launchway-sandbox: %v\n", err)
	}
	return exitOK
}

// sandboxOwnHere is sandboxOwn in the container that was made for it.
func sandboxOwnHere(args []string, stderr io.Writer) int {
	return sandboxOwn(args, stderr, "/proc/self/uid_map", container.OwnedDir)
}

// sandboxOwn gives the workspace a step left back to the user the container's root is, which is the Station's on the machine. It
// checks that first, as sandboxMap does: where the container's root is the machine's, it would hand the workspace to root instead,
// so it changes nothing.
func sandboxOwn(args []string, stderr io.Writer, userMap, dir string) int {
	if len(args) != 1 {
		return say(stderr, exitFailed, "launchway-sandbox: the user is not named\n")
	}
	uid, err := strconv.Atoi(args[0])
	if err != nil {
		return say(stderr, exitFailed, "launchway-sandbox: %v\n", err)
	}
	if err = checkMap(userMap, uid); err != nil {
		return say(stderr, sandbox.ExitRootReachable, "launchway-sandbox: %v\n", err)
	}
	if err = sandbox.Own(dir, 0, 0); err != nil {
		return say(stderr, exitFailed, "launchway-sandbox: %v\n", err)
	}
	return exitOK
}

func checkMap(userMap string, uid int) error {
	text, err := os.ReadFile(filepath.Clean(userMap))
	if err != nil {
		return err
	}
	return sandbox.CheckUIDMap(string(text), uid)
}
