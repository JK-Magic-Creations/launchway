//go:build unix

package sandbox_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/sandbox"
)

// reopened is the mode that gives a directory of a test back to its owner, so that it can be removed.
var reopened = fs.ModeDir | 0o700

// Left is what decides whether a workspace has to be given back before the program that made it removes it.
func TestLeftFindsWhatOwnIsFor(t *testing.T) {
	file := func(t *testing.T, dir string, mode fs.FileMode) {
		t.Helper()
		path := filepath.Join(dir, "tool")
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		make func(t *testing.T, dir string)
		uid  int
		want bool
	}{
		"its own plain files":    {func(t *testing.T, dir string) { file(t, dir, 0o700) }, os.Getuid(), false},
		"a file of another user": {func(t *testing.T, dir string) { file(t, dir, 0o700) }, os.Getuid() + 1, true},
		"a set-user-id file":     {func(t *testing.T, dir string) { file(t, dir, 0o700|fs.ModeSetuid) }, os.Getuid(), true},
		"a set-group-id file":    {func(t *testing.T, dir string) { file(t, dir, 0o700|fs.ModeSetgid) }, os.Getuid(), true},
		"a link, whatever it points at": {func(t *testing.T, dir string) {
			if err := os.Symlink("/", filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}
		}, os.Getuid(), false},
		"a directory that cannot be read": {func(t *testing.T, dir string) {
			closed := filepath.Join(dir, "closed")
			if err := os.Mkdir(closed, 0o000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(closed, reopened); err != nil {
					t.Error(err)
				}
			})
		}, os.Getuid(), os.Getuid() != 0},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			c.make(t, dir)
			if got := sandbox.Left(dir, c.uid); got != c.want {
				t.Errorf("Left = %t, want %t", got, c.want)
			}
		})
	}
	if !sandbox.Left(filepath.Join(t.TempDir(), "gone"), os.Getuid()) {
		t.Error("a directory that cannot be looked at is said to hold nothing")
	}
}

// What could not be given back is an error, never a silent success. What this process may do with another user's id is the
// machine's to say, so success is held to what was done and no particular refusal is expected.
func TestOwnSaysWhatItCouldNotDo(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"a directory that is not there": filepath.Join(t.TempDir(), "gone"), "a file, not a directory": file} {
		if err := sandbox.Own(path, os.Getuid(), os.Getgid()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}

	dir := t.TempDir()
	closed := filepath.Join(dir, "closed")
	if err := os.Mkdir(closed, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(closed, reopened); err != nil {
			t.Error(err)
		}
	})
	_, unreadable := os.ReadDir(closed)
	if err := sandbox.Own(dir, os.Getuid(), os.Getgid()); (err == nil) != (unreadable == nil) {
		t.Errorf("a directory with one that reads with %v: Own says %v", unreadable, err)
	}

	given, other := t.TempDir(), os.Getuid()+1
	err := sandbox.Own(given, other, os.Getgid())
	info, serr := os.Stat(given)
	if serr != nil {
		t.Fatal(serr)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || err == nil && int(st.Uid) != other {
		t.Errorf("success without the directory having been given to %d", other)
	}
}

func TestTheNoteOfAStrictStepSaysWhy(t *testing.T) {
	note := sandbox.StrictNote("there is no user namespace")
	if !strings.Contains(note, "there is no user namespace") || !strings.HasSuffix(note, "\n") || strings.Count(note, "\n") != 1 {
		t.Errorf("the note %q", note)
	}
}
