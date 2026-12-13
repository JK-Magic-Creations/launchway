//go:build !linux

package testlib

import "testing"

// MemoryDir is a new directory on a tmpfs; only Linux has one the tests can rely on.
func MemoryDir(t testing.TB) string {
	t.Helper()
	t.Fatal("a directory on a tmpfs needs Linux")
	return ""
}
