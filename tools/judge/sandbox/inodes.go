package sandbox

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"syscall"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// InodePeriod is how often the inodes a sandbox uses are read.
const InodePeriod = 250 * time.Millisecond

// ErrNoInodes is a file system a sandbox writes that has fewer free inodes than the sandbox may use, or whose free
// inodes cannot be read.
var ErrNoInodes = errors.New("the file system a sandbox writes has fewer free inodes than its limit, or they cannot be read")

// freeInodes reads the free inodes of the file system of dir. A file system that counts none (a tmpfs mounted with
// nr_inodes=0, or one that makes inodes as it needs them) has no limit of them to run out of: it reads as the most
// there can be, so no use of it is past a limit.
func freeInodes(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	if st.Files == 0 {
		return math.MaxUint64, nil
	}
	return st.Ffree, nil
}

// inodeWatch reads, every InodePeriod, the free inodes of the file systems a sandbox writes, and ends the sandbox once
// what is used of any of them since it started is past its limit. The count is the whole file system's, so no file is
// out of it, however it was made or hidden; a reading that fails counts as past the limit. A tmpfs's inodes are shared
// by everything on it: the judge runs one gate at a time, and the database server beside it does what the gate's
// tests ask, so what both use counts against the gate.
type inodeWatch struct {
	dirs  []string
	limit uint64
	read  func(string) (uint64, error)
	start []uint64

	mu   sync.Mutex
	over bool
	err  error // of the call of over
}

// newInodeWatch reads the free inodes at the start, and refuses a file system with fewer free than the limit.
func newInodeWatch(dirs []string, limit uint64, read func(string) (uint64, error)) (*inodeWatch, error) {
	w := &inodeWatch{dirs: dirs, limit: limit, read: read}
	for _, d := range dirs {
		n, err := read(d)
		if err != nil {
			return nil, errors.Join(ErrNoInodes, err)
		}
		if n < w.limit {
			return nil, fmt.Errorf("%w: %s has %d free, the limit is %d", ErrNoInodes, d, n, w.limit)
		}
		w.start = append(w.start, n)
	}
	return w, nil
}

func (w *inodeWatch) broke() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.over
}

func (w *inodeWatch) run(ctx context.Context, p wait.Pacer, over func() error) error {
	err := wait.EveryOn(ctx, p, InodePeriod, func(context.Context) { w.check(over) })
	if errors.Is(err, context.Canceled) {
		err = nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return errors.Join(err, w.err)
}

// watchInodes starts the watch of the inodes of a sandbox when its limits have one and it writes somewhere, calling
// over when it is past them; stop ends the watch and returns its error.
func watchInodes(ctx context.Context, spec Spec, over func() error) (w *inodeWatch, stop func() error, err error) {
	dirs := writable(spec)
	if spec.Limits.Inodes == 0 || len(dirs) == 0 {
		return nil, func() error { return nil }, nil
	}
	if w, err = newInodeWatch(dirs, spec.Limits.Inodes, freeInodes); err != nil {
		return nil, nil, err
	}
	watching, stopWatching := context.WithCancel(ctx)
	watch := spawn.Go(watching, "watch the inodes of a sandbox", func(ctx context.Context) error {
		return w.run(ctx, wait.Real(), over)
	})
	return w, func() error {
		stopWatching()
		if err := watch.Wait(ctx); err != nil && ctx.Err() == nil {
			return err
		}
		return nil
	}, nil
}

// check reads once, and calls over the first time a file system is past the limit or cannot be read.
func (w *inodeWatch) check(over func() error) {
	past := false
	for i, d := range w.dirs {
		n, err := w.read(d)
		if err != nil || n < w.start[i] && w.start[i]-n > w.limit {
			past = true
		}
	}
	if !past {
		return
	}
	w.mu.Lock()
	first := !w.over
	w.over = true
	w.mu.Unlock()
	if first {
		if err := over(); err != nil {
			w.mu.Lock()
			w.err = err
			w.mu.Unlock()
		}
	}
}
