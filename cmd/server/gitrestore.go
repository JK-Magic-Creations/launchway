package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// git-restore makes the Git disk of a server from the bundles its schedule wrote (-git-bundle-dir): every repository of the manifest is
// made as the server makes any, from its bundle, and then read back and compared ref by ref with what the manifest says. The disk it
// writes into must hold no repository, or be one that an earlier run of it did not finish. A repository that cannot be restored is
// named at the end, and the others are restored; the same command run again finishes what is left. It runs from the server's own program because only that program runs Git as the server does.
//
//	server git-restore -git-root dir -git-bundle-dir dir [-git-binary path]

// errGitRestoreUsage: the command line of git-restore is not one the server reads.
var errGitRestoreUsage = errors.New("usage: server git-restore -git-root dir -git-bundle-dir dir [-git-binary path]")

type gitRestoreArgs struct{ root, bundles, binary string }

func parseGitRestore(args []string) (gitRestoreArgs, error) {
	fs := flag.NewFlagSet("server git-restore", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var a gitRestoreArgs
	fs.StringVar(&a.root, "git-root", "", "the absolute, empty directory the repositories are made in")
	fs.StringVar(&a.bundles, "git-bundle-dir", "", "the absolute directory that holds the manifest and the bundles")
	fs.StringVar(&a.binary, "git-binary", "/usr/bin/git", "the absolute path of the git program; it must be 2.55.1 or newer")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || !filepath.IsAbs(a.root) || !filepath.IsAbs(a.bundles) {
		return gitRestoreArgs{}, errGitRestoreUsage
	}
	return a, nil
}

// gitRestore restores every repository of the manifest and says how many, and how many came from an earlier run's entry (a repository
// the schedule could not bundle at its last run). It prints counts only.
func gitRestore(ctx context.Context, args []string, out, errOut io.Writer) int {
	a, err := parseGitRestore(args)
	if err != nil {
		return fail(errOut, "server: git-restore", err)
	}
	m, err := readBundleManifest(a.bundles)
	if err != nil {
		return fail(errOut, "server: git-restore", err)
	}
	clk := clock.Real()
	storage, err := role.NewStorage(ctx, a.root, a.binary, gitRunner{clk: clk}, role.WithRetention(clk, role.DefaultRetention))
	if err != nil {
		return fail(errOut, "server: git-restore", err)
	}
	if len(m.Missed) > 0 {
		for _, r := range m.Missed {
			if _, werr := fmt.Fprintf(errOut, "server: git-restore: repository %s of Organization %s has no bundle and is not restored\n", r.Repository, r.Organization); werr != nil {
				return fail(errOut, "server: git-restore", werr)
			}
		}
	}
	restored, err := restoreAll(ctx, storage, m, filepath.Join(a.bundles, role.BundlesDir))
	if err = errors.Join(err, storage.Close()); err != nil {
		return fail(errOut, "server: git-restore", err)
	}
	_, werr := fmt.Fprintf(out, "restored %d repositories (%d refs; %d from an earlier run's entry)\n", restored, refCount(m), m.Carried())
	if werr != nil {
		return fail(errOut, "server: git-restore", werr)
	}
	return 0
}

func readBundleManifest(dir string) (m role.Manifest, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return role.Manifest{}, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	f, err := root.Open(role.ManifestName)
	if err != nil {
		return role.Manifest{}, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return role.ReadManifest(f)
}

func refCount(m role.Manifest) int {
	n := 0
	for _, e := range m.Entries {
		n += len(e.Refs)
	}
	return n
}

// restoreAll makes each repository of the manifest and then checks that the disk holds exactly those. A repository that cannot be
// restored does not stop the others: each failure is in the error returned, and a run made again takes up where this one stopped.
func restoreAll(ctx context.Context, storage *role.Storage, m role.Manifest, dir string) (int, error) {
	restore, err := storage.BeginRestore()
	if err != nil {
		return 0, err
	}
	var failed []error
	for _, e := range m.Entries {
		// A run that was told to stop says so once, not once for each repository that is left.
		if err = ctx.Err(); err != nil {
			return 0, errors.Join(append(failed, err)...)
		}
		path := ""
		if e.File != "" {
			path = filepath.Join(dir, e.File)
		}
		if err = restore.Repository(ctx, e, path); err != nil {
			failed = append(failed, fmt.Errorf("repository %s of Organization %s: %w", e.Repository, e.Organization, err))
		}
	}
	if len(failed) > 0 {
		return 0, fmt.Errorf("%d of %d repositories are not restored; run git-restore again to finish:\n%w", len(failed), len(m.Entries), errors.Join(failed...))
	}
	if err = restore.Finish(len(m.Entries)); err != nil {
		return 0, err
	}
	return len(m.Entries), nil
}
