package eval

import "github.com/jk-magic-creations/launchway-kernel/kernel/semver"

// MaxVersionBytes is the longest text that is read as a version.
const MaxVersionBytes = 128

// CompareSemver orders two semantic versions (kernel/semver). ok is false when either is not a version or is longer than
// MaxVersionBytes. It does not allocate.
func CompareSemver(a, b string) (cmp int, ok bool) {
	x, ok1 := parseSemver(a)
	y, ok2 := parseSemver(b)
	if !ok1 || !ok2 {
		return 0, false
	}
	return x.Compare(y), true
}

func parseSemver(s string) (semver.Version, bool) {
	if len(s) > MaxVersionBytes {
		return semver.Version{}, false
	}
	v, err := semver.Parse(s)
	return v, err == nil
}
