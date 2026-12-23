//go:build !linux

package container

import (
	"errors"
	"io/fs"
)

// roomOf is not known here, so no floor is kept.
func roomOf(string) (Room, error) {
	return Room{}, errors.New("container: the free room of a disk is not read on this system")
}

func allocated(info fs.FileInfo) int64 { return info.Size() }
