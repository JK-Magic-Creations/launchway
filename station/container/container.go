// Package container is the Station's container executor. It runs a step's image on the machine the Station runs on, through the HTTP
// API of a container runtime on a unix socket. Docker and Podman both speak that API, so the Config names which one runs and the
// same client talks to either. The package implements the agent's Executor and starts no process: every call is a request to the
// runtime's socket, made through kernel/httpclient.
//
// The sandbox of a step: no privileges, no capabilities, no new privileges, a read-only root filesystem with a private /tmp, the
// workspace as the only bind mount (read-write), the runtime's default bridge network, and the memory and CPU limits of the Config.
// The step gets the image's own environment and the step's environment, and nothing of the host's.
//
// A step may run for hours. No request to the runtime is held longer than the Config's poll window: the wait for the step's end and
// the stream of its output are each made of requests that end at the window and are made again.
package container

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// ErrConfig is returned by New for a configuration that cannot run steps. ErrStep is returned by Run and Cleanup for a step that is
// not well formed. ErrPull is returned by Pull for an image the runtime refused to pull, and ErrCancelled by Run for a step that was
// cancelled before its container started.
var (
	ErrConfig    = errors.New("container: a bad configuration")
	ErrStep      = errors.New("container: a bad step")
	ErrPull      = errors.New("container: an image could not be pulled")
	ErrCancelled = errors.New("container: the step was cancelled before it started")
)

// Config is what the executor runs with. Runtime is "docker" or "podman", Socket the absolute path of that runtime's API socket.
// MemoryBytes and CPUs are the limit of each step's container: at least 4 MiB, and more than zero CPUs. MaxTimeout is the longest a
// step runs, whatever its own timeout says: more than zero and at most a day. Poll is the window of each request to the runtime, which
// the wait and the output are made of: zero means half of httpclient.MaxTimeout, and it is less than httpclient.MaxTimeout.
type Config struct {
	Runtime     string
	Socket      string
	MemoryBytes int64
	CPUs        float64
	MaxTimeout  time.Duration
	// StopGrace is how long a step that is stopped, at its timeout or by a Cancel, has to end after TERM before it is killed (default ten
	// seconds, at most a minute).
	StopGrace time.Duration
	Poll      time.Duration
	// Log receives what the executor cannot tell its caller, such as a step that could not be asked to end; nil logs nothing.
	Log *slog.Logger
}

const (
	minMemory = 6 << 20
	// maxStep is the longest step a Config may allow.
	maxStep = 24 * time.Hour
	// maxFrame is the largest frame of output the executor reads: a frame is one write of the container's output.
	maxFrame = 1 << 20
	// labelWorkspace names the workspace a container was made for, so Cleanup finds the containers of a step with no record of its own.
	labelWorkspace = "launchway.station.workspace"
	// stopGrace is how long a step that was asked to end has before it is killed, unless the Config says otherwise.
	stopGrace = 10 * time.Second
	// stopWait bounds the kill of a container and its exit; drainWait bounds the read of its output after it exits.
	stopWait  = 30 * time.Second
	drainWait = 30 * time.Second
	// oomStatus is the exit status of a process the kernel killed for memory, or that was killed with SIGKILL.
	oomStatus = 137
	// firstProcess is what the container's first process runs: the step's script in a process of its own, whose exit status it passes on. The
	// script is not the first process itself, as the kernel does not end that one on a TERM it does not handle (terminate). When the first
	// process ends the kernel kills every other one, so once it was told that the step is being stopped (a USR1) it waits until none is left: a
	// tool that cleans up after the TERM outlives the shell that started it. A step that ends by itself waits for nothing it left behind.
	// A step that sends itself the USR1 makes its own container wait for its own processes, up to its own timeout, and gains nothing.
	firstProcess = `LAUNCHWAY_STOPPING=; LAUNCHWAY_EXIT=143; trap 'LAUNCHWAY_STOPPING=1' USR1
[ -n "$LAUNCHWAY_STOPPING" ] || { /bin/sh -e -c "$0"; LAUNCHWAY_EXIT=$?; }
while [ -n "$LAUNCHWAY_STOPPING" ] && kill -0 -1 2>/dev/null; do sleep 0.2 2>/dev/null || sleep 1 2>/dev/null || break; done
exit $LAUNCHWAY_EXIT`
	// askToEnd is what terminate runs in the container: the first process is told, then every other one gets the TERM (a shell's kill sends to
	// neither the first process nor itself with -1). The signal is given as -TERM: some shells refuse "-s TERM -1". It ends with nobodyLeft
	// when there was no process to ask, and with another status when there is one that could not be asked.
	askToEnd = `kill -USR1 1; kill -TERM -1 || { kill -0 -1 2>/dev/null && exit 4; exit 3; }`
	// nobodyLeft is the exit status of askToEnd when the step had ended by itself.
	nobodyLeft = 3
	// saidBound is how much of what askToEnd says is kept for the Station's log.
	saidBound = 512
	// engine is the host of every request. The runtime's socket is dialled whatever the host is.
	engine = "http://engine"
	// tmpfs is the private /tmp of a step, as the old sandbox gave it.
	tmpfs = "rw,mode=1777,size=768m"
	// pids caps the processes a step may start.
	pids = 2048
)

