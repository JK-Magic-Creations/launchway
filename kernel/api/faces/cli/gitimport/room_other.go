//go:build !linux

package gitimport

// freeRoom cannot be read here, where the command does not run yet.
func freeRoom(string) (uint64, bool) { return 0, false }

// hold holds nothing here: the folders of earlier runs are left.
func hold(string) (release func() error, err error) { return func() error { return nil }, nil }
