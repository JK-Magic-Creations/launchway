//go:build unix

package secrets

import (
	"io/fs"
	"syscall"
)

// ownerOf returns the user id that owns the file, and false when the system does not say.
func ownerOf(info fs.FileInfo) (uint32, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return st.Uid, true
}
