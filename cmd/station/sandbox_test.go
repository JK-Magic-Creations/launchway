package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/sandbox"
)

// Where the container's root is the machine's, giving a workspace back would hand it to root: the user map is checked first, and
// nothing is changed, not even the set-user-id bit of a file.
func TestNothingIsGivenBackWhereTheMapCheckFails(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "tool")
	if err := os.WriteFile(tool, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tool, 0o700|fs.ModeSetuid); err != nil {
		t.Fatal(err)
	}
	rootful := filepath.Join(t.TempDir(), "uid_map")
	if err := os.WriteFile(rootful, []byte("         0          0 4294967295\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, userMap := range map[string]string{"a rootful runtime": rootful, "a map that cannot be read": filepath.Join(dir, "absent")} {
		var said bytes.Buffer
		if code := sandboxOwn([]string{strconv.Itoa(os.Getuid())}, &said, userMap, dir); code != sandbox.ExitRootReachable {
			t.Errorf("%s: ended with %d, %s", name, code, said.String())
		}
		info, err := os.Lstat(tool)
		if err != nil || info.Mode()&fs.ModeSetuid == 0 {
			t.Errorf("%s: the file was changed: %v %v", name, info.Mode(), err)
		}
	}
}
