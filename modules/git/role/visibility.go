package role

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// The projection of who may read a repository without signing in. A repository is public in the projection when its file under
// visibility holds the public mark; a missing file, or one that holds anything else, means the repository is not public.
const (
	publicMark   = "public\n"
	maxMarkBytes = 16
	headBranch   = "refs/heads/"
)

// visibilityPath is the file of a repository in the projection, relative to the storage root.
func visibilityPath(org, repo uuid.UUID) string {
	return filepath.Join("visibility", org.String(), repo.String())
}

// SetPublic writes the projection of a repository: public makes it readable without a sign-in, and anything else makes it readable
// only by a signed-in caller. The file is replaced whole, so a reader sees the old value or the new one, never a part. Removing a
// file that is not there is not an error.
func (s *Storage) SetPublic(org, repo uuid.UUID, public bool) error {
	if org == uuid.Nil || repo == uuid.Nil {
		return fmt.Errorf("%w: an id is the zero id", ErrNotFound)
	}
	if err := s.checkRoots(); err != nil {
		return err
	}
	rel := visibilityPath(org, repo)
	if !public {
		if err := s.dirs.Remove(rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("role: remove the visibility of a repository: %w", err)
		}
		return nil
	}
	if err := s.dirs.MkdirAll(filepath.Dir(rel), 0o700); err != nil {
		return fmt.Errorf("role: make the visibility directory of an Organization: %w", err)
	}
	tmp := filepath.Join("visibility", ".tmp-"+uuid.NewString())
	f, err := s.dirs.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("role: write the visibility of a repository: %w", err)
	}
	_, err = io.WriteString(f, publicMark)
	err = errors.Join(err, f.Close())
	if err == nil {
		err = s.dirs.Rename(tmp, rel)
	}
	if err != nil {
		return errors.Join(fmt.Errorf("role: write the visibility of a repository: %w", err), s.dirs.Remove(tmp))
	}
	return nil
}

// Public says whether the projection holds a repository as public. A file that is not a plain file, or that holds anything other
// than the public mark, is not public. An error is a failure to read the projection, which the caller must not take as an answer.
func (s *Storage) Public(org, repo uuid.UUID) (bool, error) {
	if org == uuid.Nil || repo == uuid.Nil {
		return false, nil
	}
	if err := s.checkRoots(); err != nil {
		return false, err
	}
	rel := visibilityPath(org, repo)
	info, err := s.dirs.Lstat(rel)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("role: look at the visibility of a repository: %w", err)
	case !info.Mode().IsRegular():
		return false, nil
	}
	f, err := s.dirs.Open(rel)
	if err != nil {
		return false, fmt.Errorf("role: read the visibility of a repository: %w", err)
	}
	buf, err := io.ReadAll(io.LimitReader(f, maxMarkBytes))
	if err = errors.Join(err, f.Close()); err != nil {
		return false, fmt.Errorf("role: read the visibility of a repository: %w", err)
	}
	return string(buf) == publicMark, nil
}

// publicOnly is the Authorizer of the anonymous transport: a caller who has not signed in may read a public repository, and nothing
// else. No caller can hold the permission to push until the credentials that carry one exist, so a write is denied to everyone.
type publicOnly struct{ s *Storage }

// PublicOnly is the Authorizer of the transport this branch serves: anonymous clone and fetch of public repositories, nothing more.
// A private and a missing repository are answered alike, so existence is not told.
func PublicOnly(s *Storage) Authorizer { return publicOnly{s: s} }

func (p publicOnly) Authorize(_ context.Context, a Access) (Decision, error) {
	switch a.Operation {
	case Read:
		public, err := p.s.Public(a.Organization, a.Repository)
		if err != nil {
			return Decision{}, err
		}
		if public {
			return Decision{Verdict: Allow}, nil
		}
		return Decision{Verdict: NotFound}, nil
	case Write:
		return Decision{Verdict: Deny}, nil
	}
	return Decision{Verdict: NotFound}, nil
}

// defaultRef is the branch the repository's HEAD names, by its full name, or the empty string when HEAD names no branch. The
// repository has been inspected before this is read, so HEAD is a file of its own and not a link.
func (s *Storage) defaultRef(dir string) (string, error) {
	rel, err := s.relative(dir)
	if err != nil {
		return "", err
	}
	f, err := s.dirs.Open(filepath.Join(rel, "HEAD"))
	if err != nil {
		return "", lookFailed(err, "the head of the repository")
	}
	text, err := io.ReadAll(io.LimitReader(f, 4096))
	if err = errors.Join(err, f.Close()); err != nil {
		return "", fmt.Errorf("role: read the head of the repository: %w", err)
	}
	name, ok := strings.CutPrefix(strings.TrimSpace(string(text)), "ref: ")
	if !ok || !strings.HasPrefix(name, headBranch) {
		return "", nil
	}
	return name, nil
}

// touchesDefault says a push names the repository's default branch, or that its default cannot be read. Such a push runs with Git's
// refusal of non-fast-forward updates for every ref the push names (see gitCommand.denyNonFastForward).
func (s *Storage) touchesDefault(dir string, updates []RefUpdate) bool {
	def, err := s.defaultRef(dir)
	if err != nil {
		return true
	}
	for _, u := range updates {
		if def != "" && u.Ref == def {
			return true
		}
	}
	return false
}

// nameGate refuses a push that deletes the default branch, judged by the name of the ref alone.
type nameGate struct{ s *Storage }

// NewNameGate is the Gate of the transport: it refuses the deletion of a repository's default branch and allows everything else.
// The rules that need the objects of a push are inside Git's receive (see touchesDefault).
func NewNameGate(s *Storage) Gate { return nameGate{s: s} }

// msgDefaultDeleted is the words a push that deletes the default branch is refused in.
const msgDefaultDeleted = "The default branch of this repository cannot be deleted by a push, and nothing was changed. Choose another default branch first, then delete this one."

func (g nameGate) BeforePush(_ context.Context, p Push) error {
	path, err := g.s.path(p.Organization, p.Repository)
	if err != nil {
		return err
	}
	def, err := g.s.defaultRef(path)
	if err != nil {
		return err
	}
	for _, u := range p.Updates {
		if def != "" && u.Ref == def && u.Deleted() {
			return &Refusal{Message: msgDefaultDeleted}
		}
	}
	return nil
}
