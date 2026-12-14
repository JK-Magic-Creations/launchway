package git

import (
	"errors"
	"fmt"
	"strings"
)

// MaxBranchLength is the longest branch name the module stores, in bytes.
const MaxBranchLength = 200

// ErrBadBranch is wrapped by every refusal of a branch name.
var ErrBadBranch = errors.New("git: the branch name is not allowed")

// ValidBranch checks a branch name, given without refs/heads/, by the rules of git check-ref-format (the same rules, in Go, so
// the check needs no process), and also refuses a name that starts with '-' (an option to every Git command), a full ref name,
// HEAD, and a name longer than MaxBranchLength.
func ValidBranch(name string) error {
	bad := func(why string) error { return refuse(ErrBadBranch, fmt.Sprintf("%q %s", name, why)) }
	switch {
	case name == "":
		return bad("is empty")
	case len(name) > MaxBranchLength:
		return bad(fmt.Sprintf("is longer than %d bytes", MaxBranchLength))
	case strings.HasPrefix(name, "-"):
		return bad("starts with '-'")
	case strings.HasPrefix(name, "refs/"):
		return bad("is a full ref name: give the branch name without refs/heads/")
	case name == "HEAD":
		return bad("is the name Git keeps for the current branch")
	}
	return validRef("refs/heads/"+name, bad)
}

// validRef applies the rules of git check-ref-format to a full ref name.
func validRef(full string, bad func(string) error) error {
	switch {
	case strings.HasSuffix(full, "/"):
		return bad("ends with '/'")
	case strings.HasSuffix(full, "."):
		return bad("ends with '.'")
	case strings.Contains(full, ".."):
		return bad("contains '..'")
	case strings.Contains(full, "@{"):
		return bad("contains '@{'")
	case strings.Contains(full, "//"):
		return bad("contains '//'")
	}
	for _, r := range full {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(" ~^:?*[\\", r) {
			return bad("contains a character Git does not allow")
		}
	}
	for part := range strings.SplitSeq(full, "/") {
		if strings.HasPrefix(part, ".") {
			return bad("has a part that starts with '.'")
		}
		if strings.HasSuffix(part, ".lock") {
			return bad("has a part that ends with '.lock'")
		}
	}
	return nil
}
