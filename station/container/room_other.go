//go:build !linux

package container

import "errors"

// roomOf is not known here, so no floor is kept.
func roomOf(string) (Room, error) {
	return Room{}, errors.New("container: the free room of a disk is not read on this system")
}