// Executor runs steps in containers. It is made with New and is safe for concurrent use by the agent's items.
type Executor struct {
	cfg  Config
	http *httpclient.Client

	mu      sync.Mutex
	running map[*stepRun]struct{}
}

// stepRun is a step while it runs: the cancel of its own context, which ends at the step's deadline or a Cancel, and the reason Cancel
// gave, empty when it was not cancelled. A step is registered before its container is made, so a Cancel that comes first is not missed.
type stepRun struct {
	cancel    context.CancelFunc
	cancelled string
}

// New returns an executor for the configuration. It makes no call to the runtime: a socket that does not answer is an error of the
// first step, not of New.
func New(cfg Config) (*Executor, error) {
	switch {
	case cfg.Runtime != "docker" && cfg.Runtime != "podman":
		return nil, fmt.Errorf("%w: the runtime is docker or podman", ErrConfig)
	case !filepath.IsAbs(cfg.Socket):
		return nil, fmt.Errorf("%w: the socket is an absolute path", ErrConfig)
	case cfg.MemoryBytes < minMemory:
		return nil, fmt.Errorf("%w: a step needs at least 6 MiB of memory", ErrConfig)
	case cfg.CPUs <= 0:
		return nil, fmt.Errorf("%w: a step needs more than zero CPUs", ErrConfig)
	case cfg.MaxTimeout <= 0 || cfg.MaxTimeout > maxStep:
		return nil, fmt.Errorf("%w: the longest step is more than zero and at most %s", ErrConfig, maxStep)
	case cfg.StopGrace < 0 || cfg.StopGrace > time.Minute:
		return nil, fmt.Errorf("%w: the time a step has to end is at least zero and at most a minute", ErrConfig)
	case cfg.Poll < 0 || cfg.Poll >= httpclient.MaxTimeout:
		return nil, fmt.Errorf("%w: the poll window is at least zero and less than %s", ErrConfig, httpclient.MaxTimeout)
	}
	cfg.StopGrace, cfg.Poll = cmp.Or(cfg.StopGrace, stopGrace), cmp.Or(cfg.Poll, httpclient.MaxTimeout/2)
	cfg.Log = cmp.Or(cfg.Log, slog.New(slog.DiscardHandler))
	// The client's own limit is the largest of any request, so it is never reached before the window: each request ends at the window.
	hc, err := httpclient.New(httpclient.MaxTimeout, httpclient.WithUnixSocket(cfg.Socket))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	return &Executor{cfg: cfg, http: hc, running: map[*stepRun]struct{}{}}, nil
}

// Pull pulls the image from its registry and returns its digest, as "sha256:" and the hash. An image given with a digest is pulled as
// that digest. A tag the runtime holds no digest for is an error: the Station reports what it ran, and a run must name what it ran.
func (e *Executor) Pull(ctx context.Context, image string) (string, error) {
	name, ref, err := splitImage(image)
	if err != nil {
		return "", err
	}
	if err := e.pull(ctx, name, ref); err != nil {
		return "", err
	}
	if strings.HasPrefix(ref, "sha256:") {
		return ref, nil
	}
	var img struct {
		RepoDigests []string `json:"RepoDigests"`
	}
	if err := e.call(ctx, http.MethodGet, "/images/"+url.PathEscape(name+":"+ref)+"/json", nil, nil, &img); err != nil {
		return "", err
	}
	for _, rd := range img.RepoDigests {
		if _, digest, ok := strings.Cut(rd, "@"); ok && strings.HasPrefix(digest, "sha256:") {
			return digest, nil
		}
	}
	return "", fmt.Errorf("container: the runtime gives no digest for %s", image)
}

