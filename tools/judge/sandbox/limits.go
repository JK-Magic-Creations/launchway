package sandbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// Limits bound what one sandbox may use. A command that goes past one is ended at once, every process of it, and
// its Result names the limit (Breach): the caller counts that as a failure, whatever the command's exit status.
type Limits struct {
	// Memory is the most memory, in bytes, every process of the sandbox together may use, the page cache it causes
	// included and no swap.
	Memory int64
	// Processes is the most tasks (processes and threads) the sandbox may have at once.
	Processes int
	// Disk is the most bytes the command may write under its writable mounts and the upper directories of its
	// overlays, measured every DiskPeriod.
	Disk int64
}

// The limits a sandbox can break, as Result.Breach names them.
const (
	BreachMemory    = "memory"
	BreachProcesses = "processes"
	BreachDisk      = "disk"
)

// DiskPeriod is how often the disk a sandbox wrote is measured.
const DiskPeriod = time.Second

// ErrNoLimits is a Spec without all three limits: every sandbox has them.
var ErrNoLimits = errors.New("a sandbox needs a memory, a process and a disk limit")

// ErrNoCgroup is a machine where the judge cannot hold a sandbox to its limits.
var ErrNoCgroup = errors.New("the judge needs a cgroup v2 directory it may manage, with the memory and pids controllers, " +
	"to hold each sandbox to its limits: give it with -cgroup DIR, or run the judge as the only process of a delegated " +
	"cgroup (systemd-run --user --scope -p Delegate=yes) with -cgroup self")

// ErrCgroupBusy is a cgroup the judge was to manage that still holds other processes than the judge.
var ErrCgroupBusy = errors.New("the judge's cgroup holds other processes: run the judge as the only process of a delegated cgroup")

// Limiter holds each sandbox to its Limits.
type Limiter interface {
	// Hold makes the place of one sandbox: a cgroup with the limits set.
	Hold(l Limits) (Held, error)
}

// Held is the place of one sandbox.
type Held interface {
	// Cgroup is the directory the command starts in.
	Cgroup() string
	// Kill ends every process of the place at once.
	Kill() error
	// Breach names the limit of memory or processes the command went past, or is "".
	Breach() (string, error)
	// Release ends every process of the place, waits until none is left, and removes it.
	Release(ctx context.Context) error
}

// Cgroups is a Limiter on cgroup v2: each sandbox gets a cgroup of its own under Parent, which has the memory and
// pids controllers enabled for its children.
type Cgroups struct {
	Parent string
}

// cgroupRoot is where cgroup v2 is mounted.
const cgroupRoot = "/sys/fs/cgroup"

// Delegated opens dir as the parent of the sandboxes' cgroups. With "self" it is the judge's own cgroup (read from
// /proc/self/cgroup): the judge moves itself into a child of it named judge, which must leave it empty of processes,
// and then enables the controllers its children need.
func Delegated(dir string) (Cgroups, error) {
	if dir == "" {
		return Cgroups{}, ErrNoCgroup
	}
	if dir == "self" {
		own, err := os.ReadFile("/proc/self/cgroup")
		if err != nil {
			return Cgroups{}, errors.Join(ErrNoCgroup, err)
		}
		path, ok := strings.CutPrefix(strings.TrimSpace(string(own)), "0::")
		if !ok || strings.Contains(path, "\n") {
			return Cgroups{}, fmt.Errorf("%w: the judge is not in a cgroup v2 hierarchy alone: %q", ErrNoCgroup, own)
		}
		dir = filepath.Join(cgroupRoot, path)
		if err := moveSelf(dir); err != nil {
			return Cgroups{}, err
		}
	}
	return enable(dir)
}

// mkdirIn makes the directory name in dir, open to the judge's user only.
func mkdirIn(dir, name string) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return root.Mkdir(name, 0o700)
}

