// Package state keeps a Station's identity on disk: the server it joined, its Organization, its id in the pool, the version of its
// key and its labels in station.json, and the private key in station.key. Both files are private to the person who runs the
// Station: the directory is made 0700 and each file 0600, and a file with any wider permission is refused, not read. A write
// replaces a file in one step, so a write that is interrupted leaves the file it replaces.
//
// The private key and the join code are never printed or logged by this package or by its callers.
package state

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"

	"github.com/google/uuid"
)

const (
	identityFile = "station.json"
	keyFile      = "station.key"
	dirMode      = 0o700
	fileMode     = 0o600
)

// ErrPermissions is returned when a file or the directory is readable or writable by anyone but its owner.
var ErrPermissions = errors.New("state: the file is readable or writable by others; the Station refuses it")

// ErrNotJoined is returned when there is no identity in the directory yet: the Station has not joined.
var ErrNotJoined = errors.New("state: the Station has not joined: there is no identity in the state directory")

// Identity is what a Station knows about itself. It holds no secret: the key is in station.key.
type Identity struct {
	// Server is the address of the server the Station joined, as the operator configured it.
	Server string `json:"server"`
	// Organization is the slug the Station joined under; OrganizationID, Station and Pool are the ids the server answered. The
	// signed requests name OrganizationID and Station.
	Organization   string    `json:"organization"`
	OrganizationID uuid.UUID `json:"organization_id"`
	Station        uuid.UUID `json:"station"`
	Pool           uuid.UUID `json:"pool"`
	// KeyVersion is the version of the key the server knows the Station by.
	KeyVersion int `json:"key_version"`
	// Labels are the labels the join code gave the Station.
	Labels []string `json:"labels"`
}

// Dir is a state directory: the place a Station keeps its identity.
type Dir struct {
	path string
	// beforeRename is run after a new file is written and synced, before it replaces the old one. A test sets it to interrupt a write.
	beforeRename func() error
}

// ErrLocked means another process holds the lock of the state directory.
var ErrLocked = errors.New("state: another process holds the state directory")

// TryLock takes the lock of the state directory: exclusive for a command that writes the identity (join, rotate-key), shared for one that
// only reads it (run). It does not wait: ErrLocked says another process holds it in a way that conflicts. The lock is on the directory
// itself, so it lasts as long as unlock is not called or the process lives, and a file that is replaced does not move it.
func (d *Dir) TryLock(shared bool) (unlock func() error, err error) {
	f, err := os.Open(d.path)
	if err != nil {
		return nil, fmt.Errorf("state: open the directory to lock it: %w", err)
	}
	how := syscall.LOCK_EX
	if shared {
		how = syscall.LOCK_SH
	}
	if err = syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB); err != nil {
		return nil, errors.Join(ErrLocked, f.Close())
	}
	return f.Close, nil
}

// Lock is TryLock that waits for the lock until ctx ends. The wait is the kernel's own (a blocking flock in a goroutine, not a loop that
// tries again); when ctx ends first the goroutine lets go of the lock the moment it is given, so a command that gave up does not keep it.
func (d *Dir) Lock(ctx context.Context, shared bool) (unlock func() error, err error) {
	f, err := os.Open(d.path)
	if err != nil {
		return nil, fmt.Errorf("state: open the directory to lock it: %w", err)
	}
	how := syscall.LOCK_EX
	if shared {
		how = syscall.LOCK_SH
	}
	got := make(chan error)
	abandoned := make(chan struct{})
	task := spawn.Go(ctx, "lock the state directory", func(context.Context) error {
		ferr := syscall.Flock(int(f.Fd()), how)
		select {
		case got <- ferr:
		case <-abandoned:
			return f.Close() // nobody is waiting any more: let go of the lock at once
		}
		return nil
	})
	select {
	case ferr := <-got:
		if werr := task.Wait(ctx); werr != nil {
			return nil, errors.Join(ErrLocked, werr, f.Close())
		}
		if ferr != nil {
			return nil, errors.Join(ErrLocked, f.Close())
		}
		return f.Close, nil
	case <-ctx.Done():
		close(abandoned) // the task ends by itself, as soon as the lock is given to it, and closes its file
		return nil, errors.Join(ErrLocked, ctx.Err())
	}
}