// Run runs the step's container and returns when it has ended and been removed. It owns the container's whole lifetime: the step's own
// context ends at the step's timeout, at a Cancel, or when ctx ends. When that happens before the container ends, the step is asked to end
// with TERM and the container is killed after the grace, under ctx; its exit status is waited for, and the container is removed under ctx before Run
// returns. A container that could not be killed is an error; one that ended and could not be removed is said in the Station's log.
func (e *Executor) Run(ctx context.Context, stdout, stderr io.Writer, s agent.Step) (out agent.Outcome, err error) {
	if cerr := checkStep(s); cerr != nil {
		return out, cerr
	}
	limit := e.cfg.MaxTimeout
	if s.Timeout > 0 {
		limit = min(s.Timeout, limit)
	}
	rctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	st := e.track(cancel)
	defer e.untrack(st)
	endWatch := e.watchStop(rctx, s, st)
	defer endWatch()
	id, cerr := e.create(ctx, s)
	if cerr != nil {
		return out, cerr
	}
	defer func() {
		// How the step ended does not depend on this: what is left is removed by Cleanup, or when the Station starts again.
		if rerr := e.remove(ctx, id); rerr != nil {
			e.cfg.Log.Warn("the container of a step was not removed", "container", id, "error", rerr)
		}
	}()
	if reason := e.cancelled(st); reason != "" {
		return out, fmt.Errorf("%w: %s", ErrCancelled, reason)
	}
	if serr := e.start(ctx, id); serr != nil {
		return out, serr
	}
	// A Cancel that came while the container was being started may have found it not yet running: it is killed, as nothing of it has run long.
	killed := e.cancelled(st) != ""
	if killed {
		if kerr := e.kill(ctx, id); kerr != nil {
			return out, fmt.Errorf("%w: %w", agent.ErrBegun, kerr)
		}
	}
	logs, stopLogs := e.stream(ctx, id, stdout, stderr)
	// Whatever way Run returns, the copy of the output is stopped and waited for before it does.
	defer func() {
		if lerr := endLogs(ctx, logs, stopLogs); lerr != nil && err == nil {
			err = fmt.Errorf("%w: %w", agent.ErrOutput, lerr)
		}
	}()
	if out, err = e.outcome(ctx, rctx, id, st, killed); err != nil {
		return out, fmt.Errorf("%w: %w", agent.ErrBegun, err)
	}
	drained, drainCancel := context.WithTimeout(ctx, drainWait)
	defer drainCancel()
	lerr := logs.Wait(drained)
	if lerr == nil && out.OOM {
		// The output has ended, so the note is the last thing written.
		_, lerr = fmt.Fprintf(stderr, "the step was killed because it used more memory than its limit (%d MiB): raise the Station's --step-memory-mib, which /tmp counts against, or reduce parallelism\n", e.cfg.MemoryBytes>>20)
	}
	if lerr != nil {
		return out, fmt.Errorf("%w: %w", agent.ErrOutput, lerr)
	}
	return out, nil
}

// start starts a container. A runtime that did not answer may have started it, which the error says; one that refused has not.
func (e *Executor) start(ctx context.Context, id string) error {
	err := e.call(ctx, http.MethodPost, "/containers/"+id+"/start", nil, nil, nil)
	var refused *refusal
	if err != nil && ctx.Err() == nil && !errors.As(err, &refused) {
		return fmt.Errorf("%w: %w", agent.ErrBegun, err)
	}
	return err
}

// endLogs stops the copy of the output and waits for it to end, for at most drainWait and not past ctx. The writers are the caller's, and a
// copy that went on writing after Run returned could write what the caller no longer expects. A copy that does not end in time is left
// to the caller, which closes its writers, so that a late write is dropped.
func endLogs(ctx context.Context, logs *spawn.Task, stop context.CancelFunc) error {
	stop()
	drained, cancel := context.WithTimeout(ctx, drainWait)
	defer cancel()
	if err := logs.Wait(drained); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("container: the output copy did not end: %w", err)
	}
	return nil
}

