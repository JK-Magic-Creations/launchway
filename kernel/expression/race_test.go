package expression

import (
	"os"
	"runtime/debug"
	"time"
)

// underRace says whether the test binary was built with the race detector, which slows tight loops about seventy times
// and allocates more, so the tests of time and of memory that need a plain build return at once under it. The plain run of
// the package (make test runs it after the one under the race detector) holds them. A build tag would say the same, but a
// file may be constrained only by an operating system or an architecture.
func underRace() bool {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, s := range info.Settings {
		if s.Key == "-race" {
			return s.Value == "true"
		}
	}
	return false
}

// timingEnv is the variable `make timing` sets to ask for the periodic check of time.
const timingEnv = "LAUNCHWAY_TIMING"

// timingRequested says whether the periodic check of time was asked for.
func timingRequested() bool { return os.Getenv(timingEnv) != "" }

// overBound says whether a time is over its bound. A bound of wall-clock time holds on a quiet machine and not on a loaded
// one, so it is judged only when the periodic check of time was asked for (make timing); every other assertion of the
// same test, on the answer, the error, the limit that stopped the run and the memory, is judged every time.
func overBound(took, bound time.Duration) bool { return timingRequested() && took > bound }
