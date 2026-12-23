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
// already is left as it is, and so is one that was put back whole and not written down (see keep). One that a stopped run left half
// made, which holds no ref or exactly the entry's, is made again, and only once its bundle is known to be there: nothing is moved for a
// bundle that cannot replace it. Any other that is there is refused (ErrNotHalfRestored) and not touched.
func (r *Restore) Repository(ctx context.Context, e BundleEntry, path string) error {
	there, err := r.s.Exists(e.Organization, e.Repository)
	if err != nil {
		return err
	}
	line := restoredLine(e)
	aside := ""
	if there {
		if r.done[line] {
			return nil
		}
		kept, kerr := r.keep(ctx, e)
		if kerr != nil {
			return kerr
		}
		if kept {
			return r.record(e, line)
		}
		if err = checkBundleBytes(e, path); err != nil {
			return fmt.Errorf("role: the repository on the disk is left as it is, since its bundle cannot replace it: %w", err)
		}
		if aside, err = r.s.setAside(ctx, e.Organization, e.Repository); err != nil {
			return fmt.Errorf("role: move the half restored repository aside: %w", err)
		}
	}
	if err = r.s.RestoreBundle(ctx, e, path); err != nil {
		if aside != "" {
			err = fmt.Errorf("%w (what was on the disk before is kept at %s)", err, aside)
		}
		return err
	}
	return r.record(e, line)
}

// keep says the repository on the disk is the entry's and whole: its refs are the entry's, Git finds every object they need, and
// HEAD, set here when the run was stopped before it was, names what the entry says. It refuses one with other refs.
func (r *Restore) keep(ctx context.Context, e BundleEntry) (kept bool, err error) {
	got, err := r.s.Snapshot(ctx, e.Organization, e.Repository)
	if err != nil {
		return false, err
	}
	if len(got.Refs) != 0 && !slices.Equal(got.Refs, e.Refs) {
		return false, ErrNotHalfRestored
	}
	if !slices.Equal(got.Refs, e.Refs) || got.Object != e.Object || got.RefStorage != e.RefStorage {
		return false, nil
	}
	l, err := r.s.acquire(e.Organization, e.Repository)
	if err != nil {
		return false, err
	}
	defer l.release()
	ctx, end := leaseContext(ctx, l)
	defer func() { err = errors.Join(err, end()) }()
	ctx, cancel := context.WithTimeout(ctx, restoreTimeout)
	defer cancel()
	if _, ferr := r.s.leaseCommand(ctx, l, "fsck", "--full", "--no-dangling", "--no-progress"); ferr != nil {
		// A check that was stopped has found nothing wrong; one that failed leaves the repository to be made again.
		return false, ctx.Err()
	}
	if e.Head != "" {
		if _, err = r.s.readCommand(ctx, l, "symbolic-ref", "HEAD", e.Head); err != nil {
			return false, err
		}
	}
	got, err = r.s.snapshot(ctx, l, e.Organization, e.Repository)
	return err == nil && got.Same(e), err
}

// record writes down that the repository of an entry is restored, once the disk holds it.
func (r *Restore) record(e BundleEntry, line string) error {
	if err := r.flush(e); err != nil {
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
