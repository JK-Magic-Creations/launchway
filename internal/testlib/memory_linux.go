package testlib

import (
	"os"
	"syscall"
	"testing"
)

// tmpfsMagic is the type statfs reports for a tmpfs.
const tmpfsMagic = 0x01021994

// MemoryDir is a new directory on a tmpfs, removed when the test ends (a test that leaves directories it cannot list
// in it clears their modes first): under the
// test's temporary directory when that is on a tmpfs, otherwise under /dev/shm. A machine with neither fails the test.
func MemoryDir(t testing.TB) string {
	t.Helper()
	parent := os.TempDir()
	if !onTmpfs(parent) {
		parent = "/dev/shm"
	}
	if !onTmpfs(parent) {
		t.Fatalf("no tmpfs for the test: neither %s nor /dev/shm is one", os.TempDir())
	}
	dir, err := os.MkdirTemp(parent, "memory.")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

func onTmpfs(dir string) bool {
	var st syscall.Statfs_t
	return syscall.Statfs(dir, &st) == nil && st.Type == tmpfsMagic
}
