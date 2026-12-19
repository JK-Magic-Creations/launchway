//go:build unix

package cli

import (
	"io/fs"
	"os"
	"syscall"
)

// ownedByUser says whether the file or folder belongs to the user the program runs as. With orRoot it may belong to root as well.
func ownedByUser(info fs.FileInfo, orRoot bool) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	owner := int64(st.Uid)
	return owner == int64(os.Geteuid()) || (orRoot && owner == 0)
}
