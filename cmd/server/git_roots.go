package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// The Git root's identity. The root belongs to one holder (-git-holder, "platform" unless a server says otherwise), and the
// database holds one record for it (kernel.storage_roots, kind "git"): at start the root's marker must be that record's id, so an
// empty volume, a root of another server or a root restored from an old copy is refused instead of passing for "no repositories".
// A holder has one root: a second server of the same holder with a root of its own is refused at its start.
const (
	gitRootKind      = "git"
	defaultGitHolder = "platform"
)

// errGitHolder: the holder is a name the table accepts.
var errGitHolder = errors.New("server: -git-holder is 1 to 100 characters")

func (g gitArgs) holderOrDefault() string {
	if g.holder == "" {
		return defaultGitHolder
	}
	return g.holder
}

func (g gitArgs) checkHolder() error {
	if n := len(g.holderOrDefault()); n > 100 {
		return errGitHolder
	}
	return nil
}

// verifyGitRoot is the start check: the claim on the first start of a holder, and the refusal of a root that is not the recorded one.
func verifyGitRoot(ctx context.Context, pool *data.Pool, root data.StorageRoot, holder string, clk clock.Clock, presence data.StoragePresence) error {
	return data.VerifyStorageRoot(ctx, pool, root, gitRootKind, holder, clk.Now(), presence)
}

// markedDisk is the disk of the Git module that says to the database, once a repository has been put on it, that the root is in
// use: from then on an empty root is a fault. The mark follows the repository, so a crash between the two leaves the root marked
// unused, which only loosens the check until the next repository.
type markedDisk struct {
	gitmodule.Disk
	pool   *data.Pool
	holder string
	marked atomic.Bool
}

func (d *markedDisk) Ensure(ctx context.Context, org, repo uuid.UUID, defaultBranch string) error {
	if err := d.Disk.Ensure(ctx, org, repo, defaultBranch); err != nil {
		return err
	}
	if d.marked.Load() {
		return nil
	}
	if err := data.MarkStorageRootInUse(ctx, d.pool, gitRootKind, d.holder); err != nil {
		return fmt.Errorf("record that the Git root is in use: %w", err)
	}
	d.marked.Store(true)
	return nil
}

// Import is the import of a repository (the module's Importer) on the disk under the mark: what it writes is data on the root, so the
// root is marked in use once it has written it.
func (d *markedDisk) Import(ctx context.Context, org, repo uuid.UUID, in gitmodule.ImportRequest) (gitmodule.ImportReport, error) {
	imp, ok := d.Disk.(gitmodule.Importer)
	if !ok {
		return gitmodule.ImportReport{}, gitmodule.ErrImportUnsupported
	}
	proof, err := imp.Import(ctx, org, repo, in)
	if err != nil {
		return proof, err
	}
	if !d.marked.Load() {
		if err = data.MarkStorageRootInUse(ctx, d.pool, gitRootKind, d.holder); err != nil {
			return proof, fmt.Errorf("record that the Git root is in use: %w", err)
		}
		d.marked.Store(true)
	}
	return proof, nil
}

// importingDisk is the storage as the module's disk with its import: the module and the role share no types, so the server turns the
// module's request into the role's and the role's report into the module's.
type importingDisk struct{ *role.Storage }

func (d importingDisk) Import(ctx context.Context, org, repo uuid.UUID, in gitmodule.ImportRequest) (gitmodule.ImportReport, error) {
	refs := make([]role.ImportRef, len(in.Refs))
	for i, r := range in.Refs {
		refs[i] = role.ImportRef{Name: r.Name, ID: r.ID}
	}
	rep, err := d.Storage.Import(ctx, org, repo, role.ImportInput{Refs: refs, Head: in.Head, Pack: in.Pack, MaxPack: in.MaxPack})
	return gitmodule.ImportReport{Refs: rep.Refs, Compared: rep.Compared, PackBytes: rep.PackBytes, Resumed: rep.Resumed}, err
}

// gitRootRecord is what the module asks on a server with no Git transport: whether any server keeps repositories on a root. The modules are made
// before the database is opened, so serve gives it the pool later.
type gitRootRecord struct{ pool atomic.Pointer[data.Pool] }

func (r *gitRootRecord) inUse(ctx context.Context) (bool, error) {
	pool := r.pool.Load()
	if pool == nil {
		return false, errors.New("server: the record of the Git roots was asked before the database was opened")
	}
	return data.StorageRootInUse(ctx, pool, gitRootKind)
}

