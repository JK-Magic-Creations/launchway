// Package semver reads and orders semantic versions as semver.org 2.0 writes them. It is the one reading of a version: what one part
// of the platform takes for a version, every other does. It allocates nothing, since an evaluation asks it for each request.
package semver

import (
	"cmp"
	"errors"
	"strconv"
	"strings"
)

// ErrNotVersion means that a text is not a version.
var ErrNotVersion = errors.New("semver: not a version")

// ErrTooLarge means that a number of a version is past what can be held.
var ErrTooLarge = errors.New("semver: a number of the version is too large")

// Version is a version that was read.
type Version struct {
	Major, Minor, Patch int64
	// Pre is the pre-release text without its leading dash, and Build the build text without its plus; empty when there is none.
	Pre, Build string
}

// Parse reads a version: three numbers without leading zeros, then optionally -prerelease and +build. A leading v is allowed. A
// caller that reads text from outside bounds its length first.
func Parse(text string) (Version, error) {
	rest := strings.TrimPrefix(text, "v")
	rest, build, hasBuild := strings.Cut(rest, "+")
	rest, pre, hasPre := strings.Cut(rest, "-")
	if hasBuild && !ValidIdentifiers(build, false) || hasPre && !ValidIdentifiers(pre, true) {
		return Version{}, ErrNotVersion
	}
	v := Version{Pre: pre, Build: build}
	for i, into := range [...]*int64{&v.Major, &v.Minor, &v.Patch} {
		part, after, more := strings.Cut(rest, ".")
		// Exactly three numbers: a dot after the first two and none after the third.
		if more != (i < 2) || !isNumber(part) || len(part) > 1 && part[0] == '0' {
			return Version{}, ErrNotVersion
		}
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			return Version{}, ErrTooLarge
		}
		*into, rest = n, after
	}
	return v, nil
}

// identifierRune says whether a character may stand in an identifier: a letter or a digit of ASCII, or a dash.
func identifierRune(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-'
}

// ValidIdentifiers says whether a text is identifiers of letters, digits and dashes joined by dots, none empty. In a pre-release an
// identifier of only digits has no leading zero.
func ValidIdentifiers(text string, preRelease bool) bool {
	for {
		id, rest, more := strings.Cut(text, ".")
		if id == "" || preRelease && len(id) > 1 && id[0] == '0' && isNumber(id) {
			return false
		}
		if strings.ContainsFunc(id, func(c rune) bool { return !identifierRune(c) }) {
			return false
		}
		if !more {
			return true
		}
		text = rest
	}
}

// Compare orders two versions by the precedence of the specification: -1, 0 or 1. Build text says nothing about the order.
func (v Version) Compare(o Version) int {
	if c := cmp.Or(cmp.Compare(v.Major, o.Major), cmp.Compare(v.Minor, o.Minor), cmp.Compare(v.Patch, o.Patch)); c != 0 {
		return c
	}
	switch {
	case v.Pre == o.Pre:
		return 0
	case v.Pre == "":
		return 1
	case o.Pre == "":
		return -1
	}
	p, q := v.Pre, o.Pre
	for {
		a, pRest, pMore := strings.Cut(p, ".")
		b, qRest, qMore := strings.Cut(q, ".")
		if c := compareIdentifiers(a, b); c != 0 {
			return c
		}
		if !pMore || !qMore {
			// The longer of two lists that start the same is the higher.
			switch {
			case pMore:
				return 1
			case qMore:
				return -1
			}
			return 0
		}
		p, q = pRest, qRest
	}
}

// compareIdentifiers orders two identifiers of a pre-release: numbers by value and below words, words by their bytes. A number has
// no leading zero, so the longer is the larger, however large.
func compareIdentifiers(a, b string) int {
	an, bn := isNumber(a), isNumber(b)
	switch {
	case an && bn:
		return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
	case an:
		return -1
	case bn:
		return 1
	}
	return strings.Compare(a, b)
}

func isNumber(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}
