package blob_test

import (
	"io/fs"
	"os"
	"strings"
	"testing"
)

// storedFiles lists the files under dir, as names relative to it, without following links.
func storedFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := fs.WalkDir(os.DirFS(dir), ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			out = append(out, name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func countFiles(t *testing.T, dir string) int { return len(storedFiles(t, dir)) }

// theStoredObject is the one file under dir/objects.
func theStoredObject(t *testing.T, dir string) string {
	t.Helper()
	var found []string
	for _, name := range storedFiles(t, dir) {
		if strings.HasPrefix(name, "objects/") {
			found = append(found, name)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d stored objects, want 1: %v", len(found), found)
	}
	return found[0]
}

// withRoot runs fn on a root that cannot be left through a link, so a test that changes the bytes of a store changes only its own.
func withRoot(t *testing.T, dir string, fn func(root *os.Root) error) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	err = fn(root)
	if cerr := root.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
}

func readStored(t *testing.T, dir, name string) []byte {
	t.Helper()
	var out []byte
	withRoot(t, dir, func(root *os.Root) (err error) { out, err = root.ReadFile(name); return })
	return out
}

func writeStored(t *testing.T, dir, name string, b []byte) {
	t.Helper()
	withRoot(t, dir, func(root *os.Root) error { return root.WriteFile(name, b, 0o600) })
}

func removeStored(t *testing.T, dir, name string) {
	t.Helper()
	withRoot(t, dir, func(root *os.Root) error { return root.Remove(name) })
}
