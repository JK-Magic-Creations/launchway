//go:build !linux

package gitimport

// freeRoom cannot be read here, where the command does not run yet.
func freeRoom(string) (uint64, bool) { return 0, false }
