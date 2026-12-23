package role

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
)

// This file is the restore of a whole disk from bundles, one repository at a time, so that it can be stopped by a failure or a crash
// and run again. The disk says that a restore is being made on it: a file under the storage root, written when the restore begins on a
// disk that holds no repository and taken away when every repository is there. The file has a line for each repository that was put
// back, compared with its entry and flushed to disk.

// restoreProgressName is the file, under the storage root, of a restore that is not finished.
const restoreProgressName = ".restore-progress"

var (
	// ErrHoldsRepositories is a restore asked of a disk that holds repositories no restore left unfinished.
	ErrHoldsRepositories = errors.New("role: the Git disk to restore into holds repositories already")
	// ErrNotHalfRestored is a repository on the disk that holds refs other than the entry's, which no stopped restore leaves.
	ErrNotHalfRestored = errors.New("role: the repository holds other refs than the manifest names, so it is not replaced")
)

// Restore is the restore of one disk.
type Restore struct {
	s    *Storage
	done map[string]bool
}

// BeginRestore begins the restore of a disk that holds no repository, or takes up the one that did not finish on it.
func (s *Storage) BeginRestore() (_ *Restore, err error) {
	if err = s.checkRoots(); err != nil {
		return nil, err
	}
	r := &Restore{s: s, done: map[string]bool{}}
	f, err := s.dirs.Open(restoreProgressName)
	if err == nil {
		text, rerr := io.ReadAll(f)
		if err = errors.Join(rerr, f.Close()); err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(text), "\n") {
			r.done[line] = true
		}
		return r, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	held, err := s.Repositories()
	if err != nil {
		return nil, err
	}
	if len(held) != 0 {
		return nil, ErrHoldsRepositories
	}
	return r, r.note("")
}

// note adds a line to the file of the restore and flushes it, with the name of the file.
func (r *Restore) note(line string) error {
	f, err := r.s.dirs.OpenFile(restoreProgressName, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	// The line starts with its own end of line, so one that a crash cut short does not run into the next.
	_, err = f.WriteString("\n" + line)
	return errors.Join(err, f.Sync(), f.Close(), r.s.syncPath("."))
}

// restoredLine names a repository and the state it was restored to.
func restoredLine(e BundleEntry) string {
	h := sha256.New()
	// Ref names hold no space or line break, so the text is one state and no other.
	text := e.Object + " " + e.RefStorage + " " + e.Head
	for _, ref := range e.Refs {
		text += "\n" + ref.Hash + " " + ref.Name
	}
	h.Write([]byte(text))
	return e.Organization.String() + " " + e.Repository.String() + " " + hex.EncodeToString(h.Sum(nil))
}

// Repository puts back the repository of an entry from the bundle at path (see RestoreBundle). One that this restore has put back
// already is left as it is. One that a stopped run left half made, which holds no ref or exactly the entry's, is made again. Any other
// that is there is refused (ErrNotHalfRestored) and not touched.
func (r *Restore) Repository(ctx context.Context, e BundleEntry, path string) error {
	there, err := r.s.Exists(e.Organization, e.Repository)
	if err != nil {
		return err
	}
	line := restoredLine(e)
	if there {
		if r.done[line] {
			return nil
		}
		got, serr := r.s.Snapshot(ctx, e.Organization, e.Repository)
		if serr != nil {
			return serr
		}
		if len(got.Refs) != 0 && !slices.Equal(got.Refs, e.Refs) {
			return ErrNotHalfRestored
		}
		if err = r.s.Delete(ctx, e.Organization, e.Repository); err != nil {
			return fmt.Errorf("role: remove the half restored repository: %w", err)
		}
	}
	if err = r.s.RestoreBundle(ctx, e, path); err != nil {
		return err
	}
	if err = r.flush(e); err != nil {
		return err
	}
	return r.note(line)
}

// flush asks the disk to keep what was put in the repository, before it is written down as restored.
func (r *Restore) flush(e BundleEntry) error {
	final, err := r.s.path(e.Organization, e.Repository)
	if err != nil {
		return err
	}
	rel, err := r.s.relative(final)
	if err != nil {
		return err
	}
	return r.s.syncTree(rel)
}

// Finish ends the restore, once every repository of the manifest is on the disk and no other is: the disk then takes no further
// restore.
func (r *Restore) Finish(entries int) error {
	held, err := r.s.Repositories()
	if err != nil {
		return err
	}
	if len(held) != entries {
		return fmt.Errorf("role: the restored disk holds %d repositories and the manifest names %d", len(held), entries)
	}
	if err = r.s.dirs.Remove(restoreProgressName); err != nil {
		return err
	}
	return r.s.syncPath(".")
}
