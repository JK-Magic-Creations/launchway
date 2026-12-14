package git

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// A repository's name is the last segment of its address, /{organization}/{repository}.git, and nothing else: no part of a path
// on any disk is made from it. These rules keep it one plain segment that every Git client, shell and file system reads the same
// way.

// MaxNameLength is the longest repository name, in bytes (a name is ASCII).
const MaxNameLength = 100

// ErrBadName is wrapped by every refusal of a repository name; the message says what is wrong, in words.
var ErrBadName = errors.New("git: the repository name is not allowed")

var segmentPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// reservedNames are the names a repository cannot take, compared in lower case: the pages of an Organization that sit beside
// its repositories in an address, the names Git gives the parts of a repository, and the device names some file systems refuse.
func reservedNames() []string {
	return []string{
		"api", "git", "settings", "projects", "repositories", "pipelines", "flights", "launches", "clearances", "stations",
		"members", "trash", "new", "search", "explore",
		"head", "refs", "objects", "info", "hooks", "config", "branches",
		"con", "prn", "aux", "nul",
	}
}

// ValidName says whether a repository name is allowed, and what is wrong with it when it is not.
func ValidName(s string) error {
	switch {
	case s == "":
		return refuse(ErrBadName, "a name cannot be empty")
	case len(s) > MaxNameLength:
		return refuse(ErrBadName, fmt.Sprintf("a name is at most %d characters", MaxNameLength))
	case !segmentPattern.MatchString(s):
		return refuse(ErrBadName, "a name starts with a letter or digit and uses only the letters A-Z, digits, '.', '_' and '-'")
	case strings.Contains(s, ".."):
		return refuse(ErrBadName, "a name cannot contain two dots in a row")
	}
	lower := strings.ToLower(s)
	switch {
	case strings.HasSuffix(lower, ".") || strings.HasSuffix(lower, ".git") || strings.HasSuffix(lower, ".lock"):
		return refuse(ErrBadName, "a name cannot end in a dot, .git or .lock")
	case slices.Contains(reservedNames(), lower):
		return refuse(ErrBadName, fmt.Sprintf("%q is reserved", s))
	}
	return nil
}

// nameKey is the key a name is unique by in its Organization and is found and sorted by: its bytes in lower case. It is compared
// as bytes, so the order and the bounds of a prefix do not depend on the database's collation.
func nameKey(name string) []byte { return []byte(strings.ToLower(name)) }

// prefixBounds are the keys every name that starts with prefix (in any case) lies in: from lo, included, to hi, excluded. An
// empty prefix bounds nothing (lo empty, hi nil). A name is ASCII, so the last byte of a valid prefix is below 0x7f and one more
// never carries.
func prefixBounds(prefix string) (lo, hi []byte) {
	lo = nameKey(prefix)
	if len(lo) == 0 {
		return lo, nil
	}
	hi = slices.Clone(lo)
	hi[len(hi)-1]++
	return lo, hi
}
