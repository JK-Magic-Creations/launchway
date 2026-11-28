package runner

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/jk-magic-creations/launchway/internal/executor"
)

// collectGarbage removes workspaces nobody has touched for a day, and lets
// the executor release anything it holds for finished runs.
func (r *Runner) collectGarbage(ctx context.Context) {
	if cl, ok := r.Exec.(executor.Cleaner); ok {
		go r.reap(ctx, cl, r.reapKick, reapEvery)
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		root := filepath.Join(r.DataDir, "workspaces")
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			info, err := e.Info()
			if err == nil && time.Since(info.ModTime()) > 24*time.Hour {
				_ = os.RemoveAll(filepath.Join(root, e.Name()))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// reapEvery is how often the reaper asks the server which runs have ended.
const reapEvery = 30 * time.Second

// reap is the reaper: it has the executor release what it holds for runs
// that ended (a Kubernetes run's pod, which holds namespace quota), every
// interval, at once at the start (a crashed runner's pods are found by the
// next one), and soon after any step reports its result, which may be the
// run's last. The executor decides what to release (see executor.Cleaner).
func (r *Runner) reap(ctx context.Context, cl executor.Cleaner, kick <-chan struct{}, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := cl.Cleanup(ctx, r.Client.RunInfos); err != nil && ctx.Err() == nil {
			r.Log.Warn("cleaning up after finished runs", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-kick:
			// Let the server settle the run's status first.
			select {
			case <-ctx.Done():
				return
			case <-time.After(min(2*time.Second, every)):
			}
		}
	}
}
