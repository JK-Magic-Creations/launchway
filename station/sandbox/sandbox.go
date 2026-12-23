// Package sandbox is what a step's container is allowed where it may install packages, and the one check that says whether it may: root
// in the container must be nobody else than an ordinary user on the machine. Both executors use it.
package sandbox

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Capabilities are what a step that may install packages keeps of root inside its container, each of them void outside its user
// namespace: owning and reading the files a package manager writes, becoming the users it installs as, and ending its own helpers. There
// is never NET_ADMIN, NET_RAW or SYS_ADMIN.
func Capabilities() []string {
	return []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "KILL", "SETGID", "SETUID"}
}

// ErrRootReachable means a container's root, or an id it can become, is root on the machine, or that this cannot be seen.
var ErrRootReachable = errors.New("sandbox: root in the container may be root on the machine")

// CheckUIDMap reads the whole of /proc/self/uid_map as a container has it. It refuses any line that maps an id of the container to id 0
// outside it, a later line included, and a map in which the container's root is not uid, the user the Station runs as: its root writes the
// Station's workspace and reaches no further than the Station does. A map that is empty or cannot be read is refused.
func CheckUIDMap(text string, uid int) error {
	rooted := false
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		var n [3]uint64
		if len(fields) != len(n) {
			return fmt.Errorf("%w: a line of the user map is not three numbers", ErrRootReachable)
		}
		for i, f := range fields {
			v, err := strconv.ParseUint(f, 10, 32)
			if err != nil {
				return fmt.Errorf("%w: a line of the user map is not three numbers", ErrRootReachable)
			}
			n[i] = v
		}
		// Ids outside are n[1] to n[1]+n[2]-1: 0 is among them only when the range begins there.
		if n[1] == 0 && n[2] > 0 {
			return fmt.Errorf("%w: the user map gives the container id 0 of the machine", ErrRootReachable)
		}
		rooted = rooted || n[0] == 0 && uid > 0 && n[1] == uint64(uid)
	}
	if !rooted {
		return fmt.Errorf("%w: the container's root is not the user the Station runs as", ErrRootReachable)
	}
	return nil
}

// ExitRootReachable is how the program that gives a workspace back ends where the check of the user map fails: it changed nothing.
const ExitRootReachable = 3

// StrictNote is the one line a failed step that ran strict ends with: why packages could not be installed in it, and what to change.
func StrictNote(why string) string {
	return "this step ran strict, so packages cannot be installed in it: " + why + "\n"
}