// moveSelf moves the judge into dir/judge.
func moveSelf(dir string) error {
	leaf := filepath.Join(dir, "judge")
	if err := mkdirIn(dir, "judge"); err != nil && !errors.Is(err, fs.ErrExist) {
		return errors.Join(ErrNoCgroup, err)
	}
	if err := writeIn(leaf, "cgroup.procs", "0"); err != nil {
		return errors.Join(ErrNoCgroup, err)
	}
	return nil
}

// enable makes sure the children of dir get the memory and pids controllers.
func enable(dir string) (Cgroups, error) {
	have, err := readIn(dir, "cgroup.controllers")
	if err != nil {
		return Cgroups{}, errors.Join(ErrNoCgroup, err)
	}
	for _, c := range []string{"memory", "pids"} {
		if !slices.Contains(strings.Fields(have), c) {
			return Cgroups{}, fmt.Errorf("%w: %s lacks the %s controller", ErrNoCgroup, dir, c)
		}
	}
	on, err := readIn(dir, "cgroup.subtree_control")
	if err != nil {
		return Cgroups{}, errors.Join(ErrNoCgroup, err)
	}
	if slices.Contains(strings.Fields(on), "memory") && slices.Contains(strings.Fields(on), "pids") {
		return Cgroups{Parent: dir}, nil
	}
	if err := writeIn(dir, "cgroup.subtree_control", "+memory +pids"); err != nil {
		if errors.Is(err, syscall.EBUSY) {
			return Cgroups{}, fmt.Errorf("%w: %s", ErrCgroupBusy, dir)
		}
		return Cgroups{}, errors.Join(ErrNoCgroup, err)
	}
	return Cgroups{Parent: dir}, nil
}

func readIn(dir, name string) (string, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	b, err := r.ReadFile(name)
	return string(b), errors.Join(err, r.Close())
}

// writeIn writes one value to a control file of a cgroup.
func writeIn(dir, name, value string) error {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	f, err := r.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return errors.Join(err, r.Close())
	}
	_, err = f.WriteString(value)
	return errors.Join(err, f.Close(), r.Close())
}

// Hold makes a cgroup for one sandbox with the limits: memory.max (and no swap where the swap controller is there),
// pids.max, and memory.oom.group, so that a breach of memory kills every process of the sandbox together.
func (c Cgroups) Hold(l Limits) (Held, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	name := "sandbox-" + hex.EncodeToString(b)
	if err := mkdirIn(c.Parent, name); err != nil {
		return nil, errors.Join(ErrNoCgroup, err)
	}
	dir := filepath.Join(c.Parent, name)
	g := &cgroup{dir: dir}
	settings := [][2]string{{"memory.max", strconv.FormatInt(l.Memory, 10)}, {"pids.max", strconv.Itoa(l.Processes)}, {"memory.oom.group", "1"}}
	if _, err := os.Stat(filepath.Join(dir, "memory.swap.max")); err == nil {
		settings = append(settings, [2]string{"memory.swap.max", "0"})
	}
	for _, s := range settings {
		if err := writeIn(dir, s[0], s[1]); err != nil {
			return nil, errors.Join(ErrNoCgroup, err, os.Remove(dir))
		}
	}
	return g, nil
}

type cgroup struct{ dir string }

func (g *cgroup) Cgroup() string { return g.dir }

func (g *cgroup) Kill() error { return writeIn(g.dir, "cgroup.kill", "1") }

// count reads the value of a key of a flat-keyed cgroup file ("key value" per line); a missing key is 0.
func count(text, key string) int {
	for line := range strings.Lines(text) {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), " "); ok && k == key {
			n, err := strconv.Atoi(v)
			if err == nil {
				return n
			}
		}
	}
	return 0
}

func (g *cgroup) Breach() (string, error) {
	mem, err := readIn(g.dir, "memory.events")
	if err != nil {
		return "", err
	}
	if count(mem, "oom_kill") > 0 || count(mem, "oom_group_kill") > 0 {
		return BreachMemory, nil
	}
	pids, err := readIn(g.dir, "pids.events")
	if err != nil {
		return "", err
	}
	if count(pids, "max") > 0 {
		return BreachProcesses, nil
	}
	return "", nil
}