// outcome waits for the step to end, or ends it when its own context rctx does, and says how it ended. killed is set when it was killed as it
// was started. A step that ended by itself before it was asked to has its own result, whatever was asked for meanwhile; one that was killed
// while its Cancel was under way (ForceCleanup) was stopped.
func (e *Executor) outcome(ctx, rctx context.Context, id string, st *stepRun, killed bool) (agent.Outcome, error) {
	code, err := e.waitForExit(rctx, id)
	stopped := false
	if err != nil {
		if code, stopped, err = e.stop(ctx, id, st, rctx.Err() != nil, err); err != nil {
			return agent.Outcome{}, err
		}
	}
	cancelled := e.cancelled(st) != ""
	stopped = stopped || killed || cancelled && code == oomStatus
	return agent.Outcome{Exit: code, Canceled: stopped && cancelled, TimedOut: stopped && !cancelled, OOM: code == oomStatus && !stopped}, nil
}

// stop handles a wait that ended before the container did. When the step's own context ended (stepEnded), the step is asked to end, and
// the container is killed under ctx when it has not ended within the grace. stopped is false when the step had ended before it was asked:
// what it ended with is then its own result. A wait that ended with the step still running is a failure of the runtime, and it is returned
// with the kill's error if the kill failed too.
func (e *Executor) stop(ctx context.Context, id string, st *stepRun, stepEnded bool, werr error) (code int, stopped bool, err error) {
	cancelled := e.cancelled(st) != ""
	if ctx.Err() == nil && (cancelled || stepEnded) {
		ended := false
		if code, stopped, ended = e.endWithinGrace(ctx, id); ended {
			return code, stopped, nil
		}
	}
	if kerr := e.kill(ctx, id); kerr != nil {
		return 0, false, errors.Join(werr, kerr)
	}
	if ctx.Err() != nil {
		return 0, false, ctx.Err()
	}
	if !cancelled && !stepEnded {
		return 0, false, werr
	}
	killed, killCancel := context.WithTimeout(ctx, stopWait)
	defer killCancel()
	code, err = e.waitForExit(killed, id)
	return code, true, err
}

// endWithinGrace asks every process of the step to end and waits for the container for the grace. asked is false when the step had ended by
// itself before that. ended is false when the container is still running, or when its end could not be seen: the caller kills it.
func (e *Executor) endWithinGrace(ctx context.Context, id string) (code int, asked, ended bool) {
	grace, cancel := context.WithTimeout(ctx, e.cfg.StopGrace)
	defer cancel()
	if code, ended = e.hasEnded(grace, id); ended {
		return code, false, true
	}
	asked, err := e.terminate(grace, id)
	if err != nil {
		if code, ended = e.hasEnded(grace, id); ended {
			return code, asked, true
		}
		e.cfg.Log.Warn("a step could not be asked to end; it is killed when its time to end is over", "container", id, "error", err)
	}
	code, err = e.waitForExit(grace, id)
	return code, asked, err == nil
}

// hasEnded says whether the container has ended, and with what.
func (e *Executor) hasEnded(ctx context.Context, id string) (code int, over bool) {
	var is struct {
		State struct {
			Status   string `json:"Status"`
			ExitCode int    `json:"ExitCode"`
		} `json:"State"`
	}
	if err := e.call(ctx, http.MethodGet, "/containers/"+id+"/json", nil, nil, &is); err != nil {
		return 0, false
	}
	return is.State.ExitCode, is.State.Status == "exited" || is.State.Status == "stopped" || is.State.Status == "dead"
}

// terminate sends TERM to every process in the container but its first, which is told that the step is being stopped. The request runs in
// the container, because a signal from outside reaches only the first process, which the kernel shields from a TERM it does not handle.
// asked is false when no process of the step was there to ask. An error says that the step may not have been asked: the runtime could not
// run the request, or the request failed in the container.
func (e *Executor) terminate(ctx context.Context, id string) (asked bool, err error) {
	var made struct {
		ID string `json:"Id"`
	}
	ask := struct {
		Cmd          []string `json:"Cmd"`
		AttachStdout bool     `json:"AttachStdout"`
		AttachStderr bool     `json:"AttachStderr"`
	}{[]string{"/bin/sh", "-c", askToEnd}, true, true}
	if err = e.call(ctx, http.MethodPost, "/containers/"+id+"/exec", nil, ask, &made); err != nil {
		return false, err
	}
	resp, err := e.open(ctx, http.MethodPost, "/exec/"+made.ID+"/start", nil, struct {
		Detach bool `json:"Detach"`
	}{false})
	if err != nil {
		return !isStatus(err, http.StatusConflict), err // a conflict is a container that has ended
	}
	// The answer ends when the request has: what it says is kept for the log. The container may end first and break it off.
	said, readErr := io.ReadAll(io.LimitReader(resp.Body, saidBound))
	readErr = errors.Join(readErr, resp.Body.Close())
	var done struct {
		ExitCode int  `json:"ExitCode"`
		Running  bool `json:"Running"`
	}
	if err = e.call(ctx, http.MethodGet, "/exec/"+made.ID+"/json", nil, nil, &done); err != nil {
		return true, errors.Join(err, readErr)
	}
	switch {
	case done.ExitCode == nobodyLeft:
		return false, nil
	case done.Running || done.ExitCode == 0 || done.ExitCode < 0 || done.ExitCode > 128:
		return true, nil // it was asked; a request killed by a signal ended with the container
	}
	return true, fmt.Errorf("container: the request that asks a step to end failed with status %d: %q", done.ExitCode, said)
}

