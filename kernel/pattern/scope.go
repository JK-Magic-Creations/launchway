// Package pattern is the one place that matches a name against a pattern a person wrote. There are two meanings, and a caller picks
// one by name: Scope, where a star stays within one part of the name, for what a grant covers; and Path, where two stars reach any
// depth, for what a trigger covers. The server and the Station use the same functions, so one rule cannot mean two things.
//
// Two other kinds of pattern are not these and have their own owners: the rules that protect refs (modules/git/refrule) and the
// globs of expressions (kernel/expression), where ** does not mean what it means here.
package pattern

import (
	"path"
	"strings"
)

// Scope says whether a pattern of the scope of a grant covers the whole of a name: a full ref that may use a secret, a store or a
// key, a repository, or a file of a set. A star is any run of characters within one part of the name, between slashes, and so are two
// of them; ? is one character that is not a slash; [a-z] and [^a-z] one character in or not in the range, never a slash; a backslash
// takes the next character as it is. The name has as many parts as the pattern. A pattern that does not parse covers nothing.
func Scope(pattern, name string) bool {
	// Each part is matched by itself: path.Match keeps a star and ? out of a slash, but lets a range in brackets take one.
	want, got := parts(pattern), strings.Split(name, "/")
	if len(want) != len(got) {
		return false
	}
	for i := range want {
		if ok, err := path.Match(want[i], got[i]); err != nil || !ok {
			return false
		}
	}
	return true
}

// parts cuts a pattern at the slashes that stand between parts of a name: those outside brackets, escaped or not.
func parts(pattern string) []string {
	var out []string
	start, inRange := 0, false
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; {
		case c == '\\' && i+1 < len(pattern):
			if !inRange && pattern[i+1] == '/' {
				out, start = append(out, pattern[start:i]), i+2
			}
			i++
		case c == '[':
			inRange = true
		case c == ']':
			inRange = false
		case c == '/' && !inRange:
			out, start = append(out, pattern[start:i]), i+1
		}
	}
	return append(out, pattern[start:])
}

// CheckScope says why a pattern is not one Scope reads, or nothing.
func CheckScope(pattern string) error {
	_, err := path.Match(pattern, "")
	return err
}
