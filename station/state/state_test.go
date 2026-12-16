package state

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/google/uuid"
)

// identity is a Station's identity for the tests, with a key the test makes.
func identity() Identity {
	return Identity{
		Server:       "https://launchway.example.com",
		Organization: "acme",
		Station:      uuid.New(),
		Pool:         uuid.New(),
		KeyVersion:   1,
		Labels:       []string{"linux", "x64"},
	}
}

func newKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func openDir(t *testing.T) (*Dir, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return d, path
}

func TestTheIdentityAndTheKeySurviveARoundTrip(t *testing.T) {
	d, path := openDir(t)
	id, key := identity(), newKey(t)
	if err := d.Save(id, key); err != nil {
		t.Fatal(err)
	}
	got, gotKey, err := d.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, id) || !reflect.DeepEqual(gotKey, key) {
		t.Fatalf("loaded %+v and a key of %d bytes; saved %+v and %d bytes", got, len(gotKey), id, len(key))
	}
	for name, want := range map[string]os.FileMode{"": 0o700, identityFile: 0o600, keyFile: 0o600} {
		info, err := os.Stat(filepath.Join(path, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Errorf("%q has mode %v, want %v", name, info.Mode().Perm(), want)
		}
	}
}

func TestALoadRefusesAFileWithWiderPermissions(t *testing.T) {
	for _, name := range []string{identityFile, keyFile} {
		d, path := openDir(t)
		if err := d.Save(identity(), newKey(t)); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(path, name), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := d.Load(); !errors.Is(err, ErrPermissions) {
			t.Errorf("a %s readable by others: %v, want ErrPermissions", name, err)
		}
	}
	dir := filepath.Join(t.TempDir(), "open")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); !errors.Is(err, ErrPermissions) {
		t.Errorf("a directory others may enter: %v, want ErrPermissions", err)
	}
}

func TestAnInterruptedWriteLeavesTheOldFile(t *testing.T) {
	d, path := openDir(t)
	old, oldKey := identity(), newKey(t)
	if err := d.Save(old, oldKey); err != nil {
		t.Fatal(err)
	}
	beforeRename = func() error { return errors.New("interrupted") }
	t.Cleanup(func() { beforeRename = func() error { return nil } })
	if err := d.Save(identity(), newKey(t)); err == nil {
		t.Fatal("a write that was interrupted reported no error")
	}
	beforeRename = func() error { return nil }
	got, gotKey, err := d.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, old) || !reflect.DeepEqual(gotKey, oldKey) {
		t.Fatalf("after the interrupted write the identity is %+v, want the old one", got)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != identityFile && e.Name() != keyFile {
			t.Errorf("the interrupted write left %s behind", e.Name())
		}
	}
}

func TestALoadOfAnEmptyDirectoryIsNotJoined(t *testing.T) {
	d, _ := openDir(t)
	if _, _, err := d.Load(); !errors.Is(err, ErrNotJoined) {
		t.Fatalf("an empty state directory: %v, want ErrNotJoined", err)
	}
}
