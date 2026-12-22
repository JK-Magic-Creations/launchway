package main

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// The search for repositories on the disk that no record names. It runs once at each start of the Git role, after the storage is verified
// and beside the traffic. It is the other way round from the presence check, which looks on the disk for what the records name. It reports
// what it finds and removes nothing, ever: a directory with no record may be what an earlier build left behind when an Organization was
// deleted or a repository purged on a server without the disk, or a repository whose record a restored database lost, and which it is is
// the operator's to say. (gitReconcileDisk reports the same for one live Organization when an operator asks.)

// leftoverNamed is how many of the directories the log names; the count is complete.
const leftoverNamed = 20

// leftoverSettle is how long what was found is left alone before it is looked at once more. While the Git role was away an ordinary server may
// have purged a repository: its record is gone, and the job that removes its directory runs only now that the role is back.
const leftoverSettle = time.Minute

// diskListing is the part of the storage the search reads.
type diskListing interface {
	Repositories() ([][2]uuid.UUID, error)
	Exists(org, repo uuid.UUID) (bool, error)
}

// leftovers lists the repositories on the disk, then asks the records about each Organization's: the disk is read first, so a repository
// made meanwhile is not taken for one with no record, which it had before its directory. What is found is looked at once more after a
// while, so one that was purged, and whose removal waited for the Git role or was under way, is not told.
func (c *gitCensus) leftovers(ctx context.Context, disk diskListing) error {
	listed, err := disk.Repositories()
	if err != nil {
		return err
	}
	var found [][2]uuid.UUID
	for from := 0; from < len(listed); {
		to := from
		for to < len(listed) && listed[to][0] == listed[from][0] {
			to++
		}
		unnamed, oerr := c.unnamed(ctx, listed[from:to])
		if oerr != nil {
			return oerr
		}
		found, from = append(found, unnamed...), to
	}
	if found, err = c.stillThere(ctx, disk, found); err != nil {
		return err
	}
	count := len(found)
	var named []string
	for _, f := range found[:min(count, leftoverNamed)] {
		named = append(named, f[0].String()+"/"+f[1].String())
	}
	if count == 0 {
		c.log.LogAttrs(ctx, slog.LevelInfo, "every repository on the Git disk has a record", slog.Int("repositories", len(listed)))
		return nil
	}
	c.log.LogAttrs(ctx, slog.LevelWarn, "repositories are on the Git disk that no record names: nothing serves them and nothing removes them by itself. "+
		"A repository that was purged while the Git role was away may still be waiting for the Git role to remove it: that ends by itself, so look at the job queue first. "+
		"Otherwise they may be left over from a deleted Organization or an earlier purge, or belong to records a restored database lost. Look at each, and move it away or restore it by hand",
		slog.Int("count", count), slog.Int("repositories", len(listed)), slog.Any("first", named))
	return nil
}

// stillThere looks once more at what was found, on the next beat of a period of leftoverSettle, and keeps what is still on the disk. The beats
// end with that look: it asks what became of the first and tries nothing again.
func (c *gitCensus) stillThere(ctx context.Context, disk diskListing, found [][2]uuid.UUID) ([][2]uuid.UUID, error) {
	if len(found) == 0 {
		return nil, nil
	}
	pacer := c.pacer
	if pacer == nil {
		pacer = wait.Real()
	}
	beats, enough := context.WithCancel(ctx)
	defer enough()
	looked := false
	err := wait.EveryOn(beats, pacer, leftoverSettle, func(context.Context) {
		found = slices.DeleteFunc(found, func(f [2]uuid.UUID) bool {
			there, eerr := disk.Exists(f[0], f[1])
			return eerr == nil && !there
		})
		looked = true
		enough()
	})
	if !looked {
		return nil, err
	}
	return found, nil
}

// unnamed is those of one Organization's directories that no record of a repository names. An Organization that is being deleted has none:
// its deletion removes them. One that is deleted, or that the database does not know, has no records, so all of its directories are.
func (c *gitCensus) unnamed(ctx context.Context, dirs [][2]uuid.UUID) ([][2]uuid.UUID, error) {
	org, err := c.cell.GetByID(ctx, dirs[0][0])
	switch {
	case errors.Is(err, tenancy.ErrNotFound):
		return dirs, nil
	case errors.Is(err, tenancy.ErrNotHere):
		return nil, nil // an Organization of another cell: its own cell answers for it
	case err != nil:
		return nil, err
	case org.State() == tenancy.Deleted:
		return dirs, nil
	case org.State() == tenancy.Deleting:
		return nil, nil
	}
	records := make(map[uuid.UUID]bool, len(dirs))
	size := c.repoPage
	if size == 0 {
		size = censusRepoPage
	}
	for after := uuid.Nil; ; {
		var ids []uuid.UUID
		err = admin.Operate(ctx, admin.OrgScope(org), tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
			ids, err = gitmodule.AllPlatformRepositories(ctx, tx, org.ID(), after, size)
			return err
		})
		if errors.Is(err, tenancy.ErrGone) {
			return nil, nil // its deletion began meanwhile
		}
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			records[id] = true
		}
		if len(ids) < int(size) {
			break
		}
		after = ids[len(ids)-1]
	}
	var out [][2]uuid.UUID
	for _, d := range dirs {
		if !records[d[1]] {
			out = append(out, d)
		}
	}
	return out, nil
}