// releaseTimeout bounds the wait until a killed cgroup is empty.
const releaseTimeout = time.Minute

// Release kills what is left, waits until cgroup.events says the cgroup is empty, and removes it. It does not depend on
// the run's context, which has often ended by then: the wait is bounded by releaseTimeout.
func (g *cgroup) Release(context.Context) error {
	if err := g.Kill(); err != nil {
		return err
	}
	if err := untilEmpty(g.dir); err != nil {
		return err
	}
	return os.Remove(g.dir)
}

// untilEmpty waits until the cgroup has no process left: the kernel signals each change of cgroup.events to inotify,
// and the wait for the next one is bounded by releaseTimeout.
func untilEmpty(dir string) error {
	return waitEmpty(dir, func() (string, error) { return readIn(dir, "cgroup.events") })
}

// waitEmpty is untilEmpty, with read the reading of cgroup.events, made after the watch is in place.
func waitEmpty(dir string, read func() (string, error)) (err error) {
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, syscall.Close(fd)) }()
	if _, err = syscall.InotifyAddWatch(fd, filepath.Join(dir, "cgroup.events"), syscall.IN_MODIFY); err != nil {
		return err
	}
	ep, err := syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, syscall.Close(ep)) }()
	if err = syscall.EpollCtl(ep, syscall.EPOLL_CTL_ADD, fd, &syscall.EpollEvent{Events: syscall.EPOLLIN}); err != nil {
		return err
	}
	events, buf := make([]syscall.EpollEvent, 1), make([]byte, 4096)
	for {
		state, err := read()
		if err != nil {
			return err
		}
		if count(state, "populated") == 0 {
			return nil
		}
		n, err := syscall.EpollWait(ep, events, int(releaseTimeout.Milliseconds()))
		switch {
		case errors.Is(err, syscall.EINTR):
			continue
		case err != nil:
			return err
		case n == 0:
			return fmt.Errorf("%w: the sandbox's cgroup %s still had processes %v after they were killed", ErrEscaped, dir, releaseTimeout)
		}
		if _, err = syscall.Read(fd, buf); err != nil {
			return err
		}
	}
}

// writtenBytes is the size of every file under the directories.
func writtenBytes(dirs []string) (int64, error) {
	var total int64
	for _, d := range dirs {
		root, err := os.OpenRoot(d)
		if err != nil {
			return 0, err
		}
		walkErr := fs.WalkDir(root.FS(), ".", func(_ string, e fs.DirEntry, err error) error {
			if err != nil || !e.Type().IsRegular() {
				return err
			}
			info, err := e.Info()
			if err == nil {
				total += info.Size()
			}
			return err
		})
		if err := errors.Join(walkErr, root.Close()); err != nil {
			return 0, err
		}
	}
	return total, nil
}

// diskWatch measures, every period of the pacer, what the command wrote under dirs, and calls over once when it is
// more than limit. It returns when ctx ends.
type diskWatch struct {
	mu   sync.Mutex
	over bool
	err  error // of the call of over
}

func (w *diskWatch) broke() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.over
}

func (w *diskWatch) run(ctx context.Context, p wait.Pacer, dirs []string, limit int64, over func() error) error {
	err := wait.EveryOn(ctx, p, DiskPeriod, func(context.Context) { w.check(dirs, limit, over) })
	if errors.Is(err, context.Canceled) {
		err = nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return errors.Join(err, w.err)
}

// check measures once, and calls over the first time the measure is past the limit. A directory that cannot be
// measured (the command made part of it unreadable) is measured again next period.
func (w *diskWatch) check(dirs []string, limit int64, over func() error) {
	n, err := writtenBytes(dirs)
	if err != nil || n <= limit {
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