// stream starts the output of a container to the writers. It ends when the container does, or when the returned function is called.
func (e *Executor) stream(ctx context.Context, id string, stdout, stderr io.Writer) (*spawn.Task, context.CancelFunc) {
	logCtx, cancel := context.WithCancel(ctx)
	task := spawn.Go(logCtx, "step output "+id, func(c context.Context) error {
		return e.logs(c, id, stdout, stderr)
	})
	return task, cancel
}

// remove deletes a container with its anonymous volumes, even when it is running.
func (e *Executor) remove(ctx context.Context, id string) error {
	return e.call(ctx, http.MethodDelete, "/containers/"+id, url.Values{"force": {"1"}, "v": {"1"}}, nil, nil)
}

// Cancel stops every step that is running: each step's context ends, so its Run kills the container and returns the exit it ended
// with, not a timeout. The reason is kept for the step, which is not reported as out of memory.
func (e *Executor) Cancel(reason string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for st := range e.running {
		st.cancelled = reason
		st.cancel()
	}
}

// watchStop cancels one step when its Stop closes. The caller defers what it returns.
func (e *Executor) watchStop(ctx context.Context, s agent.Step, st *stepRun) (end func()) {
	return agent.OnStop(ctx, filepath.Base(s.Workspace), s.Stop, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		st.cancelled = "the server asked for the step to be stopped"
		st.cancel()
	})
}

