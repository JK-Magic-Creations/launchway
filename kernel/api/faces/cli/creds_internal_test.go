package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func chmodTo(t *testing.T, path string, mode fs.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func writePrivate(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A file that passed the look at its path is not the file that is read when the path is swapped between the two: what is judged is
// the open file, so a swap for a file open to others, or a link to one, is refused and its content is never returned.
func TestATokenFileSwappedBetweenTheCheckAndTheReadIsRefused(t *testing.T) {
	dir := t.TempDir()
	good := "token-" + strings.Repeat("a", 20)
	wide := filepath.Join(dir, "wide")
	writePrivate(t, wide, good+"\n")
	chmodTo(t, wide, 0o644)
	mine := filepath.Join(dir, "mine")
	writePrivate(t, mine, good+"\n")
	swaps := map[string]func(path string){
		"a link to a private file": func(path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(mine, path); err != nil {
				t.Fatal(err)
			}
		},
		"a file open to others": func(path string) {
			if err := os.Rename(wide, path); err != nil {
				t.Fatal(err)
			}
		},
		"a link": func(path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(wide, path); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, swap := range swaps {
		path := filepath.Join(dir, "token")
		writePrivate(t, path, good+"\n")
		got, err := readTokenFileWith(path, func() { swap(path) })
		if got != "" || err == nil {
			t.Errorf("%s: read %q, %v", name, got, err)
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		writePrivate(t, wide, good+"\n")
		chmodTo(t, wide, 0o644)
	}
}

func TestTheCredentialsFileSwappedBetweenTheCheckAndTheReadIsRefused(t *testing.T) {
	config := t.TempDir()
	if err := save(config, store{Profiles: map[string]Profile{}}); err != nil {
		t.Fatal(err)
	}
	path, err := storePath(config)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other.json")
	writePrivate(t, other, `{"version":1,"profiles":{}}`)
	chmodTo(t, other, 0o644)
	_, err = loadWith(config, func() {
		if rerr := os.Rename(other, path); rerr != nil {
			t.Fatal(rerr)
		}
	})
	if !errors.Is(err, ErrNotPrivate) {
		t.Errorf("a swapped credentials file: %v", err)
	}
}

func TestATokenFileLargerThanAnyTokenIsRefusedUnread(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	writePrivate(t, path, strings.Repeat("a", maxToken*4))
	if _, err := readTokenFile(path); !errors.Is(err, ErrBadToken) {
		t.Errorf("a large token file: %v", err)
	}
}
