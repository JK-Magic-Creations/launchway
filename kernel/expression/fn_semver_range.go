package expression

import (
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/semver"
)

// A range is sets of comparators joined by "||"; a version must satisfy every comparator of one set.
type versionRange [][]bound

type bound struct {
	op string // ">=", ">", "<=", "<" or "="
	v  semver.Version
}

func (b bound) holds(v semver.Version) bool {
	c := v.Compare(b.v)
	switch b.op {
	case ">=":
		return c >= 0
	case ">":
		return c > 0
	case "<=":
		return c <= 0
	case "<":
		return c < 0
	}
	return c == 0
}

// allows reports whether a version is inside the range. A prerelease version is inside only when a
// comparator of the satisfied set names a prerelease of the same major, minor and patch.
func (r versionRange) allows(v semver.Version) bool {
	for _, set := range r {
		if setAllows(set, v) {
			return true
		}
	}
	return false
}

func setAllows(set []bound, v semver.Version) bool {
	for _, b := range set {
		if !b.holds(v) {
			return false
		}
	}
	if len(v.Pre) == 0 {
		return true
	}
	for _, b := range set {
		if len(b.v.Pre) > 0 && b.v.Major == v.Major && b.v.Minor == v.Minor && b.v.Patch == v.Patch {
			return true
		}
	}
	return false
}

// The range grammar, which is the one documented in docs/reference/expressions.md:
//
//	range      = set { "||" set }
//	set        = hyphen | comparator { space comparator }
//	hyphen     = partial " - " partial
//	comparator = [ operator [ space ] ] partial
//	operator   = ">=" | "<=" | ">" | "<" | "=" | "^" | "~"
//	partial    = [ "v" ] ( "*" | "x" | "X" | number [ "." ( wildcard | number [ "." ( wildcard | number [ "-" prerelease ] ) ] ) ] )
//
// A number has no leading zero. A wildcard may only end a version, and a prerelease only follows three numbers.
// Nothing is guessed: text that does not fit the grammar is an error, and so is an empty range.
func parseRange(text string) (versionRange, error) {
	var out versionRange
	for _, part := range strings.Split(text, "||") {
		set, err := parseSet(joinOperators(strings.Fields(part)))
		if err != nil {
			return nil, hinted(err, "ranges look like >=1.2.3 <2.0.0, ^1.2.3, ~1.2.3, 1.2.x or 1.2.3 - 2.0.0, with || between alternatives")
		}
		out = append(out, set)
	}
	return out, nil
}

// joinOperators sticks an operator that stands alone to the version after it, so ">= 1.2.0" reads as ">=1.2.0".
func joinOperators(fields []string) []string {
	var out []string
	for i := 0; i < len(fields); i++ {
		if isOperator(fields[i]) && i+1 < len(fields) {
			out = append(out, fields[i]+fields[i+1])
			i++
			continue
		}
		out = append(out, fields[i])
	}
	return out
}

func isOperator(f string) bool {
	switch f {
	case ">=", "<=", ">", "<", "=", "^", "~":
		return true
	}
	return false
}

func parseSet(fields []string) ([]bound, error) {
	if len(fields) == 0 {
		return nil, errf("semver.satisfies", "the range is empty")
	}
	if len(fields) == 3 && fields[1] == "-" {
		lo, err := expand(">=", fields[0])
		if err != nil {
			return nil, err
		}
		hi, err := expand("<=", fields[2])
		if err != nil {
			return nil, err
		}
		return append(lo, hi...), nil
	}
	var set []bound
	for _, f := range fields {
		op, rest := splitOp(f)
		bs, err := expand(op, rest)
		if err != nil {
			return nil, err
		}
		set = append(set, bs...)
	}
	return set, nil
}

func splitOp(f string) (string, string) {
	for _, op := range []string{">=", "<=", ">", "<", "=", "^", "~"} {
		if strings.HasPrefix(f, op) {
			return op, strings.TrimPrefix(f, op)
		}
	}
	return "", f
}

