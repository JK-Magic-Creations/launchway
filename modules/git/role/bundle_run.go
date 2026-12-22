package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// bundleConcurrency is how many repositories are bundled at once. It is small on purpose: a bundle reads a whole repository, and the
// disk has fetches and pushes to serve.
const bundleConcurrency = 2

// bundleKeep is how long a bundle file the newest manifest no longer names is kept: a backup that read the manifest before the
// run that replaced it can still copy what it named.
const bundleKeep = 72 * time.Hour

// MinBundleEvery is the shortest time between two runs.
const MinBundleEvery = time.Minute

// ErrBundleDir is a bundle directory that cannot be used, or an interval that is too short.
var ErrBundleDir = errors.New("role: the bundle directory must be an absolute path, and the interval at least a minute")

// BundleStatus is what the schedule can say of itself, for the health output.
type BundleStatus struct {
	// Running says a run is going on now.
	Running bool
	// Started and Finished are the times of the latest run's start and end; LastSuccess is the end of the latest run that left no
	// repository unbundled (zero when none has).
	Started, Finished, LastSuccess time.Time
	// Repositories is how many the latest run found on the disk, Bundled how many it bundled, Reused how many had not changed and
	// Failed how many it could not bundle (their entries are the ones of an earlier run).
	Repositories, Bundled, Reused, Failed int
	// Err is why the latest run failed, nil when it did not.
	Err error
}

// Bundler copies every repository of a Git disk into a directory as a Git bundle, on a schedule, and writes the manifest that says what
// the directory holds.
type Bundler struct {
	storage *Storage
	dirPath string
	every   time.Duration
	clk     clock.Clock
	log     *slog.Logger

	mu     sync.Mutex
	status BundleStatus
}

// NewBundler makes a Bundler for the storage that writes into dir (made when it is not there) every interval.
func NewBundler(s *Storage, dir string, every time.Duration, clk clock.Clock, log *slog.Logger) (*Bundler, error) {
	if !filepath.IsAbs(dir) || every < MinBundleEvery {
		return nil, ErrBundleDir
	}
	if err := os.MkdirAll(filepath.Join(dir, BundlesDir), bundleDirPerm); err != nil {
		return nil, fmt.Errorf("role: make the bundle directory: %w", err)
	}
	// The mode is set again, past the umask, so the backup job's group can read what is written here.
	for _, d := range []string{dir, filepath.Join(dir, BundlesDir)} {
		if err := chmodDir(d); err != nil {
			return nil, fmt.Errorf("role: the bundle directory: %w", err)
		}
	}
	return &Bundler{storage: s, dirPath: filepath.Clean(dir), every: every, clk: clk, log: log}, nil
}

// chmodDir gives a directory the mode of the bundle directories, so the backup job's group can read it. A mount point this user
// does not own is left as it is: the cluster gives it to the group.
func chmodDir(path string) (err error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	if err = root.Chmod(".", bundleDirPerm); errors.Is(err, fs.ErrPermission) {
		return nil
	}
	return err
}

// Status is the latest the schedule has to say.
func (b *Bundler) Status() BundleStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.status
}

// Run makes one run at once and then one each interval, until ctx ends. A run that outlasts the interval makes the ticks it missed be
// skipped, so there is never more than one run.
func (b *Bundler) Run(ctx context.Context) error {
	b.runLogged(ctx)
	err := wait.Every(ctx, b.every, func(ctx context.Context) { b.runLogged(ctx) })
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	return err
}

func (b *Bundler) runLogged(ctx context.Context) {
	st, err := b.RunOnce(ctx)
	switch {
	case err != nil && ctx.Err() == nil:
		b.log.Error("the Git bundles", "error", err, "repositories", st.Repositories, "failed", st.Failed)
	case err == nil:
		b.log.Info("the Git bundles are written", "repositories", st.Repositories, "bundled", st.Bundled, "reused", st.Reused)
	}
}

