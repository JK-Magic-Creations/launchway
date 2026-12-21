package refrule

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaxPattern is the longest pattern, in bytes.
const MaxPattern = 200

// ErrPattern is a pattern that is not one.
var ErrPattern = errors.New("refs: the pattern is not a ref pattern")

// ValidPattern says whether p is a pattern of full ref names: it starts with "refs/", holds no control character, space or any of
// `\ ? [ ] ~ ^ : { }`, no empty or dot-led segment, and "**" only as a whole segment. "*" stands for any run of characters within one
// segment of the name (not across a "/"), and a segment that is "**" for any number of whole segments, none included. A pattern covers a
// ref when it matches the whole name, not a part of it.
func ValidPattern(p string) error {
	if p == "" || len(p) > MaxPattern || !utf8.ValidString(p) || !strings.HasPrefix(p, "refs/") || strings.HasSuffix(p, "/") {
		return fmt.Errorf("%w: it starts with refs/ and is at most %d bytes", ErrPattern, MaxPattern)
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(" \\?[]~^:{}", r) {
			return fmt.Errorf("%w: %q holds a character a ref name cannot", ErrPattern, r)
		}
	}
	if err := validSegments(p); err != nil {
		return err
	}
	if strings.Contains(p, "..") || strings.Contains(p, "@{") {
		return fmt.Errorf("%w: a name cannot hold .. or @{", ErrPattern)
	}
	return nil
}

// validSegments holds each part of the pattern, between slashes, to what a part of a name may be, with "**" only as a whole part.
func validSegments(p string) error {
	stars, last := 0, false
	for _, seg := range strings.Split(p, "/") {
		if seg == "**" {
			stars++
			if last || stars > MaxDoubleStars {
				return fmt.Errorf("%w: at most %d parts of ** and never two together", ErrPattern, MaxDoubleStars)
			}
		}
		last = seg == "**"
		switch {
		case seg == "" || strings.HasPrefix(seg, ".") || strings.HasSuffix(seg, ".lock"):
			return fmt.Errorf("%w: a part of the name is empty, starts with a dot or ends in .lock", ErrPattern)
		case strings.Contains(seg, "**") && seg != "**":
			return fmt.Errorf("%w: ** stands for whole parts of the name, between slashes", ErrPattern)
		}
	}
	return nil
}

// MaxDoubleStars is the most "**" parts a pattern holds, and none of them follows another: a pattern is a path with a few gaps, not a search.
const MaxDoubleStars = 2

// Pattern is a pattern that was held to ValidPattern once and split once: it is what a push is judged with, so the pattern is neither
// checked nor split for each ref of the push.
type Pattern struct{ parts []string }

// Compile checks the pattern and splits it into its parts. A pattern that is not valid does not compile.
func Compile(p string) (Pattern, error) {
	if err := ValidPattern(p); err != nil {
		return Pattern{}, err
	}
	return Pattern{parts: strings.Split(p, "/")}, nil
}

// Matches says whether the pattern covers the whole of the ref name, in time of the parts of the pattern times the parts of the name,
// whatever the pattern: each "**" is a move along the name, never a search that starts again. The zero Pattern covers nothing.
func (p Pattern) Matches(ref string) bool {
	if len(p.parts) == 0 {
		return false
	}
	return matchSegments(p.parts, strings.Split(ref, "/"))
}

// Match says whether the pattern covers the whole of the full ref name. A pattern that is not valid covers nothing.
func Match(pattern, ref string) bool {
	c, err := Compile(pattern)
	return err == nil && c.Matches(ref)
}

// matchSegments is the match as a table over the parts of the name: at[j] says the parts of the pattern so far match the first j parts
// of the name.
func matchSegments(pat, ref []string) bool {
	at := make([]bool, len(ref)+1)
	at[0] = true
	for _, part := range pat {
		next := make([]bool, len(ref)+1)
		if part == "**" {
			seen := false
			for j := range at {
				seen = seen || at[j]
				next[j] = seen
			}
		} else {
			for j := range ref {
				next[j+1] = at[j] && matchSegment(part, ref[j])
			}
		}
		at = next
	}
	return at[len(ref)]
}

// matchSegment matches one segment, where "*" is any run of characters.
func matchSegment(pat, seg string) bool {
	star, mark := -1, 0
	i, j := 0, 0
	for j < len(seg) {
		switch {
		case i < len(pat) && pat[i] == '*':
			star, mark = i, j
			i++
		case i < len(pat) && pat[i] == seg[j]:
			i++
			j++
		case star >= 0:
			mark++
			i, j = star+1, mark
		default:
			return false
		}
	}
	for i < len(pat) && pat[i] == '*' {
		i++
	}
	return i == len(pat)
}

// ValidRef says whether s is a full ref name a rule can be asked about: it starts with "refs/", is of printable characters and holds
// none of the characters or forms Git refuses in a name, and no pattern character.
func ValidRef(s string) error {
	if strings.ContainsRune(s, '*') {
		return fmt.Errorf("%w: a ref is a name, not a pattern", ErrPattern)
	}
	return ValidPattern(s)
}