// partial is a version of which the trailing parts may be missing or a wildcard.
type partial struct {
	nums [3]int64
	have int // how many of the numbers are written
	pre  string
}

// parseNumbers reads the dotted numbers of a partial version: up to three, no leading zero, and a wildcard only at the end.
func parseNumbers(core string) (partial, bool) {
	var p partial
	wild := false
	for i, part := range strings.Split(core, ".") {
		switch {
		case wild || i > 2:
			return p, false
		case part == "x" || part == "X" || part == "*":
			wild = true
		case !isDigits(part) || len(part) > 1 && part[0] == '0':
			return p, false
		default:
			n, err := strconv.ParseInt(part, 10, 64)
			if err != nil {
				return p, false
			}
			p.nums[i], p.have = n, i+1
		}
	}
	if wild && p.have == 3 {
		return p, false
	}
	return p, true
}

func parsePartial(text string) (partial, error) {
	bad := func() (partial, error) {
		return partial{}, hinted(errf("semver.satisfies", "%q is not a version or a range", text), "write each part as a number without a leading zero, with * or x only at the end")
	}
	rest := strings.TrimPrefix(text, "v")
	core, pre, hasPre := strings.Cut(rest, "-")
	if rest == "" || strings.Contains(rest, "+") {
		return bad()
	}
	p, ok := parseNumbers(core)
	if !ok {
		return bad()
	}
	if hasPre {
		if p.have != 3 || !semver.ValidIdentifiers(pre, true) {
			return bad()
		}
		p.pre = pre
	}
	return p, nil
}

func (p partial) low() semver.Version {
	return semver.Version{Major: p.nums[0], Minor: p.nums[1], Patch: p.nums[2], Pre: p.pre}
}

// next is the first version after everything that shares the first n written numbers.
func (p partial) next(n int) semver.Version {
	v := semver.Version{Major: p.nums[0], Minor: p.nums[1], Patch: p.nums[2]}
	switch n {
	case 0:
		v.Major++
		v.Minor, v.Patch = 0, 0
	case 1:
		v.Minor++
		v.Patch = 0
	default:
		v.Patch++
	}
	return v
}

// expand turns one comparator into the bounds it means.
func expand(op, text string) ([]bound, error) {
	p, err := parsePartial(text)
	if err != nil {
		return nil, err
	}
	if p.have == 0 {
		return wildcard(op), nil
	}
	switch op {
	case "^":
		return []bound{{">=", p.low()}, {"<", p.caret()}}, nil
	case "~":
		return []bound{{">=", p.low()}, {"<", p.next(min(p.have-1, 1))}}, nil
	case ">=":
		return []bound{{">=", p.low()}}, nil
	case ">":
		if p.have == 3 {
			return []bound{{">", p.low()}}, nil
		}
		return []bound{{">=", p.next(p.have - 1)}}, nil
	case "<":
		return []bound{{"<", p.low()}}, nil
	case "<=":
		if p.have == 3 {
			return []bound{{"<=", p.low()}}, nil
		}
		return []bound{{"<", p.next(p.have - 1)}}, nil
	}
	if p.have == 3 {
		return []bound{{"=", p.low()}}, nil
	}
	return []bound{{">=", p.low()}, {"<", p.next(p.have - 1)}}, nil
}

// wildcard is what a comparator with no numbers (such as ">=*" or "x") means: everything, except that
// nothing is greater than or less than everything.
func wildcard(op string) []bound {
	if op == ">" || op == "<" {
		return []bound{{"<", semver.Version{}}}
	}
	return []bound{{">=", semver.Version{}}}
}

// caret is the end of a ^ range: the next version that changes the left-most written number that is not zero.
func (p partial) caret() semver.Version {
	for i := 0; i < p.have-1; i++ {
		if p.nums[i] != 0 {
			return p.next(i)
		}
	}
	return p.next(p.have - 1)
}
