package container

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"syscall"
)

// roomOf is what is free for the Station's user on the disk of dir. A directory the Station may not enter, as a rootful runtime's is, is
// asked about through the nearest one above it that it may.
func roomOf(dir string) (Room, error) {
	for {
		var st syscall.Statfs_t
		err := syscall.Statfs(dir, &st)
		if err == nil {
			if st.Bsize <= 0 {
				return Room{}, fmt.Errorf("container: the disk of %s has no block size", dir)
			}
			return Room{Bytes: st.Bavail * uint64(st.Bsize), Files: st.Ffree, Counted: st.Files > 0}, nil
		}
		up := filepath.Dir(dir)
		if up == dir || !errors.Is(err, fs.ErrPermission) && !errors.Is(err, fs.ErrNotExist) {
			return Room{}, err
		}
		dir = up
	}
}

// allocated is the room a file takes: its blocks, not its length, so a file with holes counts for what it uses.
func allocated(info fs.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return st.Blocks * 512
	}
	return info.Size()
}
