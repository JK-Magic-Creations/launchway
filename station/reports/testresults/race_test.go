package testresults

import "runtime/debug"

// raceEnabled says whether the test binary was built with the race detector,
// which is several times slower than a plain build. A file may be constrained
// only by an operating system or an architecture, so the build is asked.
func raceEnabled() bool {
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
