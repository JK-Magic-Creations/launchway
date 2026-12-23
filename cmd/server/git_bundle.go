package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// The Git repositories are backed up as bundles, and the server that holds the disk writes them: the disk belongs to one process,
// and only that process runs Git on a repository as the server does. A schedule writes them into a directory of their own
// (-git-bundle-dir), with a manifest, and the backup job reads that directory.

// defaultBundleEvery is the time between two runs when -git-bundle-every is not given.
const defaultBundleEvery = 6 * time.Hour

// bundleArgs say where the schedule writes and how often, and hand the probe port its status.
type bundleArgs struct {
	// dir is the absolute directory the schedule writes into; empty leaves the schedule off.
	dir   string
	every time.Duration
	// timeout is the longest one repository may take to bundle; 0 is role.DefaultBundleTimeout.
	timeout time.Duration
	// link is made by serve, so the probe port, made before the transport, can be told of the schedule.
	link *bundleLink
}

func (b *bundleArgs) register(fs *flag.FlagSet) {
	fs.StringVar(&b.dir, "git-bundle-dir", "", "the absolute directory the Git repositories are copied into as verified bundles with a manifest, for backups; empty leaves it off")
	fs.DurationVar(&b.every, "git-bundle-every", defaultBundleEvery, "the time between two runs of the bundle schedule (at least a minute); used with -git-bundle-dir")
	fs.DurationVar(&b.timeout, "git-bundle-timeout", role.DefaultBundleTimeout, "the longest one repository may take to be bundled and checked (from a minute to 24h); one that takes longer keeps its earlier bundle and is counted as failed")
}

// validate refuses a schedule with no transport, a relative directory or too short an interval.
func (b bundleArgs) validate(listen string) error {
	if b.dir == "" {
		return nil
	}
	if listen == "" {
		return errors.New("server: -git-bundle-dir needs -git-listen, the transport whose repositories it copies")
	}
	if !filepath.IsAbs(b.dir) || b.every < role.MinBundleEvery {
		return fmt.Errorf("server: -git-bundle-dir is an absolute path and -git-bundle-every at least %s", role.MinBundleEvery)
	}
	if b.timeout != 0 && (b.timeout < time.Minute || b.timeout > role.MaxBundleTimeout) {
		return fmt.Errorf("server: -git-bundle-timeout is from a minute to %s, not %s", role.MaxBundleTimeout, b.timeout)
	}
	return nil
}

// bundleLink hands the probe port the status of the schedule, which starts after the probe port is made.
type bundleLink struct{ bundler atomic.Pointer[role.Bundler] }

// status is the schedule's status, and false when there is no schedule.
func (l *bundleLink) status() (role.BundleStatus, bool) {
	if l == nil {
		return role.BundleStatus{}, false
	}
	b := l.bundler.Load()
	if b == nil {
		return role.BundleStatus{}, false
	}
	return b.Status(), true
}

// newLink is the link the probe port reads the schedule's status through; none when the schedule is off.
func (b bundleArgs) newLink(listen string) *bundleLink {
	if listen == "" || b.dir == "" {
		return nil
	}
	return &bundleLink{}
}

// start makes the schedule and runs it once the storage is verified, and never on a storage that failed its check: a run over a
// disk that is not the one the database knows would write a manifest that lacks the repositories and, in time, remove their bundles.
// The task returned ends with life, which the transport ends when it stops.
func (b bundleArgs) start(life context.Context, log *slog.Logger, clk clock.Clock, storage *role.Storage, gate *verifyGate) (*spawn.Task, error) {
	var made *role.Bundler
	if b.dir != "" {
		var err error
		if made, err = role.NewBundler(storage, b.dir, b.every, clk, log); err != nil {
			return nil, fmt.Errorf("the Git bundles: %w", err)
		}
		if b.link != nil {
			b.link.bundler.Store(made)
		}
	}
	return spawn.Go(life, "git bundles", func(ctx context.Context) error {
		if made == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			// Stopped before the check ended: no run was started, so there is no failed run to report.
			return nil
		case <-gate.settled:
		}
		if !gate.isOpen() {
			log.LogAttrs(ctx, slog.LevelWarn, "no Git bundles are written, because the storage failed its check: a backup calls its set incomplete once the last manifest is too old")
			return nil
		}
		log.LogAttrs(ctx, slog.LevelInfo, "the Git bundles are scheduled", slog.String("directory", b.dir), slog.Duration("every", b.every))
		return made.Run(ctx)
	}), nil
}
