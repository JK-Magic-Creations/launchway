package store

// The parts of the repository table that only hosted repositories (the
// launchway provider) need: creating one that must not already exist, moving
// one, and the trash. A deleted repository is not removed: its row moves to
// the path TrashPrefix+id (its home and name stay, so it can be restored) and
// its data stays in the repository storage until a purge is built.
// TODO: a deleted_at column in the next schema would replace the path marker.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/ids"
	istore "github.com/jk-magic-creations/launchway/internal/store"
)

// TrashPrefix starts the path of a repository in the trash. No valid
// repository name starts with a dot, so no live repository has such a path.
const TrashPrefix = ".trash/"

// InTrash reports whether a repository was deleted.
func InTrash(r forge.Repository) bool { return strings.HasPrefix(r.Path, TrashPrefix) }

// CreateRepository stores a new repository and gives it an ID. Unlike
// PutRepository it never updates: a path in use is ErrExists. The ID is
// chosen by the caller when r.ID is set (the storage layer names its
// repository by it).
func (s *Store) CreateRepository(ctx context.Context, r forge.Repository) (forge.Repository, error) {
	if r.Visibility == "" {
		r.Visibility = forge.Private
	}
	if err := r.Validate(); err != nil {
		return r, err
	}
	if strings.HasPrefix(r.Path, TrashPrefix) {
		return r, fmt.Errorf("%w: repository: path %q is reserved", forge.ErrInvalid, r.Path)
	}
	if r.ID == "" {
		r.ID = ids.New("rep")
	}
	now := s.now().UTC()
	r.CreatedAt, r.UpdatedAt = now, now
	if err := s.rows.CreateRepository(s.scope(ctx), repoRow(r, "", now)); err != nil {
		if errors.Is(err, istore.ErrConflict) {
			return r, fmt.Errorf("%w: repository %s", ErrExists, r.Path)
		}
		return r, err
	}
	return r, nil
}

// MoveRepository gives a repository a new home, name and path (and the clone
// address that goes with it). A path in use is ErrExists. The address it had
// keeps answering until another repository takes it.
func (s *Store) MoveRepository(ctx context.Context, id, home, name, path string, clone forge.CloneAddresses) error {
	if err := clone.Validate(); err != nil {
		return err
	}
	err := s.rows.MoveRepository(s.scope(ctx), id, home, name, path, clone.HTTPS, clone.SSH, ms(s.now()), "")
	if errors.Is(err, istore.ErrConflict) {
		return fmt.Errorf("%w: repository %s", ErrExists, path)
	}
	return nf(err, "repository "+id)
}

// TrashRepository moves a repository to the trash.
func (s *Store) TrashRepository(ctx context.Context, id string) error {
	return nf(s.rows.TrashRepositoryPath(s.scope(ctx), id, ms(s.now())), "repository "+id)
}

// RestoreRepository brings a repository back from the trash to the path its
// home and name give, or ErrExists when that path has been taken since.
func (s *Store) RestoreRepository(ctx context.Context, id string) error {
	r, err := s.Repository(ctx, id)
	if err != nil {
		return err
	}
	if !InTrash(r) {
		return fmt.Errorf("%w: repository %s is not in the trash", forge.ErrInvalid, id)
	}
	path := r.Name
	if r.Home != "" {
		path = r.Home + "/" + r.Name
	}
	return s.MoveRepository(ctx, id, r.Home, r.Name, path, r.Clone)
}

// SetVisibility changes who may read a repository.
func (s *Store) SetVisibility(ctx context.Context, id string, v forge.Visibility) error {
	switch v {
	case forge.Private, forge.Internal, forge.Public:
	default:
		return fmt.Errorf("%w: unknown visibility %q", forge.ErrInvalid, v)
	}
	return nf(s.rows.SetRepositoryColumn(s.scope(ctx), id, "visibility", string(v), ms(s.now())), "repository "+id)
}

// SetDefaultBranchOf changes a repository's default branch.
func (s *Store) SetDefaultBranchOf(ctx context.Context, id, branch string) error {
	return nf(s.rows.SetRepositoryColumn(s.scope(ctx), id, "default_branch", branch, ms(s.now())), "repository "+id)
}

// SetArchived archives or unarchives a repository.
func (s *Store) SetArchived(ctx context.Context, id string, on bool) error {
	return nf(s.rows.SetRepositoryColumn(s.scope(ctx), id, "archived", b2i(on), ms(s.now())), "repository "+id)
}

// Trashed lists a connection's deleted repositories.
func (s *Store) Trashed(ctx context.Context, connection string) ([]forge.Repository, error) {
	all, err := s.Repositories(ctx, connection)
	if err != nil {
		return nil, err
	}
	var out []forge.Repository
	for _, r := range all {
		if InTrash(r) {
			out = append(out, r)
		}
	}
	return out, nil
}

// CountRepositories counts a connection's live repositories under a home.
func (s *Store) CountRepositories(ctx context.Context, connection, home string) (int, error) {
	return s.rows.CountRepositories(s.scope(ctx), connection, home)
}

// SetMirror marks a repository as a mirror (it takes no pushes; only its
// mirror sync writes to it) or lifts that.
func (s *Store) SetMirror(ctx context.Context, id string, on bool) error {
	return nf(s.rows.SetRepositoryColumn(s.scope(ctx), id, "mirror", b2i(on), ms(s.now())), "repository "+id)
}
