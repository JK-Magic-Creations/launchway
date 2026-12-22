// Package pattern is the one place that matches a name against a pattern a person wrote. There are two meanings, and a caller picks
// one by name: Scope, where a star stays within one part of the name, for what a grant covers; and Path, where two stars reach any
// depth, for what a trigger covers. The server and the Station use the same functions, so one rule cannot mean two things.
package pattern

import "path"

// Scope says whether a pattern of the scope of a grant covers the whole of a name: a full ref that may use a secret, a store or a
// key, a repository, or a file of a set. A star is any run of characters within one part of the name, between slashes, and so are two
// of them; ? is one character that is not a slash; [a-z] and [^a-z] one character in or not in the range; a backslash takes the next
// character as it is. A pattern that does not parse covers nothing.
func Scope(pattern, name string) bool {
	ok, err := path.Match(pattern, name)
	return err == nil && ok
}

// CheckScope says why a pattern is not one Scope reads, or nothing.
func CheckScope(pattern string) error {
	_, err := path.Match(pattern, "")
	return err
}