// errAdoptUsage: the command line of storage-adopt.
var errAdoptUsage = errors.New("usage: server storage-adopt -owner-database-url-file file -owner-login name -git-root dir [-git-binary path] [-git-holder name] " +
	"(-trust-root | -trust-database) [-root-is-empty] [-i-have-verified reason]")

// adoptFlags are the flags of storage-adopt.
type adoptFlags struct {
	urlFile, owner, root, binary, holder, verified string
	trustRoot, trustDatabase, empty                bool
}

// parseAdopt reads the command line of storage-adopt: exactly one direction, and the names it needs.
func parseAdopt(args []string) (adoptFlags, error) {
	var f adoptFlags
	fs := flag.NewFlagSet("storage-adopt", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&f.urlFile, "owner-database-url-file", "", "a file that holds the database address as the owner login")
	fs.StringVar(&f.owner, "owner-login", "", "the owner login, which owns the kernel's schema")
	fs.StringVar(&f.root, "git-root", "", "the absolute directory of the Git repositories")
	fs.StringVar(&f.binary, "git-binary", "/usr/bin/git", "the absolute path of the git program")
	fs.StringVar(&f.holder, "git-holder", defaultGitHolder, "the holder of the root")
	fs.StringVar(&f.verified, "i-have-verified", "", "why the adopt is right when the root and the database both hold data that disagree")
	fs.BoolVar(&f.trustRoot, "trust-root", false, "write the root's id into the database")
	fs.BoolVar(&f.trustDatabase, "trust-database", false, "write the database's id into the root's marker")
	fs.BoolVar(&f.empty, "root-is-empty", false, "the root holds nothing on purpose")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || f.urlFile == "" || f.owner == "" || f.root == "" || f.trustRoot == f.trustDatabase || strings.TrimSpace(f.holder) == "" {
		return f, errAdoptUsage
	}
	return f, nil
}

// storageAdopt is the host's command that makes the database and a Git root agree after a restore or a swap: -trust-root writes the
// root's id into the database, -trust-database writes the database's id into the root's marker; never guessed, never both. It runs
// as the owner login (data.OpenOwner: the database refuses a change of a root's id from any other login), and it holds the root's lock, so no server runs on the root while it does. When both sides hold data that disagree, it refuses unless -i-have-verified gives a
// reason. -root-is-empty says the operator checked that the root holds nothing on purpose. The ids before and after are printed.
func storageAdopt(ctx context.Context, args []string, out, errOut io.Writer, w wiring) int {
	f, err := parseAdopt(args)
	if err != nil {
		return fail(errOut, "server: storage-adopt", err)
	}
	dir := data.TrustStorageRoot
	if f.trustDatabase {
		dir = data.TrustStorageDatabase
	}
	clk := w.clock
	if clk == nil {
		clk = clock.Real()
	}
	url, err := readSecret(f.urlFile)
	if err != nil {
		return fail(errOut, "server: storage-adopt", err)
	}
	pool, err := data.OpenOwner(ctx, data.Config{URL: string(url), Name: "launchway-storage-adopt"}, f.owner)
	clear(url)
	if err != nil {
		return fail(errOut, "server: storage-adopt", fmt.Errorf("open the database: %w", err))
	}
	defer pool.Close()
	storage, err := role.NewStorage(ctx, f.root, f.binary, w.gitRunner)
	if err != nil {
		return fail(errOut, "server: storage-adopt", err)
	}
	defer func() {
		if cerr := storage.Close(); cerr != nil {
			slog.New(slog.NewTextHandler(errOut, nil)).Error("server: storage-adopt: close the root", slog.Any("error", cerr))
		}
	}()
	if err = storage.CheckRestored(); err != nil {
		return fail(errOut, "server: storage-adopt", err)
	}
	done, err := data.AdoptStorageRoot(ctx, pool, storage, gitRootKind, f.holder, dir, f.verified, f.empty, clk.Now())
	if err != nil {
		return fail(errOut, "server: storage-adopt", err)
	}
	if _, err = fmt.Fprintf(out, "adopted %s of %s\ndatabase: %s -> %s\nroot: %s -> %s\nin use: %t\nreason: %s\n", done.Kind, done.Holder,
		done.DatabaseBefore, done.DatabaseAfter, done.RootBefore, done.RootAfter, done.InUseAfter, f.verified); err != nil {
		return 1
	}
	return 0
}