// RunOnce makes every repository's bundle that is not up to date and writes the manifest. A repository that cannot be bundled keeps
// its entry from the earlier manifest, marked as carried over, and the error says how many failed; the manifest is written all the same, so
// what could be kept is kept. Two runs at once are refused.
func (b *Bundler) RunOnce(ctx context.Context) (BundleStatus, error) {
	b.mu.Lock()
	if b.status.Running {
		b.mu.Unlock()
		return b.status, errors.New("role: a bundle run is already going on")
	}
	b.status.Running, b.status.Started = true, b.clk.Now()
	b.mu.Unlock()
	st, err := b.run(ctx)
	b.mu.Lock()
	defer b.mu.Unlock()
	st.Running, st.Started, st.Finished = false, b.status.Started, b.clk.Now()
	st.LastSuccess = b.status.LastSuccess
	if err == nil && st.Failed == 0 {
		st.LastSuccess = st.Finished
	}
	st.Err = err
	b.status = st
	return st, err
}

func (b *Bundler) run(ctx context.Context) (st BundleStatus, err error) {
	root, err := os.OpenRoot(b.dirPath)
	if err != nil {
		return st, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	bundles, err := root.OpenRoot(BundlesDir)
	if err != nil {
		return st, err
	}
	defer func() { err = errors.Join(err, bundles.Close()) }()
	// A repository made before this moment is on the disk when the run lists it.
	began := b.clk.Now().UTC()
	prev := b.previous(root)
	repos, err := b.storage.Repositories()
	if err != nil {
		return st, err
	}
	st.Repositories = len(repos)
	results := b.each(ctx, bundles, repos, prev)
	m := Manifest{Written: began}
	errs := settle(&st, &m, repos, results, prev)
	if err = ctx.Err(); err != nil {
		return st, err
	}
	if err = writeManifest(root, m); err != nil {
		return st, err
	}
	errs = append(errs, b.prune(bundles, m, prev))
	return st, errors.Join(errs...)
}

// bundleResult is what one repository came to in a run.
type bundleResult struct {
	e              BundleEntry
	bundled, reuse bool
	err            error
}

// each brings every repository up to date, bundleConcurrency at a time.
func (b *Bundler) each(ctx context.Context, bundles *os.Root, repos [][2]uuid.UUID, prev map[[2]uuid.UUID]BundleEntry) []bundleResult {
	results := make([]bundleResult, len(repos))
	var wg sync.WaitGroup
	tasks := make([]*spawn.Task, len(repos))
	slots := make(chan struct{}, bundleConcurrency)
	for i, id := range repos {
		slots <- struct{}{}
		wg.Add(1)
		tasks[i] = spawn.Go(ctx, "git bundle", func(ctx context.Context) error {
			defer func() { <-slots; wg.Done() }()
			r := &results[i]
			r.e, r.bundled, r.reuse, r.err = b.one(ctx, bundles, id[0], id[1], prev[id])
			if r.err != nil && b.storage.deleted(id[0], id[1]) {
				r.err = ErrNotFound
			}
			return nil
		})
	}
	// The group is what waits for every repository however the run ends: a task's own Wait gives up when ctx does, and nothing may
	// still be writing results or reading the directory after this returns. The tasks then say which of them panicked.
	wg.Wait()
	for i, task := range tasks {
		if err := task.Wait(ctx); err != nil && ctx.Err() == nil {
			results[i].err = err
		}
	}
	return results
}

// settle puts each result in the manifest and counts it, and returns the failures.
func settle(st *BundleStatus, m *Manifest, repos [][2]uuid.UUID, results []bundleResult, prev map[[2]uuid.UUID]BundleEntry) []error {
	var errs []error
	for i, r := range results {
		switch {
		case errors.Is(r.err, ErrNotFound):
			// Deleted while the run was going on: it is no longer a repository of this disk.
			st.Repositories--
		case r.err != nil:
			st.Failed++
			errs = append(errs, fmt.Errorf("repository %s: %w", repos[i][1], r.err))
			if old, ok := prev[repos[i]]; ok {
				old.Failed = true
				m.Entries = append(m.Entries, old)
			} else {
				m.Missed = append(m.Missed, RepositoryID{repos[i][0], repos[i][1]})
			}
		default:
			m.Entries = append(m.Entries, r.e)
			st.Bundled += btoi(r.bundled)
			st.Reused += btoi(r.reuse)
		}
	}
	return errs
}

func btoi(v bool) int {
	if v {
		return 1
	}
	return 0
}

// one brings one repository's entry up to date: the entry of the earlier run when nothing changed and its bundle is still there,
// a new bundle when it did.
func (b *Bundler) one(ctx context.Context, bundles *os.Root, org, repo uuid.UUID, old BundleEntry) (e BundleEntry, bundled, reused bool, err error) {
	snap, err := b.storage.Snapshot(ctx, org, repo)
	if err != nil {
		return e, false, false, err
	}
	if old.Repository == repo && old.Same(snap) && (old.File == "" || holds(bundles, old)) {
		old.Failed = false
		return old, false, true, nil
	}
	e, err = b.storage.Bundle(ctx, org, repo, bundles)
	return e, err == nil, false, err
}

// deleted says a repository whose bundle failed is no longer on the disk: one deleted under a run makes Git fail in whatever way it
// meets the missing directory.
func (s *Storage) deleted(org, repo uuid.UUID) bool {
	there, err := s.Exists(org, repo)
	return err == nil && !there
}

// holds says the bundle of an entry is in the directory at its recorded size.
func holds(bundles *os.Root, e BundleEntry) bool {
	info, err := bundles.Stat(e.File)
	return err == nil && info.Mode().IsRegular() && info.Size() == e.Bytes
}

// previous is the manifest of the earlier run by repository, or none when there is not a good one.
func (b *Bundler) previous(root *os.Root) map[[2]uuid.UUID]BundleEntry {
	out := map[[2]uuid.UUID]BundleEntry{}
	f, err := root.Open(ManifestName)
	if err != nil {
		return out
	}
	m, err := ReadManifest(f)
	if cerr := f.Close(); err != nil || cerr != nil {
		b.log.Warn("the earlier bundle manifest is not read; every repository is bundled again", "error", errors.Join(err, cerr))
		return out
	}
	for _, e := range m.Entries {
		out[[2]uuid.UUID{e.Organization, e.Repository}] = e
	}
	return out
}

func writeManifest(root *os.Root, m Manifest) error {
	tmp := ".manifest-" + uuid.NewString()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, bundleFilePerm)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err = m.Encode(&buf); err == nil {
		_, err = f.Write(buf.Bytes())
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, root.Remove(tmp))
	}
	if err = keepFile(root, tmp, ManifestName); err != nil {
		return errors.Join(err, root.Remove(tmp))
	}
	return nil
}

// prune removes the bundle files that neither this manifest nor the one before it names and that are older than bundleKeep, and the
// half-made files a crash left. The one before is kept because a bundle reused for days is old on the day it is replaced, and a
// backup that read that manifest a moment ago is still copying.
func (b *Bundler) prune(bundles *os.Root, m Manifest, prev map[[2]uuid.UUID]BundleEntry) error {
	named := map[string]bool{}
	for _, e := range prev {
		named[e.File] = true
	}
	for _, e := range m.Entries {
		if e.File != "" {
			named[e.File] = true
		}
	}
	d, err := bundles.Open(".")
	if err != nil {
		return err
	}
	entries, err := d.ReadDir(-1)
	if err = errors.Join(err, d.Close()); err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		info, ierr := e.Info()
		if ierr != nil {
			if !errors.Is(ierr, fs.ErrNotExist) {
				errs = append(errs, ierr)
			}
			continue
		}
		old := b.clk.Since(info.ModTime()) > bundleKeep
		switch {
		case named[e.Name()], !old:
		case strings.HasSuffix(e.Name(), ".bundle"), strings.HasPrefix(e.Name(), ".making-"):
			errs = append(errs, bundles.Remove(e.Name()))
		}
	}
	return errors.Join(errs...)
}