// Open returns the state directory at path. It creates the directory 0700 when it does not exist and refuses an existing one that
// others may read or write.
func Open(path string) (*Dir, error) {
	if path == "" {
		return nil, errors.New("state: a state directory is needed")
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if merr := os.MkdirAll(path, dirMode); merr != nil {
			return nil, fmt.Errorf("state: make the directory: %w", merr)
		}
		if cerr := os.Chmod(path, dirMode); cerr != nil {
			return nil, fmt.Errorf("state: set the directory's mode: %w", cerr)
		}
	case err != nil:
		return nil, fmt.Errorf("state: read the directory: %w", err)
	case !info.IsDir():
		return nil, fmt.Errorf("state: %s is not a directory", path)
	case info.Mode().Perm()&0o077 != 0:
		return nil, fmt.Errorf("%w: %s", ErrPermissions, path)
	}
	return &Dir{path: path, beforeRename: func() error { return nil }}, nil
}

// Save writes the key and then the identity. A crash between the two writes leaves a key the identity does not name, so the server
// refuses what the Station signs with it and the Station must join again: it never makes a request the server accepts under another
// Station's identity.
func (d *Dir) Save(id Identity, key ed25519.PrivateKey) error {
	if len(key) != ed25519.PrivateKeySize {
		return errors.New("state: the key is not an Ed25519 private key")
	}
	if err := d.writeAtomic(keyFile, []byte(key)); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(id, "", "  ")
	if err != nil {
		return fmt.Errorf("state: encode the identity: %w", err)
	}
	return d.writeAtomic(identityFile, raw)
}

// Load reads the identity and the key. It refuses a file with any permission beyond the owner's, and a directory without an
// identity with ErrNotJoined.
func (d *Dir) Load() (Identity, ed25519.PrivateKey, error) {
	var id Identity
	raw, err := readPrivate(d.path, identityFile)
	if err != nil {
		return id, nil, err
	}
	if jerr := json.Unmarshal(raw, &id); jerr != nil {
		return id, nil, fmt.Errorf("state: station.json: %w", jerr)
	}
	key, err := readPrivate(d.path, keyFile)
	if err != nil {
		return id, nil, err
	}
	if len(key) != ed25519.PrivateKeySize {
		return id, nil, errors.New("state: station.key does not hold an Ed25519 private key")
	}
	return id, ed25519.PrivateKey(key), nil
}

// readPrivate reads one file of the directory, refusing it when others may read or write it, and reports a missing identity as
// ErrNotJoined.
func readPrivate(dir, name string) ([]byte, error) {
	p := filepath.Join(dir, name)
	info, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotJoined
	}
	if err != nil {
		return nil, fmt.Errorf("state: read %s: %w", name, err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%w: %s has mode %v", ErrPermissions, name, info.Mode().Perm())
	}
	raw, err := os.ReadFile(filepath.Clean(p))
	if err != nil {
		return nil, fmt.Errorf("state: read %s: %w", name, err)
	}
	return raw, nil
}

// writeAtomic replaces dir/name with data: the data goes to a new file in the same directory, which is synced and then renamed over
// the old one, and the directory is synced. On any failure the new file is removed and the old one is left as it was.
func (d *Dir) writeAtomic(name string, data []byte) error {
	return writeFile(d.path, name, data, d.beforeRename)
}

// WriteFile writes data to a file of the directory whole or not at all, readable by this account only, and makes it durable: what the Station
// keeps on its disk is written by this one function.
func WriteFile(dir, name string, data []byte) error {
	return writeFile(dir, name, data, func() error { return nil })
}

func writeFile(dir, name string, data []byte, beforeRename func() error) (err error) {
	tmp, err := os.CreateTemp(dir, name+".tmp-*")
	if err != nil {
		return fmt.Errorf("state: write %s: %w", name, err)
	}
	closed := false
	defer func() {
		if err == nil {
			return
		}
		if !closed {
			err = errors.Join(err, tmp.Close())
		}
		// The temporary file is gone already when the rename was made; that is not a failure to clean up.
		if rerr := os.Remove(tmp.Name()); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			err = errors.Join(err, rerr)
		}
	}()
	if err = tmp.Chmod(fileMode); err != nil {
		return fmt.Errorf("state: write %s: %w", name, err)
	}
	if _, err = tmp.Write(data); err != nil {
		return fmt.Errorf("state: write %s: %w", name, err)
	}
	if err = tmp.Sync(); err != nil {
		return fmt.Errorf("state: write %s: %w", name, err)
	}
	closed = true
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("state: write %s: %w", name, err)
	}
	if err = beforeRename(); err != nil {
		return fmt.Errorf("state: write %s: %w", name, err)
	}
	if err = os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return fmt.Errorf("state: write %s: %w", name, err)
	}
	return syncDir(dir)
}

// syncDir makes a rename durable: the directory's entry is synced.
func syncDir(dir string) error {
	f, err := os.Open(filepath.Clean(dir))
	if err != nil {
		return fmt.Errorf("state: sync the directory: %w", err)
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return fmt.Errorf("state: sync the directory: %w", err)
	}
	return nil
}
