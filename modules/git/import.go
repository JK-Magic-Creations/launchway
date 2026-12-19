package git

import (
	"context"
	"errors"
	"io"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// An import brings a whole repository, its refs and a pack of its objects, onto the platform's disk from outside (the move from the
// old system, a mirror taken once). It is three steps, because a pack can be gigabytes and a unit of work is short: ImportTarget says,
// in a unit, which repository is to receive it and that it may; ImportToDisk writes it, with no transaction open; RecordImport
// records, in a second unit, what the import proved. A caller that stops after step two has a repository with refs and no entry, and
// runs step one and two again: the second run finds the same refs and only proves them.

// ErrImportUnsupported means the disk does not import.
var ErrImportUnsupported = errors.New("git: this disk does not import repositories")

// ErrImportUnproved means a report that does not say every ref was compared and the repository passed Git's check.
var ErrImportUnproved = errors.New("git: the import did not prove the repository")

// ImportedRef is one ref of an imported repository.
type ImportedRef struct{ Name, ID string }

// ImportRequest is a repository to bring in; the fields mean what they mean to the disk.
type ImportRequest struct {
	Refs    []ImportedRef
	Head    string
	Pack    io.Reader
	MaxPack int64
}

// ImportProof is what the disk proved: Refs refs on disk, Compared of them equal to the refs given, and the repository passed Git's
// full check (the disk fails the import otherwise, so a report that comes back is clean).
type ImportProof struct {
	Refs, Compared int
	PackBytes      int64
	Resumed        bool
}

// Importer is a Disk that can write a whole repository. The disk of the server is one; the module does not require it.
type Importer interface {
	Import(ctx context.Context, org, repo uuid.UUID, in ImportRequest) (ImportProof, error)
}

// Import is Importer.Import on the disk the link was given, when that disk imports.
func (l *DiskLink) Import(ctx context.Context, org, repo uuid.UUID, in ImportRequest) (ImportProof, error) {
	d, err := l.get()
	if err != nil {
		return ImportProof{}, err
	}
	imp, ok := d.(Importer)
	if !ok {
		return ImportProof{}, ErrImportUnsupported
	}
	return imp.Import(ctx, org, repo, in)
}

// ImportTarget is the repository an import is for.
type ImportTarget struct {
	Organization, Repository uuid.UUID
	DefaultBranch            string
}

// ImportTarget names the repository an import may write: a live repository of the unit's Organization, on a module that keeps a disk.
// Only the platform's own Git server holds repositories today (a server the customer runs holds none until it is ready, and it is
// made ready by a later piece), so every repository found is on this disk; when a customer's server can hold one, this is where an
// import onto it is refused.
func (h *Hosting) ImportTarget(ctx context.Context, u *work.Unit, repo uuid.UUID) (ImportTarget, error) {
	q := gitdb.New(u.Tx())
	row, err := q.LockLive(ctx, gitdb.LockLiveParams{OrgID: u.Organization(), ID: repo})
	if tenancy.IsNoRows(err) {
		return ImportTarget{}, ErrNotFound
	}
	if err != nil {
		return ImportTarget{}, err
	}
	if h.disk == nil {
		return ImportTarget{}, h.noDisk()
	}
	return ImportTarget{Organization: u.Organization(), Repository: repo, DefaultBranch: row.DefaultBranch}, nil
}

// ImportToDisk writes the repository on disk. It is called with no unit open: it can take as long as the pack is long.
func (h *Hosting) ImportToDisk(ctx context.Context, t ImportTarget, in ImportRequest) (ImportProof, error) {
	imp, ok := h.disk.(Importer)
	if !ok {
		return ImportProof{}, ErrImportUnsupported
	}
	return imp.Import(ctx, t.Organization, t.Repository, in)
}

// RecordImport records that a repository was imported and proved. It refuses a proof that does not say every ref was compared.
func (h *Hosting) RecordImport(ctx context.Context, u *work.Unit, repo uuid.UUID, p ImportProof) error {
	if p.Refs != p.Compared {
		return ErrImportUnproved
	}
	if _, err := gitdb.New(u.Tx()).LockLive(ctx, gitdb.LockLiveParams{OrgID: u.Organization(), ID: repo}); err != nil {
		if tenancy.IsNoRows(err) {
			return ErrNotFound
		}
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindImported, Target: target(repo), Facts: map[string]any{
		"refs": int64(p.Refs), "compared": int64(p.Compared), "pack_bytes": p.PackBytes, "resumed": p.Resumed,
	}})
}
