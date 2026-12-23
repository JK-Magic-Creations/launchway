package container

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/sandbox"
)

// A step may install packages only where root in its container is nobody but the Station's own user on the machine: rootless Podman and
// rootless Docker. The Station does not take the runtime's word for it: its own program, in a container of its own image, reads the user
// map before any program of the step's image runs. Elsewhere, and whenever that cannot be seen, the step runs strict.

const (
	// labelHelper marks a container of the Station's own image that checks the user map or gives a workspace back.
	labelHelper = "launchway.station.helper"
	// OwnedDir is where the container that gives a workspace back sees it.
	OwnedDir = "/owned"
	// notRootless is why a step runs strict on a runtime whose root is more than the Station's user, and where that is changed.
	notRootless = "the root of a container on this Station is more than the Station's own user. To allow installs, run the Station as an ordinary user with rootless Podman or Docker"
)

// errSandbox: a container of the Station's own image could not be had.
var errSandbox = errors.New("container: the step was not started, as the Station could not check its sandbox")

// mayInstall says whether the step may install packages, and where it may not, why: "" when there is nothing to tell.
func (e *Executor) mayInstall(ctx context.Context, s agent.Step) (bool, string, error) {
	switch {
	case e.cfg.SandboxProgram == "" || e.cfg.Strict:
		return false, e.cfg.StrictWhy, nil
	case s.Strict != "":
		return false, s.Strict, nil
	}
	code, err := e.helper(ctx, "map", s.Workspace, []string{"sandbox-map", strconv.Itoa(os.Getuid())}, nil, nil)
	if err != nil {
		return false, "", fmt.Errorf("%w: %w", errSandbox, err)
	}
	if code != 0 {
		return false, notRootless, nil
	}
	return true, "", nil
}

// helper runs one command of the Station's program in a container of its own image, with no network and a read-only root, and returns its
// exit status. The container is removed before it returns.
func (e *Executor) helper(ctx context.Context, kind, workspace string, command, binds, capabilities []string) (code int, err error) {
	image, err := e.holderImage(ctx)
	if err != nil {
		return 0, err
	}
	host := map[string]any{
		"Memory":         int64(guardMemory),
		"PidsLimit":      int64(guardPids),
		"CapDrop":        []string{"ALL"},
		"SecurityOpt":    []string{"no-new-privileges", "label=disable"},
		"ReadonlyRootfs": true,
		"NetworkMode":    "none",
		"LogConfig":      logConfig{Type: noLogs},
	}
	if binds != nil {
		host["Binds"], host["CapAdd"] = binds, capabilities
	}
	var made struct {
		ID string `json:"Id"`
	}
	if cerr := e.call(ctx, http.MethodPost, "/containers/create", nil, map[string]any{
		"Image": image, "Entrypoint": []string{guardPath}, "Cmd": command, "User": "0:0",
		"Healthcheck": map[string]any{"Test": []string{"NONE"}},
		"Labels":      map[string]string{labelWorkspace: workspace, labelHelper: kind},
		"HostConfig":  host,
	}, &made); cerr != nil {
		return 0, cerr
	}
	if made.ID == "" {
		return 0, errors.New("the runtime gave no container id")
	}
	defer func() {
		// What this cannot remove, because ctx has ended, Sweep does.
		err = errors.Join(err, e.remove(ctx, made.ID))
	}()
	if serr := e.start(ctx, made.ID); serr != nil {
		return 0, serr
	}
	within, cancel := context.WithTimeout(ctx, guardWait)
	defer cancel()
	return e.waitForExit(within, made.ID)
}

// giveBack gives the Station back what a step that was root left in its workspace. A workspace with nothing of that kind, or that is not
// there, costs no container.
func (e *Executor) giveBack(ctx context.Context, workspace string) error {
	if e.cfg.SandboxProgram == "" || !filepath.IsAbs(workspace) {
		return nil
	}
	if _, err := os.Lstat(workspace); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if !sandbox.Left(workspace, os.Getuid()) {
		return nil
	}
	code, err := e.helper(ctx, "own", workspace, []string{"sandbox-own", strconv.Itoa(os.Getuid())}, []string{workspace + ":" + OwnedDir + ":rw"}, []string{"CHOWN", "DAC_OVERRIDE", "FOWNER"})
	// Where root is more than the Station's user no step was root, and the program changed nothing: there is nothing to give back.
	if err == nil && code != 0 && code != sandbox.ExitRootReachable {
		err = fmt.Errorf("container: the files of the step were not all given back: status %d", code)
	}
	return err
}

// giveBackAfter is giveBack when a step's container has gone. How the step ended does not depend on it: what is left is tried again by
// Cleanup, or when the Station starts again.
func (e *Executor) giveBackAfter(ctx context.Context, workspace string) {
	if err := e.giveBack(ctx, workspace); err != nil {
		e.cfg.Log.Warn("the files of a step were not given back", "workspace", workspace, "error", err)
	}
}

// giveBackAll is giveBack for each workspace under the directory, for those of a Station that ended with a step running.
func (e *Executor) giveBackAll(ctx context.Context, workspaces string) error {
	if e.cfg.SandboxProgram == "" {
		return nil
	}
	entries, err := os.ReadDir(workspaces)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	errs := []error{err}
	for _, d := range entries {
		if d.IsDir() {
			errs = append(errs, e.giveBack(ctx, filepath.Join(workspaces, d.Name())))
		}
	}
	return errors.Join(errs...)
}
