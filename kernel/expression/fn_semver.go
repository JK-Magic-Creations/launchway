package expression

import (
	"errors"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/types/ref"

	"github.com/jk-magic-creations/launchway-kernel/kernel/semver"
)

// Semantic versions (semver.org 2.0): parse, compare, and test against a range.
// semverDocs documents one group of functions.
func semverDocs() []FuncDoc {
	return []FuncDoc{
		doc("semver.parse", "semver", "Reads a version such as \"1.2.3\", \"v1.2.3-rc.1+build5\" into a map of major, minor, patch, prerelease and build. A leading v is allowed. Anything that is not a full version is an error.",
			ex("semver.parse('v1.2.3-rc.1+b5').minor", "2"), ex("semver.parse('1.2.3').prerelease", "''"), ex("semver.parse('1.2.3-rc.1').prerelease", "'rc.1'"),
			bad("semver.parse('1.2')", "not a version"), bad("semver.parse('01.2.3')", "not a version")),
		doc("semver.compare", "semver", "-1, 0 or 1 as the first version is lower than, equal to or higher than the second, by the semver rules: a prerelease is lower than its release, and build text is ignored.",
			ex("semver.compare('1.2.10', '1.2.9')", "1"), ex("semver.compare('1.0.0-rc.1', '1.0.0')", "-1"), ex("semver.compare('1.0.0+a', '1.0.0+b')", "0"), bad("semver.compare('1.0', '1.0.0')", "not a version")),
		doc("semver.satisfies", "semver", "True when the version is inside the range. A range is comparators joined by spaces (all must hold) or by || (any set may hold): >=1.2.3 (a space may follow the operator), <2, =1.0.0, 1.2.x, *, ^1.2.3 (same major), ~1.2.3 (same minor), and 1.2.3 - 2.0.0. Numbers have no leading zero, a * or x may only end a version, a prerelease follows three numbers, build text is not allowed, and an empty range is an error: nothing is guessed. A prerelease version satisfies only a range that names a prerelease of the same x.y.z.",
			ex("semver.satisfies('1.4.2', '^1.2.0')", "true"), ex("semver.satisfies('2.0.0', '>=1.2.3 <2.0.0')", "false"), ex("semver.satisfies('1.2.9', '~1.2.3 || >=3')", "true"),
			ex("semver.satisfies('1.5.0-rc.1', '^1.2.0')", "false"), ex("semver.satisfies('1.4.0', '>= 1.2.0 < 2.0.0')", "true"),
			bad("semver.satisfies('1.0.0', '1.x.3')", "not a version or a range"), bad("semver.satisfies('1.0.0', '^1.2.3-')", "not a version or a range"), bad("semver.satisfies('1.0.0', '')", "empty"), ex("semver.satisfies('3.1.0', '1.x')", "false"), bad("semver.satisfies('1.0.0', '>>1')", "range")),
	}
}

func semverFamily(l Limits) []cel.EnvOption {
	var out []cel.EnvOption
	for _, group := range [][]cel.EnvOption{
		function("semver.parse", overload("semver_parse_string", false, ts(cel.StringType), cel.MapType(cel.StringType, cel.DynType), func(a []ref.Val) (any, error) {
			text, err := textArg("semver.parse", a[0])
			if err != nil {
				return nil, err
			}
			v, err := parseVersion("semver.parse", text)
			if err != nil {
				return nil, err
			}
			return map[string]any{"major": v.Major, "minor": v.Minor, "patch": v.Patch, "prerelease": v.Pre, "build": v.Build}, nil
		}, builds(cost.Const(8), cost.Arg(0)))),
		function("semver.compare", overload("semver_compare_string_string", false, ts(cel.StringType, cel.StringType), cel.IntType, func(a []ref.Val) (any, error) {
			x, err := versionArg("semver.compare", a[0])
			if err != nil {
				return nil, err
			}
			y, err := versionArg("semver.compare", a[1])
			if err != nil {
				return nil, err
			}
			return int64(x.Compare(y)), nil
		}, reads(cost.Arg(0), cost.Arg(1)))),
		function("semver.satisfies", overload("semver_satisfies_string_string", false, ts(cel.StringType, cel.StringType), cel.BoolType, func(a []ref.Val) (any, error) {
			v, err := versionArg("semver.satisfies", a[0])
			if err != nil {
				return nil, err
			}
			text, err := textArg("semver.satisfies", a[1])
			if err != nil {
				return nil, err
			}
			if len(text) > l.PatternBytes {
				return nil, tooLong("semver.satisfies", "the range", l.PatternBytes)
			}
			rng, err := parseRange(text)
			if err != nil {
				return nil, err
			}
			return rng.allows(v), nil
		}, reads(cost.Arg(0), cost.Arg(1)))),
	} {
		out = append(out, group...)
	}
	return out
}

// maxVersionBytes is the longest text read as a version.
const maxVersionBytes = 256

func versionArg(fn string, v ref.Val) (semver.Version, error) {
	text, err := textArg(fn, v)
	if err != nil {
		return semver.Version{}, err
	}
	return parseVersion(fn, text)
}

func parseVersion(fn, text string) (semver.Version, error) {
	if len(text) > maxVersionBytes {
		return semver.Version{}, tooLong(fn, "the version", maxVersionBytes)
	}
	v, err := semver.Parse(text)
	switch {
	case errors.Is(err, semver.ErrTooLarge):
		return v, errf(fn, "%q has a number that is too large", text)
	case err != nil:
		return v, hinted(errf(fn, "%q is not a version", text), "a version has three numbers without leading zeros, such as 1.2.3, then optionally -prerelease and +build")
	}
	return v, nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func isAlnum(c byte) bool { return isLetter(c) || c >= '0' && c <= '9' }