// Cleanup removes the containers left for the step's workspace, with their volumes. Run removes its own container before it returns, so
// what is left is a container Run could not remove because its context had ended; Cleanup removes it under the caller's context, if that
// is still live.
func (e *Executor) Cleanup(ctx context.Context, s agent.Step) error {
	ids, err := e.containersOf(ctx, s)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		if err := e.remove(ctx, id); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ForceCleanup ends the step's containers and removes them, under ctx: each container of the step's workspace is killed and removed
// with its volumes. A container already ended, or already removed by its Run, is not an error.
//
// The invariant: a container is ended by its Run, or by ForceCleanup under the agent's shutdown context; one of the two always happens,
// whatever ended the step.
func (e *Executor) ForceCleanup(ctx context.Context, s agent.Step) error {
	ids, err := e.containersOf(ctx, s)
	if err != nil {
		return err
	}
	return e.endAll(ctx, ids)
}

// EndLeft ends and removes the containers that were made for the workspaces under the directory given. The program that made them is gone, so
// nobody waits for how they end. It is called before this process runs any step.
func (e *Executor) EndLeft(ctx context.Context, workspaces string) error {
	list, err := e.labelled(ctx, labelWorkspace)
	if err != nil {
		return err
	}
	var ids []string
	for _, c := range list {
		if filepath.Dir(c.Labels[labelWorkspace]) == filepath.Clean(workspaces) {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) > 0 {
		e.cfg.Log.Warn("ending the containers of steps that an earlier run of the Station left", "containers", len(ids))
	}
	return e.endAll(ctx, ids)
}

// endAll kills and removes containers. One that has ended or is gone is not an error.
func (e *Executor) endAll(ctx context.Context, ids []string) error {
	var errs []error
	for _, id := range ids {
		if err := e.kill(ctx, id); err != nil && !isStatus(err, http.StatusNotFound) {
			errs = append(errs, err)
			continue
		}
		if err := e.remove(ctx, id); err != nil && !isStatus(err, http.StatusNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// containersOf lists the containers, stopped or not, that were made for the step's workspace.
func (e *Executor) containersOf(ctx context.Context, s agent.Step) ([]string, error) {
	if s.Workspace == "" {
		return nil, fmt.Errorf("%w: a workspace is needed to find the step's containers", ErrStep)
	}
	list, err := e.labelled(ctx, labelWorkspace+"="+s.Workspace)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(list))
	for _, c := range list {
		ids = append(ids, c.ID)
	}
	return ids, nil
}

// listed is a container in the runtime's list.
type listed struct {
	ID     string            `json:"Id"`
	Labels map[string]string `json:"Labels"`
}

// labelled lists the containers, stopped or not, with a label: its name, or its name and value.
func (e *Executor) labelled(ctx context.Context, label string) ([]listed, error) {
	filters, err := json.Marshal(map[string][]string{"label": {label}})
	if err != nil {
		return nil, err
	}
	var list []listed
	err = e.call(ctx, http.MethodGet, "/containers/json", url.Values{"all": {"1"}, "filters": {string(filters)}}, nil, &list)
	return list, err
}

// isStatus says whether err is the runtime's refusal with the status code given.
func isStatus(err error, code int) bool {
	var refused *refusal
	return errors.As(err, &refused) && refused.code == code
}

// splitImage cuts a reference into its name and its tag or digest. A reference with neither is the tag latest.
func splitImage(image string) (name, ref string, err error) {
	if image == "" || strings.ContainsAny(image, " \t\n") {
		return "", "", fmt.Errorf("%w: the image is a reference", ErrStep)
	}
	if n, d, ok := strings.Cut(image, "@"); ok {
		return n, d, nil
	}
	slash := strings.LastIndex(image, "/")
	if colon := strings.LastIndex(image, ":"); colon > slash {
		return image[:colon], image[colon+1:], nil
	}
	return image, "latest", nil
}

// checkStep refuses a step the executor cannot run: no image, no commands, a workspace that is not an absolute
// path or holds a colon (which the runtime reads as the end of the host path), and an environment entry that is not KEY=value.
func checkStep(s agent.Step) error {
	switch {
	case len(s.Commands) == 0:
		return fmt.Errorf("%w: a step has no commands", ErrStep)
	case !filepath.IsAbs(s.Workspace) || strings.Contains(s.Workspace, ":"):
		return fmt.Errorf("%w: the workspace is an absolute path with no colon", ErrStep)
	case s.Timeout < 0:
		return fmt.Errorf("%w: the timeout is negative", ErrStep)
	}
	if _, _, err := splitImage(s.Image); err != nil {
		return err
	}
	for _, kv := range s.Env {
		if k, _, ok := strings.Cut(kv, "="); !ok || k == "" {
			return fmt.Errorf("%w: an environment entry is not KEY=value", ErrStep)
		}
	}
	return nil
}

// create makes the step's container: the workspace as its only bind mount, the sandbox flags, the limits and the script.
func (e *Executor) create(ctx context.Context, s agent.Step) (string, error) {
	type hostConfig struct {
		Binds          []string          `json:"Binds"`
		Memory         int64             `json:"Memory"`
		NanoCpus       int64             `json:"NanoCpus"`
		PidsLimit      int64             `json:"PidsLimit"`
		Privileged     bool              `json:"Privileged"`
		CapDrop        []string          `json:"CapDrop"`
		SecurityOpt    []string          `json:"SecurityOpt"`
		ReadonlyRootfs bool              `json:"ReadonlyRootfs"`
		NetworkMode    string            `json:"NetworkMode"`
		Tmpfs          map[string]string `json:"Tmpfs"`
	}
	body := struct {
		Image      string            `json:"Image"`
		Entrypoint []string          `json:"Entrypoint"`
		Cmd        []string          `json:"Cmd"`
		Env        []string          `json:"Env"`
		WorkingDir string            `json:"WorkingDir"`
		Labels     map[string]string `json:"Labels"`
		HostConfig hostConfig        `json:"HostConfig"`
	}{
		Image:      s.Image,
		Entrypoint: []string{"/bin/sh", "-c", firstProcess},
		Cmd:        []string{strings.Join(s.Commands, "\n")},
		Env:        s.Env,
		WorkingDir: "/workspace",
		Labels:     map[string]string{labelWorkspace: s.Workspace},
		HostConfig: hostConfig{
			Binds:      []string{s.Workspace + ":/workspace:rw"},
			Memory:     e.cfg.MemoryBytes,
			NanoCpus:   int64(e.cfg.CPUs * 1e9),
			PidsLimit:  pids,
			Privileged: false,
			CapDrop:    []string{"ALL"},
			// label=disable: the workspace is on the Station's home directory, which SELinux labels for the user, not for a container; the
			// old executor disabled the label for the same reason. It is the one sandbox setting that is not a restriction.
			SecurityOpt:    []string{"no-new-privileges", "label=disable"},
			ReadonlyRootfs: true,
			NetworkMode:    "bridge",
			Tmpfs:          map[string]string{"/tmp": tmpfs},
		},
	}
	var out struct {
		ID string `json:"Id"`
	}
	if err := e.call(ctx, http.MethodPost, "/containers/create", nil, body, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("container: the runtime gave no container id")
	}
	return out.ID, nil
}

// track registers a step for Cancel; untrack removes it when Run ends.
func (e *Executor) track(cancel context.CancelFunc) *stepRun {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := &stepRun{cancel: cancel}
	e.running[st] = struct{}{}
	return st
}

func (e *Executor) untrack(st *stepRun) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.running, st)
}

// cancelled returns the reason a step was cancelled, or empty.
func (e *Executor) cancelled(st *stepRun) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return st.cancelled
}

// waitForExit waits until the container ends. Each request waits for at most the poll window; when the window ends the container is
// still running, and the wait is made again. It ends with ctx's error when ctx ends first.
func (e *Executor) waitForExit(ctx context.Context, id string) (int, error) {
	for {
		window, cancel := context.WithTimeout(ctx, e.cfg.Poll)
		code, err := e.wait(window, id)
		expired := window.Err() != nil
		cancel()
		switch {
		case err == nil:
			return code, nil
		case ctx.Err() != nil:
			return 0, ctx.Err()
		case !expired:
			return 0, err
		}
	}
}

// wait makes one request that returns when the container ends, and the request's context ends it earlier.
func (e *Executor) wait(ctx context.Context, id string) (int, error) {
	var out struct {
		StatusCode int `json:"StatusCode"`
		Error      *struct {
			Message string `json:"Message"`
		} `json:"Error"`
	}
	if err := e.call(ctx, http.MethodPost, "/containers/"+id+"/wait", nil, nil, &out); err != nil {
		return 0, err
	}
	if out.Error != nil && out.Error.Message != "" {
		return out.StatusCode, fmt.Errorf("container: the container ended with an error: %s", out.Error.Message)
	}
	return out.StatusCode, nil
}

// kill sends SIGKILL to the container, bounded by stopWait. A container that already ended is an error the caller may ignore.
func (e *Executor) kill(parent context.Context, id string) error {
	ctx, cancel := context.WithTimeout(parent, stopWait)
	defer cancel()
	err := e.call(ctx, http.MethodPost, "/containers/"+id+"/kill", url.Values{"signal": {"SIGKILL"}}, nil, nil)
	if isStatus(err, http.StatusConflict) {
		// The runtime answers a conflict for a container that has already ended: there is nothing left to kill.
		return nil
	}
	return err
}

// refusal is an answer of the runtime that is not a success: the request, the status line and the message it gave.
type refusal struct {
	method, path, status, message string
	code                          int
}

func (r *refusal) Error() string {
	return fmt.Sprintf("container: %s %s: %s: %s", r.method, r.path, r.status, r.message)
}

// logs streams the container's output to the writers, in windows like the wait. A window that ends asks again from the last line given,
// until the stream ends because the container did. Each line carries the time the runtime wrote it, and a line at or before the last one
// given is not given again.
func (e *Executor) logs(ctx context.Context, id string, stdout, stderr io.Writer) error {
	var last time.Time
	for {
		done, err := e.logWindow(ctx, id, &last, stdout, stderr)
		if err != nil || done {
			return err
		}
	}
}

// logWindow makes one request for the output after last, which lasts for the poll window. It reports whether the stream is over.
func (e *Executor) logWindow(ctx context.Context, id string, last *time.Time, stdout, stderr io.Writer) (done bool, err error) {
	window, cancel := context.WithTimeout(ctx, e.cfg.Poll)
	defer cancel()
	q := url.Values{"stdout": {"1"}, "stderr": {"1"}, "follow": {"1"}, "timestamps": {"1"}}
	if !last.IsZero() {
		// The runtimes take a unix time with its fraction; RFC 3339 is refused.
		q.Set("since", fmt.Sprintf("%d.%09d", last.Unix(), last.Nanosecond()))
	}
	resp, err := e.open(window, http.MethodGet, "/containers/"+id+"/logs", q, nil)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return true, nil
		case window.Err() != nil:
			return false, nil
		}
		return false, err
	}
	demuxErr := demux(resp.Body, last, stdout, stderr)
	closeErr := resp.Body.Close()
	switch {
	case demuxErr == nil, ctx.Err() != nil:
		return true, closeErr
	case window.Err() != nil:
		return false, closeErr
	}
	return false, errors.Join(demuxErr, closeErr)
}

