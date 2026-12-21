package rules

import "regexp"

// NameBytes is the longest name of an entry.
const NameBytes = 63

// namePattern is the form of the name of an entry: lower-case letters, digits, dots, hyphens and underscores, starting with a letter or
// a digit. It is the form of an artifact's name in a pipeline file, so an entry reads like the other names a pipeline writes, and it
// has no slash, so a name is never a path.
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// ValidName says whether s is a name an entry may have. A name is unique in its Organization, compared as written: the form has no
// upper case, so two names that differ only in case cannot both be valid.
func ValidName(s string) bool { return namePattern.MatchString(s) }
