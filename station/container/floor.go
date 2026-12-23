package container

// A container runtime here has no limit of what a step writes to disk, and a step that is root may write its whole container as well as its
// workspace. So the Station keeps a floor of free room on the disks a step writes to: when less is left, it ends the step that uses the
// most, and, when the room does not come back with it (a file that is deleted and still open is counted in no size), the next one.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"path/filepath"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

const (
	floorEvery = 5 * time.Second
	// floorFiles is the fewest free inodes a disk has before a step is ended for them, where the file system counts them.
	floorFiles = 10_000
	// floorMeasure bounds the measurement of one step: millions of small files are slow to count, and what was counted by then is compared.
	floorMeasure = 3 * time.Second
)

// Room is what is free on a disk. Counted says that the file system has a number of inodes, which Files are what is left of.
type Room struct {
	Bytes, Files uint64
	Counted      bool
}

// watchFloor looks at the floor each beat until end is called. The caller defers it.
func (e *Executor) watchFloor(ctx context.Context, name, workspaces string) (end func()) {
	if e.cfg.DiskFloorBytes == 0 {
		return func() {}
	}
	watching, cancel := context.WithCancel(ctx)
	watch := spawn.Go(watching, "disk floor of "+name, func(c context.Context) error {
		return wait.EveryOn(c, e.cfg.Pacer, floorEvery, func(c context.Context) { e.holdFloor(c, workspaces) })
	})
	return func() {
		cancel()
		if err := watch.Wait(ctx); err != nil && !errors.Is(err, context.Canceled) {
			return // ctx ended, which ends the watch too
		}
	}
}

// holdFloor ends one step when a disk is below the floor, and none while one it ended is still being removed.
func (e *Executor) holdFloor(ctx context.Context, workspaces string) {
	if !e.floorMu.TryLock() {
		return // another step's beat is looking
	}
	defer e.floorMu.Unlock()
	short := e.shortOf(ctx, workspaces)
	if short == "" {
		return
	}
	biggest := e.biggest(ctx, short)
	if biggest == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	biggest.full = fmt.Sprintf("the step was ended: a disk of this machine had fewer %s free than the Station keeps (--disk-floor-mib, %d MiB), and this step used the most", short, e.cfg.DiskFloorBytes>>20)
	e.cfg.Log.Warn("a step was ended to keep room on the disk", "workspace", filepath.Base(biggest.workspace), "short of", short)
	biggest.cancel()
}

// shortOf is what a disk is below the floor in, "bytes" or "files", and "" when none is. The disks are the workspaces' and the runtime's own.
func (e *Executor) shortOf(ctx context.Context, workspaces string) string {
	for _, dir := range []string{workspaces, e.runtimeRoot(ctx)} {
		if dir == "" {
			continue
		}
		room, err := e.room(dir)
		switch {
		case err != nil:
			e.cfg.Log.Warn("the free room of a disk could not be read", "directory", dir, "error", err)
		case room.Bytes < e.cfg.DiskFloorBytes:
			return "bytes"
		case room.Counted && room.Files < floorFiles:
			return "files"
		}
	}
	return ""
}

// runtimeRoot is where the runtime keeps its containers, asked once; "" when it does not say. The floor mutex is held.
func (e *Executor) runtimeRoot(ctx context.Context) string {
	if e.graphRoot == "" {
		var info struct {
			Root string `json:"DockerRootDir"`
		}
		if err := e.call(ctx, http.MethodGet, "/info", nil, nil, &info); err != nil {
			e.cfg.Log.Warn("the runtime did not say where it keeps its containers", "error", err)
			return ""
		}
		e.graphRoot = info.Root
	}
	return e.graphRoot
}

// biggest is the running step that uses the most of what is short, or nil when none is running or one is already being ended.
func (e *Executor) biggest(ctx context.Context, short string) (found *stepRun) {
	e.mu.Lock()
	var steps []*stepRun
	for st := range e.running {
		if st.full != "" {
			e.mu.Unlock()
			return nil
		}
		if st.container != "" {
			steps = append(steps, st)
		}
	}
	e.mu.Unlock()
	most := int64(-1)
	for _, st := range steps {
		if used := e.used(ctx, st, short); used > most {
			found, most = st, used
		}
	}
	return found
}

// used is what a step's workspace and container hold: bytes, or files of the workspace.
func (e *Executor) used(ctx context.Context, st *stepRun, short string) int64 {
	within, cancel := context.WithTimeout(ctx, floorMeasure)
	defer cancel()
	e.mu.Lock()
	id, workspace := st.container, st.workspace
	e.mu.Unlock()
	var bytes, files int64
	// What cannot be looked at is not counted.
	if err := filepath.WalkDir(workspace, func(_ string, entry fs.DirEntry, err error) error {
		if within.Err() != nil {
			return fs.SkipAll
		}
		if err == nil {
			if info, ierr := entry.Info(); ierr == nil {
				bytes, files = bytes+allocated(info), files+1
			}
		}
		return nil
	}); err != nil {
		e.cfg.Log.Warn("a workspace could not be measured", "error", err)
	}
	if short == "files" {
		return files
	}
	var made struct {
		SizeRw int64 `json:"SizeRw"`
	}
	if err := e.call(within, http.MethodGet, "/containers/"+id+"/json", url.Values{"size": {"true"}}, nil, &made); err != nil {
		e.cfg.Log.Warn("a container could not be measured", "container", id, "error", err)
	}
	return bytes + made.SizeRw
}

// inContainer records that a step's container runs, so it may be measured; filled is why a step was ended for room, or "".
func (e *Executor) inContainer(st *stepRun, id, workspace string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	st.container, st.workspace = id, workspace
}

func (e *Executor) filled(st *stepRun) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return st.full
}
