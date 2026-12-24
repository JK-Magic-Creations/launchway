//go:build unix

package sandbox_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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

// What could not be given back is an error, never a silent success.
func TestOwnSaysWhatItCouldNotDo(t *testing.T) {
	if err := sandbox.Own(filepath.Join(t.TempDir(), "gone"), os.Getuid(), os.Getgid()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a directory that is not there: %v", err)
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
	// Root may do both, so for root neither is an error: errors.Is(err, nil) holds only for no error.
	want := fs.ErrPermission
	if os.Getuid() == 0 {
		want = nil
	}
	if err := sandbox.Own(dir, os.Getuid(), os.Getgid()); !errors.Is(err, want) {
		t.Errorf("a directory that cannot be read: %v", err)
	}
	if err := sandbox.Own(t.TempDir(), 0, 0); !errors.Is(err, want) {
		t.Errorf("giving files to root: %v", err)
	}
}

func TestTheNoteOfAStrictStepSaysWhy(t *testing.T) {
	note := sandbox.StrictNote("there is no user namespace")
	if !strings.Contains(note, "there is no user namespace") || !strings.HasSuffix(note, "\n") || strings.Count(note, "\n") != 1 {
		t.Errorf("the note %q", note)
	}
}