// demux copies the frames of a container's output to stdout and stderr, and ends cleanly at the end of the stream, at a frame boundary.
// A frame is an eight-byte header, the stream (1 for standard output, 2 for standard error), three zero bytes and the length of the
// payload, then the payload, which is the time the runtime wrote it, a space, and the text. A frame at or before last is skipped; last
// is the time of the last frame given.
func demux(r io.Reader, last *time.Time, stdout, stderr io.Writer) error {
	var header [8]byte
	for {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("container: reading the output: %w", err)
		}
		n := binary.BigEndian.Uint32(header[4:])
		if n > maxFrame {
			return fmt.Errorf("container: an output frame of %d bytes is too large", n)
		}
		payload := make([]byte, n)
		if _, err := io.ReadFull(r, payload); err != nil {
			return fmt.Errorf("container: reading the output: %w", err)
		}
		stamp, text, ok := bytes.Cut(payload, []byte(" "))
		if !ok {
			return errors.New("container: an output frame has no time")
		}
		at, err := time.Parse(time.RFC3339Nano, string(stamp))
		if err != nil {
			return fmt.Errorf("container: an output frame's time: %w", err)
		}
		if !last.IsZero() && !at.After(*last) {
			continue
		}
		dst := stdout
		if header[0] == 2 {
			dst = stderr
		}
		if _, err := dst.Write(text); err != nil {
			return fmt.Errorf("container: writing the output: %w", err)
		}
		*last = at
	}
}

