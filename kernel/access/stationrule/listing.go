package stationrule

import "strings"

// Listing is one thing a pool serves, or one thing a piece of work belongs to: the id of a resource and, for a pipeline, where it read from
// when it was listed (Source). A repository is listed by its id alone.
type Listing struct {
	ID     string
	Source string
}

// Source is where a pipeline reads from, as one text to compare: the address, the hosted repository it is linked to ("" for none), the file
// and the default branch. A listing made of one of these ends when any of them changes, as a grant of a secret does.
func Source(address, repository, path, branch string) string {
	return strings.Join([]string{address, repository, path, branch}, "\n")
}

// SourceParts takes a Source apart again.
func SourceParts(source string) (address, repository, path, branch string) {
	p := append(strings.Split(source, "\n"), "", "", "", "")
	return p[0], p[1], p[2], p[3]
}
