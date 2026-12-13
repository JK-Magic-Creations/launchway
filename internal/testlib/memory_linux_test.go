package testlib

import (
	"os"
	"testing"
)

// A directory in memory is on a tmpfs, empty, and removed when the test ends.
func TestAMemoryDirectoryIsATmpfsDirectory(t *testing.T) {
	dir := MemoryDir(t)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 || !onTmpfs(dir) {
		t.Errorf("%s: %d entries, %v, tmpfs %v", dir, len(entries), err, onTmpfs(dir))
	}
}
