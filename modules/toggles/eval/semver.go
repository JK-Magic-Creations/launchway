package eval

import (
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/semver"
)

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

// versionsRead says whether the version a clause compares with, and each version the attribute holds, can be read. One that is not a
// version leaves the clause unread, so that it matches nothing, negated or not. A text or a list past its bound is let through:
// the comparison makes an error of it.
func versionsRead(have any, values []any) bool {
	if len(values) == 0 || !versionRead(values[0]) {
		return false
	}
	switch list := have.(type) {
	case []any:
		return len(list) > maxListScan || !slices.ContainsFunc(list, func(v any) bool { return !versionRead(v) })
	case []string:
		return len(list) > maxListScan || !slices.ContainsFunc(list, func(v string) bool { return !versionRead(v) })
	}
	return versionRead(have)
}

func versionRead(v any) bool {
	s := scalarOf(v)
	if s.k != kString || len(s.s) > MaxVersionBytes {
		return s.k == kString
	}
	_, read := parseSemver(s.s)
	return read
}

// HoldsUnreadVersion says whether a rule of the state compares with a version that is not one.
func HoldsUnreadVersion(s State) bool {
	for _, rule := range s.Rules {
		for _, c := range rule.Clauses {
			if !strings.HasPrefix(c.Op, "semver_") {
				continue
			}
			for _, v := range c.Values {
				if text, ok := Normalize(v).(string); ok {
					if _, read := parseSemver(text); !read {
						return true
					}
				}
			}
		}
	}
	return false
}
