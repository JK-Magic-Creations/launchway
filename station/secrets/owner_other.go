//go:build !unix

package secrets

import "io/fs"

// ownerOf says the system does not tell who owns the file, so a Station on such a system refuses its configuration files.
func ownerOf(fs.FileInfo) (uint32, bool) { return 0, false }
