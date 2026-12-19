//go:build !unix

package cli

import (
	"io/fs"
	"os"
)

// ownedByUser cannot be asked on this system, where the owner is not a number; the mode checks still hold.
func ownedByUser(fs.FileInfo, bool) bool { return true }

// openNoFollow cannot refuse a link at the open on this system; the path was looked at with Lstat first, and the descriptor is judged
// after it is open, so only the swap of a plain file for a link in the moment between is not closed here.
func openNoFollow(path string) (*os.File, error) { return os.Open(path) }
