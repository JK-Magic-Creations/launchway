package projects

import (
	"math"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// The grammar of a Project's name: a slug of 1 to 63 lower-case letters, digits and dashes, starting with a letter or a digit. The
// migration holds the same (projects_name_check).
const nameGrammar = `^[a-z0-9][a-z0-9-]{0,62}$`

// Separator joins the names of a path.
const Separator = "/"

// DefaultName is the name the default Project is made with.
const DefaultName = "default"

// namePattern is the compiled grammar of a name; prefixPattern is what a prefix of a path is made of.
var (
	namePattern   = regexp.MustCompile(nameGrammar)
	prefixPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9/-]*$`)
)

// ValidName says whether name is in the grammar of a Project's name.
func ValidName(name string) bool { return namePattern.MatchString(name) }

// SplitPath reads a path into its names: one or more names in the grammar, joined by '/', with no empty name and none other.
func SplitPath(path string) ([]string, bool) {
	if path == "" || len(path) > maxPathBytes {
		return nil, false
	}
	names := strings.Split(path, Separator)
	for _, n := range names {
		if !ValidName(n) {
			return nil, false
		}
	}
	return names, true
}

// maxPathBytes is the longest path the database keeps (projects_path_check).
const maxPathBytes = 4096

// below returns the range of paths of everything below a Project: [path + "/", path + "0"), '0' being the byte after '/'.
func below(path []byte) (from, to []byte) {
	from = append(append([]byte{}, path...), '/')
	to = append(append([]byte{}, path...), '0')
	return from, to
}

// prefixRange returns the range of paths that start with prefix: [prefix, prefix with its last byte raised by one). A prefix of
// names and slashes never ends in the byte 0xff, so the raise never carries.
func prefixRange(prefix string) (from, to []byte) {
	from = []byte(prefix)
	to = append([]byte{}, from...)
	to[len(to)-1]++
	return from, to
}

// prefixes returns the paths that are prefixes of path at a boundary of names, the longest (path itself) first.
func prefixes(path string) [][]byte {
	names := strings.Split(path, Separator)
	out := make([][]byte, 0, len(names))
	for i := len(names); i > 0; i-- {
		out = append(out, []byte(strings.Join(names[:i], Separator)))
	}
	return out
}

// childPath is the path of a child named name of a Project at parent ("" at the top).
func childPath(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + Separator + name
}

// defaultSpace is the name space of the ids of default Projects: the default Project of an Organization has the id derived from
// the Organization's id in it, so every server names it the same before it is made.
const defaultSpace = "6f7c1e0a-3b5d-4c2e-9a8f-1d2e3f4a5b6c"

// DefaultID is the id of the default Project of the Organization org.
func DefaultID(org uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(uuid.MustParse(defaultSpace), org[:])
}

// clamp32 is n held to what an int32 carries; the part's numbers (limits, depths, lengths) are far inside it.
func clamp32[T int | int16 | int64](n T) int32 {
	return int32(max(min(int64(n), math.MaxInt32), math.MinInt32))
}

// clamp16 is n held to what an int16 carries; a depth is at most HardDepth.
func clamp16(n int) int16 {
	return int16(max(min(n, math.MaxInt16), math.MinInt16))
}
