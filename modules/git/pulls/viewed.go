package pulls

import (
	"path"
	"strings"
)

// Files marked viewed. A mark is a person's, on one file of one pull request, and remembers the file's content (its blob) at
// the head when it was made, so a file that changes after is no longer viewed: the person sees it again (review.md, Review).

// MaxViewedPaths is how many files one request may mark or clear.
const MaxViewedPaths = 1000

// Gone is the blob of a path that is not at the head: a deleted file is its own state to have viewed.
const Gone = "-"

// ValidPath says a path is one inside the repository: relative, clean, no control characters, not leaving it.
func ValidPath(p string) error {
	if p == "" || len(p) > 4096 || strings.ContainsAny(p, "\x00\n\r") || strings.HasPrefix(p, "/") || p != path.Clean(p) || p == ".." || strings.HasPrefix(p, "../") {
		return invalid("%q is not a path inside the repository", p)
	}
	return nil
}

// CheckViewedPaths validates the paths of a request to mark or clear files.
func CheckViewedPaths(paths []string) error {
	if len(paths) == 0 || len(paths) > MaxViewedPaths {
		return invalid("name 1 to %d files", MaxViewedPaths)
	}
	for _, p := range paths {
		if err := ValidPath(p); err != nil {
			return err
		}
	}
	return nil
}

// Mark is a person's viewed mark: the path and its blob when it was made.
type Mark struct {
	Path string
	Blob string
}

// StillViewed keeps the marks whose file is the same now: now maps each marked path to its blob at the current head (Gone for a
// path that is not there; a path missing from the map counts as Gone). The result keeps the order of the marks and is never nil.
func StillViewed(marks []Mark, now map[string]string) []string {
	out := []string{}
	for _, m := range marks {
		cur, ok := now[m.Path]
		if !ok {
			cur = Gone
		}
		if m.Blob == cur {
			out = append(out, m.Path)
		}
	}
	return out
}

// BlobsFor fills the blobs of the paths asked for from what Git said (the blobs it found), with Gone for the rest.
func BlobsFor(paths []string, found map[string]string) map[string]string {
	out := make(map[string]string, len(paths))
	for _, p := range paths {
		if b, ok := found[p]; ok && b != "" {
			out[p] = b
		} else {
			out[p] = Gone
		}
	}
	return out
}
