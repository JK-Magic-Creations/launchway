package git

import (
	"context"
	"errors"
	"io"
	"strings"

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

// ErrImportUnproved means a proof that is empty, was made for another repository, or does not say every ref was compared.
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

// ImportReport is what the disk reports of an import: Refs refs on disk, Compared of them equal to the refs given, and the repository
// passed Git's full check (the disk fails the import otherwise, so a report that comes back is clean). It is a report, not a proof:
// only ImportToDisk turns one into an ImportProof, bound to the repository it was written to.
type ImportReport struct {
	Refs, Compared int
	PackBytes      int64
	Resumed        bool
}

// ImportProof is the proof an import was made and proved, made only by ImportToDisk from the disk's report. It carries the
// Organization and the repository it was proved for and whether every ref was compared, and has no field a caller can fill in, so
// an empty one or one made for another repository is refused by RecordImport.
type ImportProof struct {
	org, repo uuid.UUID
	report    ImportReport
	proved    bool
	// head is the branch HEAD was set to, which RecordImport makes the repository's default branch.
	head string
}

// Importer is a Disk that can write a whole repository. The disk of the server is one; the module does not require it.
type Importer interface {
	Import(ctx context.Context, org, repo uuid.UUID, in ImportRequest) (ImportReport, error)
}

// Import is Importer.Import on the disk the link was given, when that disk imports.
func (l *DiskLink) Import(ctx context.Context, org, repo uuid.UUID, in ImportRequest) (ImportReport, error) {
	d, err := l.get()
	if err != nil {
		return ImportReport{}, err
	}
	imp, ok := d.(Importer)
	if !ok {
		return ImportReport{}, ErrImportUnsupported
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
	rep, err := imp.Import(ctx, t.Organization, t.Repository, in)
	if err != nil {
		return ImportProof{}, err
	}
	return ImportProof{org: t.Organization, repo: t.Repository, report: rep, proved: rep.Refs == rep.Compared, head: strings.TrimPrefix(in.Head, "refs/heads/")}, nil
}

// RecordImport records that a repository was imported and proved. It refuses a proof that does not say every ref was compared.
func (*Hosting) RecordImport(ctx context.Context, u *work.Unit, repo uuid.UUID, p ImportProof) error {
	if !p.proved || p.org != u.Organization() || p.repo != repo || p.repo == uuid.Nil {
		return ErrImportUnproved
	}
	q := gitdb.New(u.Tx())
	row, err := q.LockLive(ctx, gitdb.LockLiveParams{OrgID: u.Organization(), ID: repo})
	if err != nil {
		if tenancy.IsNoRows(err) {
			return ErrNotFound
		}
		return err
	}
	// The default branch of the record follows the branch HEAD was set to on disk, so the two never differ after an import.
	if p.head != "" && p.head != row.DefaultBranch {
		if _, err = q.UpdateRepository(ctx, gitdb.UpdateRepositoryParams{
			OrgID: u.Organization(), ID: repo, Name: row.Name, NameKey: row.NameKey, Visibility: row.Visibility, DefaultBranch: p.head,
			IsArchived: row.IsArchived, Version: row.Version,
		}); err != nil {
			return err
		}
		if err = u.Record(ctx, entry.Entry{Kind: KindDefaultBranchChanged, Target: target(repo), Facts: map[string]any{"from": row.DefaultBranch, "to": p.head}}); err != nil {
			return err
		}
	}
	return u.Record(ctx, entry.Entry{Kind: KindImported, Target: target(repo), Facts: map[string]any{
		"refs": int64(p.report.Refs), "compared": int64(p.report.Compared), "pack_bytes": p.report.PackBytes, "resumed": p.report.Resumed,
	}})
}
