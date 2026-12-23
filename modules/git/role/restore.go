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
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// This file is the restore of a whole disk from bundles, one repository at a time, so that it can be stopped by a failure or a crash
// and run again. The disk says that a restore is being made on it: a file under the storage root, written when the restore begins on a
// disk that holds no repository and taken away when every repository is there. The file has a line for each repository that was put
// back, compared with its entry and flushed to disk. While that file is there the disk is neither adopted nor served (CheckRestored):
// a repository a stopped run had only just made is there and empty, and would be taken for one with nothing in it.

// restoreProgressName is the file, under the storage root, of a restore that is not finished.
const restoreProgressName = ".restore-progress"

var (
	// ErrHoldsRepositories is a restore asked of a disk that holds repositories no restore left unfinished.
	ErrHoldsRepositories = errors.New("role: the Git disk to restore into holds repositories already")
	// ErrNotHalfRestored is a repository on the disk that holds refs, and not the entry's: others, or only some of them as a run killed
	// while Git named them leaves. It is not replaced without the operator.
	ErrNotHalfRestored = errors.New("role: the repository holds other refs than the manifest names, so it is not replaced")
	// ErrRestoreUnfinished is a disk that was to be served or adopted while a restore on it is not finished.
	ErrRestoreUnfinished = errors.New("role: the Git disk holds a restore that is not finished: run `server git-restore` again to finish it, " +
		"or give it up with `server git-restore -git-root DIR -give-up`")
	// ErrNoRestore is a restore given up on a disk that has none unfinished.
	ErrNoRestore = errors.New("role: the Git disk holds no unfinished restore")
)

// movedAsideError is a repository that was moved out of its address and then not restored: it says where what was there is kept.
type movedAsideError struct {
	At  string
	Err error
}

func (e *movedAsideError) Error() string {
	return e.Err.Error() + " (what was on the disk before is kept at " + e.At + ")"
}

func (e *movedAsideError) Unwrap() error { return e.Err }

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
	r := &Restore{s: s}
	r.done, err = s.restoreRecord()
	if err == nil {
		return r, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	r.done = map[string]bool{}
	held, err := s.Repositories()
	if err != nil {
		return nil, err
	}
	if len(held) != 0 {
		return nil, ErrHoldsRepositories
	}
	return r, r.note("")
}

// restoreRecord is the lines of the file of an unfinished restore; fs.ErrNotExist when there is none.
func (s *Storage) restoreRecord() (map[string]bool, error) {
	f, err := s.dirs.Open(restoreProgressName)
	if err != nil {
		return nil, err
	}
	text, rerr := io.ReadAll(f)
	if err = errors.Join(rerr, f.Close()); err != nil {
		return nil, err
	}
	lines := map[string]bool{}
	for _, line := range strings.Split(string(text), "\n") {
		lines[line] = true
	}
	return lines, nil
}

// CheckRestored refuses a disk with a restore that is not finished (ErrRestoreUnfinished).
func (s *Storage) CheckRestored() error {
	switch _, err := s.dirs.Lstat(restoreProgressName); {
	case err == nil:
		return ErrRestoreUnfinished
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return nil
}

// GiveUpRestore ends an unfinished restore as it stands, on the operator's word, so the disk can be adopted and served. It first hands
// report the repositories that are on the disk and are not as a restore wrote them down (never restored, or changed, emptied or
// unreadable since), each of which is served as it is;
// the restore is given up only when report has said them, since they cannot be listed afterwards.
func (s *Storage) GiveUpRestore(ctx context.Context, report func(unrestored [][2]uuid.UUID) error) error {
	lines, err := s.restoreRecord()
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNoRestore
	}
	if err != nil {
		return err
	}
	held, err := s.Repositories()
	if err != nil {
		return err
	}
	var unrestored [][2]uuid.UUID
	for _, id := range held {
		// A line names the whole state, so a repository that reads as one of them is what was restored. One that cannot be read is not.
		got, serr := s.Snapshot(ctx, id[0], id[1])
		if err = ctx.Err(); err != nil {
			return err
		}
		if serr != nil || !lines[restoredLine(got)] {
			unrestored = append(unrestored, id)
		}
	}
	if err = report(unrestored); err != nil {
		return err
	}
	return s.endRestore()
}

// endRestore takes the file of the restore away.
func (s *Storage) endRestore() error {
	if err := s.dirs.Remove(restoreProgressName); err != nil {
		return err
	}
	return s.syncPath(".")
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

// Repository puts back the repository of an entry from the bundle at path (see RestoreBundle). One that this restore has put back and
// that is still exactly the entry's is left as it is (see restored), and so is one that was put back whole and not written down (see
// keep). One that a stopped run left half made with no ref, or with the entry's refs and objects missing, is made again, and only once
// its bundle is known to be there: nothing is moved for a bundle that cannot replace it. One with only some of the entry's refs, or
// with others, is refused (ErrNotHalfRestored) and not touched.
func (r *Restore) Repository(ctx context.Context, e BundleEntry, path string) error {
	there, err := r.s.Exists(e.Organization, e.Repository)
	if err != nil {
		return err
	}
	line := restoredLine(e)
	aside := ""
	if there {
		if done, derr := r.restored(ctx, e, line); derr != nil || done {
			return derr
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
			err = fmt.Errorf("role: move the half restored repository aside: %w", err)
			if aside != "" {
				err = &movedAsideError{At: aside, Err: err}
			}
			return err
		}
	}
	if err = r.s.RestoreBundle(ctx, e, path); err != nil {
		if aside != "" {
			err = &movedAsideError{At: aside, Err: err}
		}
		return err
	}
	return r.record(e, line)
}

// restored says the repository on the disk was written down as restored and is still exactly what the entry says: its formats, HEAD
// and every ref. The line outlives the repository, which may since have been taken away and made again only in part: Git names the refs
// of one transaction file by file, so a run that was killed can leave some of them and not the others. Anything else goes on to keep.
func (r *Restore) restored(ctx context.Context, e BundleEntry, line string) (bool, error) {
	if !r.done[line] {
		return false, nil
	}
	got, err := r.s.Snapshot(ctx, e.Organization, e.Repository)
	return err == nil && got.Same(e), err
}

// keep says the repository on the disk is the entry's and whole: its refs are the entry's, it is not shallow, Git finds every object
// they need, and HEAD, set here when the run was stopped before it was, names what the entry says. It refuses one with other refs.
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
	// A shallow repository lacks history that Git's check does not miss, and no restore makes one.
	if _, serr := os.Lstat(filepath.Join(l.path, "shallow")); !errors.Is(serr, fs.ErrNotExist) {
		return false, serr
	}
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
	return r.s.endRestore()
}
