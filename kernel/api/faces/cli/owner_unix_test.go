//go:build unix

package cli

import (
	"io/fs"
	"os"
	"syscall"
	"testing"
)

// ownedInfo is what the system says of a file, with an owner of the test's choice: no file of the machine has to belong to root for it.
type ownedInfo struct {
	fs.FileInfo
	owner uint32
}

func (o ownedInfo) Sys() any { return &syscall.Stat_t{Uid: o.owner} }

func TestOwnershipIsTheRunningUsers(t *testing.T) {
	info, err := os.Stat(t.TempDir())
	if err != nil || !ownedByUser(info, false) {
		t.Fatalf("a folder the test made is not its own: %v", err)
	}
	own, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("the system says %T of a file", info.Sys())
	}
	user := own.Uid
	for _, c := range []struct {
		name         string
		owner        uint32
		orRoot, want bool
	}{
		{"the user's own", user, false, true},
		{"the user's own, where root is allowed", user, true, true},
		{"root's", 0, false, user == 0},
		{"root's, where root is allowed", 0, true, true},
		{"somebody else's", user + 1, false, false},
		{"somebody else's, where root is allowed", user + 1, true, false},
	} {
		if got := ownedByUser(ownedInfo{info, c.owner}, c.orRoot); got != c.want {
			t.Errorf("a file that is %s: taken %v, want %v", c.name, got, c.want)
		}
	}
}
