//go:build unix

package cli

import (
	"io/fs"
	"os"
	"path/filepath"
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

// openNoFollow opens a file for reading and refuses a symbolic link at its last step.
func openNoFollow(path string) (*os.File, error) {
	return os.OpenFile(filepath.Clean(path), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
}
