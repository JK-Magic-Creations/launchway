package state

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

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

// setMode gives a file the mode a test needs, which may be wider than the Station allows: the refusal of such a file is what is tested.
func setMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// makeDir makes a directory with the mode given, which may be wider than the Station allows, for the same reason as setMode.
func makeDir(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Mkdir(path, mode); err != nil {
		t.Fatal(err)
	}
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
		setMode(t, filepath.Join(path, name), 0o644)
		if _, _, err := d.Load(); !errors.Is(err, ErrPermissions) {
			t.Errorf("a %s readable by others: %v, want ErrPermissions", name, err)
		}
	}
	dir := filepath.Join(t.TempDir(), "open")
	makeDir(t, dir, 0o755)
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
	d.beforeRename = func() error { return errors.New("interrupted") }
	if err := d.Save(identity(), newKey(t)); err == nil {
		t.Fatal("a write that was interrupted reported no error")
	}
	d.beforeRename = func() error { return nil }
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

func TestOpenRefusesAPathThatIsNotADirectoryOrCannotBeMade(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(file); err == nil {
		t.Error("a file was opened as a state directory")
	}
	if _, err := Open(filepath.Join(file, "under")); err == nil {
		t.Error("a directory was made under a file")
	}
	if _, err := Open(""); err == nil {
		t.Error("an empty path was opened")
	}
}

func TestLoadRefusesAKeyOfTheWrongLengthAndAnIdentityThatIsNotJSON(t *testing.T) {
	d, path := openDir(t)
	if err := d.Save(identity(), newKey(t)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, keyFile), []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Load(); err == nil {
		t.Error("a key of the wrong length was loaded")
	}
	if err := os.WriteFile(filepath.Join(path, identityFile), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Load(); err == nil {
		t.Error("an identity that is not JSON was loaded")
	}
}

func TestLoadOfAnIdentityWithoutAKeyIsNotJoined(t *testing.T) {
	d, path := openDir(t)
	if err := d.Save(identity(), newKey(t)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(path, keyFile)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Load(); !errors.Is(err, ErrNotJoined) {
		t.Fatalf("an identity without its key: %v, want ErrNotJoined", err)
	}
}

func TestSaveRefusesANonKeyAndAWriteToAVanishedDirectory(t *testing.T) {
	d, path := openDir(t)
	if err := d.Save(identity(), ed25519.PrivateKey("short")); err == nil {
		t.Error("a key that is not Ed25519 was saved")
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := d.Save(identity(), newKey(t)); err == nil {
		t.Error("a write into a directory that is gone reported no error")
	}
}

// The lock of the state directory: one writer, or many readers; a second writer or a reader beside a writer is refused, and the lock is
// free again once let go.
func TestTheStateDirectoryLockIsExclusiveForAWriterAndSharedForReaders(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	unlockA, err := d.TryLock(true)
	if err != nil {
		t.Fatal(err)
	}
	unlockB, err := d.TryLock(true)
	if err != nil {
		t.Fatalf("two readers: %v", err)
	}
	if _, err = d.TryLock(false); !errors.Is(err, ErrLocked) {
		t.Fatalf("a writer beside readers: %v", err)
	}
	if err = errors.Join(unlockA(), unlockB()); err != nil {
		t.Fatal(err)
	}
	unlockW, err := d.TryLock(false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.TryLock(false); !errors.Is(err, ErrLocked) {
		t.Fatalf("a second writer: %v", err)
	}
	if _, err = d.TryLock(true); !errors.Is(err, ErrLocked) {
		t.Fatalf("a reader beside a writer: %v", err)
	}
	if err = unlockW(); err != nil {
		t.Fatal(err)
	}
	if _, err = d.TryLock(false); err != nil {
		t.Fatalf("after the writer let go: %v", err)
	}
}

// Lock waits for the holder to let go, and gives up with ErrLocked when its context ends first, without keeping the lock it was given
// after that.
func TestWaitingForTheStateDirectoryLockEndsWithTheContext(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	holder, err := d.TryLock(false)
	if err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err = d.Lock(short, true); !errors.Is(err, ErrLocked) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a wait that ends with the context: %v", err)
	}
	got := make(chan error, 1)
	go func() {
		unlock, lerr := d.Lock(t.Context(), false)
		if lerr == nil {
			lerr = unlock()
		}
		got <- lerr
	}()
	if err = holder(); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-got:
		if err != nil {
			t.Fatalf("the wait ends when the holder lets go: %v", err)
		}
	case <-t.Context().Done():
		t.Fatal("canceled")
	}
	// The abandoned wait above must not be holding the lock now.
	again, err := d.TryLock(false)
	if err != nil {
		t.Fatalf("a wait that gave up keeps the lock: %v", err)
	}
	if err = again(); err != nil {
		t.Fatal(err)
	}
}
