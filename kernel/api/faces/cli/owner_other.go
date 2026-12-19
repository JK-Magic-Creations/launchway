//go:build !unix

package cli

import "io/fs"

// ownedByUser cannot be asked on this system, where the owner is not a number; the mode checks still hold.
func ownedByUser(fs.FileInfo, bool) bool { return true }