// pull asks the runtime to pull the image, reading its progress until it ends. The runtime reports a failed pull in the progress, with
// its status still 200, so each message is read for an error.
func (e *Executor) pull(ctx context.Context, name, ref string) error {
	resp, err := e.open(ctx, http.MethodPost, "/images/create", url.Values{"fromImage": {name}, "tag": {ref}}, nil)
	if err != nil {
		return err
	}
	return errors.Join(readPull(resp.Body, name), resp.Body.Close())
}

// readPull reads the progress of a pull to its end. A message with an error in it is the pull's failure.
func readPull(r io.Reader, name string) error {
	dec := json.NewDecoder(r)
	for {
		var msg struct {
			Error string `json:"error"`
		}
		if err := dec.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("container: reading the pull: %w", err)
		}
		if msg.Error != "" {
			return fmt.Errorf("%w: %s: %s", ErrPull, name, msg.Error)
		}
	}
}

// call makes a request that returns a JSON answer, or none when out is nil, and reads the answer into out.
func (e *Executor) call(ctx context.Context, method, path string, query url.Values, body, out any) error {
	resp, err := e.open(ctx, method, path, query, body)
	if err != nil {
		return err
	}
	if out == nil {
		_, copyErr := io.Copy(io.Discard, resp.Body)
		return errors.Join(copyErr, resp.Body.Close())
	}
	decodeErr := json.NewDecoder(resp.Body).Decode(out)
	closeErr := resp.Body.Close()
	if decodeErr != nil {
		return errors.Join(fmt.Errorf("container: the answer of %s %s: %w", method, path, decodeErr), closeErr)
	}
	return closeErr
}

// open makes a request to the runtime and returns its answer when it is a success. The caller closes the body. A failure is the
// runtime's message, read from its answer.
func (e *Executor) open(ctx context.Context, method, path string, query url.Values, body any) (*http.Response, error) {
	target := engine + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, fmt.Errorf("container: %s %s: %w", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.http.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		var msg struct {
			Message string `json:"message"`
		}
		decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&msg)
		closeErr := resp.Body.Close()
		if decodeErr != nil && !errors.Is(decodeErr, io.EOF) {
			return nil, errors.Join(&refusal{method, path, resp.Status, "the message could not be read", resp.StatusCode}, decodeErr, closeErr)
		}
		return nil, errors.Join(&refusal{method, path, resp.Status, msg.Message, resp.StatusCode}, closeErr)
	}
	return resp, nil
}
