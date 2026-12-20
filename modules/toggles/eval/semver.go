package eval

import "strings"

// MaxVersionBytes is the longest text that is read as a version.
const MaxVersionBytes = 128

// CompareSemver orders two semantic versions (semver.org precedence): the numbers first, then a version with a pre-release before
// the same without, and pre-release parts one by one (numbers before words, numbers by value, a shorter list before a longer one
// that starts the same). A leading "v" is allowed and build metadata (after +) is ignored. ok is false when either is not a
// version: major.minor.patch, each a whole number without leading zeros, at most MaxVersionBytes long. It does not allocate.
func CompareSemver(a, b string) (cmp int, ok bool) {
	x, ok1 := parseSemver(a)
	y, ok2 := parseSemver(b)
	if !ok1 || !ok2 {
		return 0, false
	}
	for i := range x.n {
		if c := cmpOrdered(x.n[i], y.n[i]); c != 0 {
			return c, true
		}
	}
	switch {
	case x.pre == "" && y.pre == "":
		return 0, true
	case x.pre == "":
		return 1, true
	case y.pre == "":
		return -1, true
	}
	return comparePre(x.pre, y.pre), true
}

// comparePre orders two non-empty pre-release texts, part by part.
func comparePre(p, q string) int {
	for p != "" && q != "" {
		var pi, qi string
		pi, p = nextPart(p)
		qi, q = nextPart(q)
		if c := comparePart(pi, qi); c != 0 {
			return c
		}
	}
	switch {
	case p == "" && q != "":
		return -1
	case p != "" && q == "":
		return 1
	}
	return 0
}

// comparePart orders two parts: numbers by value, before words, words by text.
func comparePart(pi, qi string) int {
	pn, pnum := parseUint(pi)
	qn, qnum := parseUint(qi)
	switch {
	case pnum && qnum:
		return cmpOrdered(pn, qn)
	case pnum:
		return -1
	case qnum:
		return 1
	}
	return cmpOrdered(pi, qi)
}

func cmpOrdered[T uint64 | string](a, b T) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// nextPart splits a pre-release at its first dot.
func nextPart(s string) (part, rest string) {
	if i := strings.IndexByte(s, '.'); i >= 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

type semver struct {
	n   [3]uint64
	pre string // the pre-release text, without the leading dash; "" when none
}

func parseSemver(s string) (semver, bool) {
	var v semver
	if len(s) > MaxVersionBytes {
		return v, false
	}
	s = strings.TrimPrefix(s, "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		v.pre = s[i+1:]
		s = s[:i]
		if v.pre == "" || strings.HasPrefix(v.pre, ".") || strings.HasSuffix(v.pre, ".") || strings.Contains(v.pre, "..") {
			return v, false
		}
	}
	// Exactly three numbers with a dot between each pair: no fourth, none empty, none with a leading zero.
	for i := range v.n {
		var part string
		if i < 2 {
			dot := strings.IndexByte(s, '.')
			if dot < 0 {
				return v, false
			}
			part, s = s[:dot], s[dot+1:]
		} else {
			part = s
		}
		n, ok := parseUint(part)
		if !ok || (len(part) > 1 && part[0] == '0') {
			return v, false
		}
		v.n[i] = n
	}
	return v, true
}

// parseUint reads a non-empty run of digits that fits in 64 bits.
func parseUint(s string) (uint64, bool) {
	if s == "" {
		return 0, false
	}
	var n uint64
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		d := uint64(c - '0')
		if n > (1<<64-1-d)/10 {
			return 0, false
		}
		n = n*10 + d
	}
	return n, true
}
