package gitimport

import "syscall"

// freeRoom is how many bytes the person may still write under dir, when that can be read.
func freeRoom(dir string) (uint64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil || st.Bsize <= 0 {
		return 0, false
	}
	return st.Bavail * uint64(st.Bsize), true
}
