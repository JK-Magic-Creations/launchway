// Package container is the Station's container executor. It runs a step's image on the machine the Station runs on, through the HTTP
// API of a container runtime on a unix socket. Docker and Podman both speak that API, so the Config names which one runs and the
// same client talks to either. The package implements the agent's Executor and starts no process: every call is a request to the
// runtime's socket, made through kernel/httpclient.
//
// The sandbox of a step: no privileges, no capabilities, no new privileges, a read-only root filesystem with a private /tmp, the
// workspace as the only bind mount (read-write), a bridge network of the step's own (network.go), and the memory and CPU limits of the Config.
// The step gets the image's own environment and the step's environment, and nothing of the host's.
//
// A step may run for hours. The wait for its end is made of requests that end at the Config's poll window and are made again. Its
// output is one stream, attached before the step starts and open until it ends: the runtime is told to keep no copy of it (the log
// driver none), so there is no second chance to read it, and a stream that breaks ends the step with an error that says so.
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
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/sandbox"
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
	// MaxMemoryBytes and MaxCPUs are the most a step may ask for with a size of its own; zero is MemoryBytes and CPUs, so that by default no
	// step is given more than the operator chose.
	MaxMemoryBytes int64
	MaxCPUs        float64
	// ServicesMemoryBytes is the memory all the services of one step may have together: zero is 2 GiB, and less than zero refuses services.
	ServicesMemoryBytes int64
	// StopGrace is how long a step that is stopped, at its timeout or by a Cancel, has to end after TERM before it is killed (default ten
	// seconds, at most a minute).
	StopGrace time.Duration
	Poll      time.Duration
	// GuardProgram, when set, is the Station's own program, a static one: each step then shares the network of a holder
	// that runs it, so the step cannot reach the machine's cloud metadata service (guard.go). Empty, a step's network is as the
	// runtime makes it. The program is read here and made into the holders' image.
	GuardProgram string
	// SandboxProgram, when set, is the Station's own program, a static one: a step is then root in its container, with a writable root,
	// where that root is the Station's own user on the machine (sandbox.go). Empty, every step is strict, and StrictWhy, when set, is
	// what a failed one is told.
	SandboxProgram, StrictWhy string
	// Strict gives no step anything of root. The program is still wanted: it gives back what an earlier root step left.
	Strict bool
	// DiskFloorBytes, when more than zero, is the free room kept on the disks steps write to (floor.go). Pacer is the rhythm it is
	// looked at in; nil is the machine's.
	DiskFloorBytes uint64
	Pacer          wait.Pacer
	// Log receives what the executor cannot tell its caller, such as a step that could not be asked to end; nil logs nothing.
	Log *slog.Logger
}

const (
	minMemory = 6 << 20
	// maxStep is the longest step a Config may allow.
	maxStep = 24 * time.Hour
	// labelWorkspace names the workspace a container was made for, so Cleanup finds the containers of a step with no record of its own.
	labelWorkspace = "launchway.station.workspace"
	// labelService names the service of the step a container is, for the person who looks at the machine.
	labelService = "launchway.station.service"
	// stopGrace is how long a step that was asked to end has before it is killed, unless the Config says otherwise.
	stopGrace = 10 * time.Second
	// stopWait bounds the kill of a container and its exit, and how long the end of one whose output has ended may take to be seen;
	// drainWait bounds the read of its output after it exits.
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
	// streams makes the one request that lasts as long as a container does: the attach to its output.
	streams *httpclient.Client

	mu      sync.Mutex
	running map[*stepRun]struct{}

	// guardImage is the id of the holders' image once it is made (guard.go).
	guardMu    sync.Mutex
	guardImage string

	// room reads what is free on a disk; graphRoot is where the runtime keeps its containers, read under floorMu.
	room      func(dir string) (Room, error)
	floorMu   sync.Mutex
	graphRoot string
}

// stepRun is a step while it runs: the cancel of its own context, which ends at the step's deadline or a Cancel, and the reason Cancel
// gave, empty when it was not cancelled. A step is registered before its container is made, so a Cancel that comes first is not missed.
type stepRun struct {
	cancel    context.CancelFunc
	cancelled string
	// container and workspace are set while the step's container runs; full is why the step was ended to keep room on a disk.
	container, workspace, full string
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
	cfg.MaxMemoryBytes, cfg.MaxCPUs = max(cfg.MaxMemoryBytes, cfg.MemoryBytes), max(cfg.MaxCPUs, cfg.CPUs)
	cfg.ServicesMemoryBytes = cmp.Or(cfg.ServicesMemoryBytes, int64(agent.ServicesMemory))
	cfg.StopGrace, cfg.Poll = cmp.Or(cfg.StopGrace, stopGrace), cmp.Or(cfg.Poll, httpclient.MaxTimeout/2)
	cfg.Log = cmp.Or(cfg.Log, slog.New(slog.DiscardHandler))
	if cfg.Pacer == nil {
		cfg.Pacer = wait.Real()
	}
	// The client's own limit is the largest of any request, so it is never reached before the window: each request ends at the window.
	hc, err := httpclient.New(httpclient.MaxTimeout, httpclient.WithUnixSocket(cfg.Socket))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	streams, err := httpclient.New(httpclient.MaxTimeout, httpclient.WithUnixSocket(cfg.Socket), httpclient.WithStreams())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	return &Executor{cfg: cfg, streams: streams, http: hc, running: map[*stepRun]struct{}{}, room: roomOf}, nil
}

// Pull gives the image's digest, as "sha256:" and the hash, pulling the image from its registry unless it is named by a digest the runtime
// holds already: the digest is the image, so a registry that is down or counts its pulls is not asked. The executor sends no registry
// credential; one that did would have to ask, as a shared machine may hold an image that another's credential pulled. A tag the runtime
// holds no digest for is an error: the Station reports what it ran, and a run must name what it ran.
func (e *Executor) Pull(ctx context.Context, image string) (string, error) {
	name, ref, err := splitImage(image)
	if err != nil {
		return "", err
	}
	byDigest := strings.HasPrefix(ref, "sha256:")
	if byDigest {
		held, herr := e.holds(ctx, name, ref)
		if herr != nil || held {
			return ref, herr
		}
	}
	if err := e.pull(ctx, name, ref); err != nil {
		if ctx.Err() != nil {
			return "", err
		}
		return "", notPulled(image, name, err)
	}
	if byDigest {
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
	if aerr := e.most().Admit(s); aerr != nil {
		return out, aerr
	}
	// sctx is the step's own context, which Cancel ends. The step's timeout starts when its services are ready (runBeside).
	sctx, stop := context.WithCancel(ctx)
	defer stop()
	st := e.track(stop)
	defer e.untrack(st)
	endWatch := e.watchStop(sctx, s, st)
	defer endWatch()
	// The holder that guards the step's network comes first, so that the step and its services join a network that is guarded already (guard.go
	// says where that can fail for a moment). Its removal is deferred before every other, so it runs after them.
	beside := &beside{e: e, ids: map[string]string{}}
	release, gerr := beside.fence(ctx, sctx, s)
	defer release()
	if gerr != nil {
		if reason := e.cancelled(st); reason != "" && ctx.Err() == nil {
			return out, fmt.Errorf("%w: %s", ErrCancelled, reason)
		}
		return out, gerr
	}
	defer func() {
		if rerr := beside.remove(ctx); rerr != nil {
			e.cfg.Log.Warn("the services of a step were not removed", "error", rerr)
		}
	}()
	if berr := beside.start(sctx, stderr, s); berr != nil {
		if reason := e.cancelled(st); reason != "" && ctx.Err() == nil {
			return out, fmt.Errorf("%w: %s", ErrCancelled, reason)
		}
		return out, berr
	}
	if out, err = e.runBeside(ctx, sctx, stdout, stderr, s, st, beside); err != nil {
		return out, err
	}
	return out, agent.SayAfter(ctx, stderr, s.Services, beside, out)
}

// runBeside runs the step's own container once its services are ready. sctx is the step's own context, and the step's time starts now.
func (e *Executor) runBeside(ctx, sctx context.Context, stdout, stderr io.Writer, s agent.Step, st *stepRun, beside *beside) (out agent.Outcome, err error) {
	limit := e.cfg.MaxTimeout
	if s.Timeout > 0 {
		limit = min(s.Timeout, limit)
	}
	size := e.sizeOf(s)
	rctx, cancel := context.WithTimeout(sctx, limit)
	defer cancel()
	binds, unplace, perr := placeFiles(s)
	// Deferred before the step's own removal, so it runs after it. How the step ended does not depend on this.
	defer func() {
		if rerr := unplace(); rerr != nil {
			e.cfg.Log.Warn("the files of a step were not removed", "error", rerr)
		}
	}()
	if perr != nil {
		return out, perr
	}
	body, after, why, serr := e.asAllowed(rctx, ctx, s, stepBody(s, size, beside.network(), binds))
	if serr != nil {
		return out, serr
	}
	// Deferred before the step's own removal, so it runs after it: nothing of the step runs while its files are given back.
	defer after()
	id, cerr := e.create(ctx, body)
	if cerr != nil {
		return out, beside.why(ctx, stderr, s, "", cerr)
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
	// The output is joined before the container starts, so nothing it writes is missed: there is no copy to read it from later.
	output, stopOutput, aerr := e.attach(ctx, id, stdout, stderr)
	if aerr != nil {
		return out, fmt.Errorf("container: the step's output could not be joined, so it was not started: %w", aerr)
	}
	// Whatever way Run returns, the copy of the output is stopped and waited for before it does.
	defer func() {
		if lerr := endOutput(ctx, output, stopOutput); lerr != nil && err == nil {
			err = fmt.Errorf("%w: %w", agent.ErrOutput, lerr)
		}
	}()
	if serr := e.start(ctx, id); serr != nil {
		return out, beside.why(ctx, stderr, s, "", serr)
	}
	// The step is removed, running or not, on return.
	if gerr := beside.guarded(ctx); gerr != nil {
		return out, fmt.Errorf("%w: %w", agent.ErrBegun, gerr)
	}
	e.inContainer(st, id, s.Workspace)
	unwatch := e.watchFloor(ctx, filepath.Base(s.Workspace), filepath.Dir(s.Workspace))
	defer unwatch()
	// A step stopped while it was being started is stopped as a running one is (outcome): asked to end, then killed after the grace. Its
	// output is attached, so it may have run, and said so, before the start was answered.
	if out, err = e.outcome(ctx, rctx, id, st); err != nil {
		return out, fmt.Errorf("%w: %w", agent.ErrBegun, err)
	}
	return e.endedSaying(ctx, output, out, stderr, size.memory, why, st)
}

// asAllowed makes the step's container one that may install packages where the step may, and returns what is to be done once it has gone
// and, for one held strict, why.
func (e *Executor) asAllowed(rctx, ctx context.Context, s agent.Step, body containerBody) (containerBody, func(), string, error) {
	installs, why, err := e.mayInstall(rctx, s)
	if err != nil || !installs {
		return body, func() {}, why, err
	}
	asInstaller(&body)
	return body, func() { e.giveBackAfter(ctx, s.Workspace) }, why, nil
}

// endedSaying is ended, after which the step is told what the Station did to it: why it was held strict when it failed so, or why it was
// ended for room.
func (e *Executor) endedSaying(ctx context.Context, output *spawn.Task, out agent.Outcome, stderr io.Writer, memory int64, why string, st *stepRun) (agent.Outcome, error) {
	out, err := e.ended(ctx, output, out, stderr, memory)
	if err == nil && why != "" && out.Exit != 0 {
		_, err = io.WriteString(stderr, sandbox.StrictNote(why))
	}
	if full := e.filled(st); err == nil && full != "" {
		_, err = fmt.Fprintln(stderr, full)
	}
	return out, err
}

// ended waits for the copy of the output of a container that has ended, and says last that the memory was used up, of which it had as much as is given. A step whose output was lost
// keeps the exit status it ended with, unless it was killed: that may have been for the lost output (attach), and says nothing of the step.
func (*Executor) ended(ctx context.Context, output *spawn.Task, out agent.Outcome, stderr io.Writer, memory int64) (agent.Outcome, error) {
	drained, cancel := context.WithTimeout(ctx, drainWait)
	defer cancel()
	switch err := output.Wait(drained); {
	case ctx.Err() != nil:
		// The copy ends without an error when its caller goes (attach), so what it left out is not known: this is not the end of a whole output,
		// after which the start of a secret that is held back would be written.
		return agent.Outcome{}, fmt.Errorf("%w: %w", agent.ErrBegun, ctx.Err())
	case err != nil && out.OOM:
		return agent.Outcome{}, fmt.Errorf("%w: %w", agent.ErrBegun, err)
	case err != nil:
		return out, fmt.Errorf("%w: %w", agent.ErrOutput, err)
	case !out.OOM:
		return out, nil
	}
	// The output has ended, so the note is the last thing written.
	if _, err := fmt.Fprintf(stderr, "the step was killed because it used more memory than its limit (%d MiB), which /tmp counts against: give it more with resources: { memory: .. }, up to the Station's --step-memory-max-mib, or raise the Station's --step-memory-mib, or reduce parallelism\n", memory>>20); err != nil {
		return out, fmt.Errorf("%w: %w", agent.ErrOutput, err)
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

// endOutput stops the copy of the output and waits for it to end, for at most drainWait and not past ctx. The writers are the caller's,
// and a copy that went on writing after Run returned could write what the caller no longer expects. A copy that does not end in time is
// left to the caller, which closes its writers, so that a late write is dropped. What the copy failed with was returned by Run already.
func endOutput(ctx context.Context, output *spawn.Task, stop context.CancelFunc) error {
	stop()
	drained, cancel := context.WithTimeout(ctx, drainWait)
	defer cancel()
	if err := output.Wait(drained); err != nil && drained.Err() != nil {
		return fmt.Errorf("container: the output copy did not end: %w", err)
	}
	return nil
}

// outcome waits for the step to end, or ends it when its own context rctx does, and says how it ended. A step that ended by itself before it
// was asked to has its own result, whatever was asked for meanwhile; one that was killed
// while its Cancel was under way (ForceCleanup) was stopped.
func (e *Executor) outcome(ctx, rctx context.Context, id string, st *stepRun) (agent.Outcome, error) {
	code, err := e.waitForExit(rctx, id)
	stopped := false
	if err != nil {
		if code, stopped, err = e.stop(ctx, id, st, rctx.Err() != nil, err); err != nil {
			return agent.Outcome{}, err
		}
	}
	cancelled := e.cancelled(st) != ""
	// A step ended for room has failed, whatever it exited with: it was not canceled and did not run out of its time or its memory.
	if !cancelled && stopped && e.filled(st) != "" {
		return agent.Outcome{Exit: max(code, 1)}, nil
	}
	stopped = stopped || cancelled && code == oomStatus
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
	return is.State.ExitCode, hasStopped(is.State.Status)
}

// terminate sends TERM to every process in the container but its first, which is told that the step is being stopped. The request runs in
// the container, because a signal from outside reaches only the first process, which the kernel shields from a TERM it does not handle.
// asked is false when no process of the step was there to ask. An error says that the step may not have been asked: the runtime could not
// run the request, or the request failed in the container.
func (e *Executor) terminate(ctx context.Context, id string) (asked bool, err error) {
	exec, resp, started, err := e.startExec(ctx, id, []string{"/bin/sh", "-c", askToEnd})
	if err != nil {
		return started && !isStatus(err, http.StatusConflict), err // a conflict is a container that has ended
	}
	// The answer ends when the request has: what it says is kept for the log. The container may end first and break it off.
	said, readErr := io.ReadAll(io.LimitReader(resp.Body, saidBound))
	readErr = errors.Join(readErr, resp.Body.Close())
	var done struct {
		ExitCode int  `json:"ExitCode"`
		Running  bool `json:"Running"`
	}
	if err = e.call(ctx, http.MethodGet, "/exec/"+exec+"/json", nil, nil, &done); err != nil {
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

// startExec runs a command in a running container and returns the answer that carries its output, which the caller closes. started is false
// when the runtime refused to make it.
func (e *Executor) startExec(ctx context.Context, id string, command []string) (exec string, resp *http.Response, started bool, err error) {
	var made struct {
		ID string `json:"Id"`
	}
	ask := struct {
		Cmd          []string `json:"Cmd"`
		AttachStdout bool     `json:"AttachStdout"`
		AttachStderr bool     `json:"AttachStderr"`
	}{command, true, true}
	if err = e.call(ctx, http.MethodPost, "/containers/"+id+"/exec", nil, ask, &made); err != nil {
		return "", nil, false, err
	}
	resp, err = e.open(ctx, http.MethodPost, "/exec/"+made.ID+"/start", nil, struct {
		Detach bool `json:"Detach"`
	}{false})
	return made.ID, resp, true, err
}

// attach joins the output of a container that is not started yet and copies it to the writers until the container ends, or the
// returned function is called. A stream that breaks, or a writer that takes no more, ends the container: its step must not go on with
// output nobody will see, and the task's error says so.
func (e *Executor) attach(ctx context.Context, id string, stdout, stderr io.Writer) (*spawn.Task, context.CancelFunc, error) {
	streamCtx, cancel := context.WithCancel(ctx)
	resp, err := openWith(streamCtx, e.streams, http.MethodPost, "/containers/"+id+"/attach",
		url.Values{"stream": {"1"}, "stdout": {"1"}, "stderr": {"1"}}, nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	task := spawn.Go(streamCtx, "step output "+id, func(c context.Context) error {
		err := demux(resp.Body, stdout, stderr)
		if err == nil {
			err = e.endedWithItsOutput(c, id)
		}
		closeErr := resp.Body.Close()
		select {
		case <-c.Done():
			return nil // the caller stopped the copy
		default:
		}
		if err == nil {
			return closeErr
		}
		return errors.Join(fmt.Errorf("container: the step's output is not whole, so the step is ended: %w", err), e.kill(ctx, id), closeErr)
	})
	return task, cancel, nil
}

// errOutputCut is an output stream that ended while its container went on running.
var errOutputCut = errors.New("container: the runtime ended the output stream while the step was running")

// endedWithItsOutput says whether a container whose output has ended is ending: a stream also ends when it breaks between two writes. It
// gives the runtime as long to say so as it has for a kill, since a busy machine answers the wait long after the output has ended.
func (e *Executor) endedWithItsOutput(ctx context.Context, id string) error {
	settle, cancel := context.WithTimeout(ctx, stopWait)
	defer cancel()
	if _, err := e.waitForExit(settle, id); err != nil {
		return errors.Join(errOutputCut, err)
	}
	return nil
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

// removeStepFiles removes the directories of files made for steps, which are directly under dir.
func removeStepFiles(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".files-") {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// Sweep kills and removes the containers and networks left by an earlier run of this Station that ended without removing them: those whose
// workspace is under workspaces, the directory this Station makes them in. It is called before the Station takes work. It returns how
// many it removed.
func (e *Executor) Sweep(ctx context.Context, workspaces string) (int, error) {
	if !filepath.IsAbs(workspaces) {
		return 0, fmt.Errorf("%w: the directory of the workspaces is an absolute path", ErrStep)
	}
	// A Station that ended mid-step left its files, a sign-in among them.
	if err := removeStepFiles(filepath.Clean(workspaces)); err != nil {
		return 0, err
	}
	list, err := e.labelled(ctx, labelWorkspace)
	if err != nil {
		return 0, err
	}
	under := filepath.Clean(workspaces) + string(filepath.Separator)
	removed := 0
	var errs []error
	ours := slices.DeleteFunc(list, func(c listed) bool { return !strings.HasPrefix(c.Labels[labelWorkspace], under) })
	for _, id := range guardsLast(ours) {
		if err := e.remove(ctx, id); err != nil && !isStatus(err, http.StatusNotFound) {
			errs = append(errs, err)
			continue
		}
		removed++
	}
	errs = append(errs, e.removeNetworks(ctx, func(w string) bool { return strings.HasPrefix(w, under) }))
	return removed, errors.Join(append(errs, e.giveBackAll(ctx, workspaces))...)
}

// Cleanup removes the containers and the network left for the step's workspace, with their volumes. Run removes its own container before it returns, so
// what is left is a container Run could not remove because its context had ended; Cleanup removes it under the caller's context, if that
// is still live.
func (e *Executor) Cleanup(ctx context.Context, s agent.Step) error {
	if err := os.RemoveAll(filesDir(s)); err != nil {
		return err
	}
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
	errs = append(errs, e.removeNetworks(ctx, func(w string) bool { return w == s.Workspace }))
	return errors.Join(append(errs, e.giveBack(ctx, s.Workspace))...)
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
	ended := e.endAll(ctx, ids)
	return errors.Join(ended, e.removeNetworks(ctx, func(w string) bool { return w == s.Workspace }), e.giveBack(ctx, s.Workspace))
}

// EndLeft ends and removes the containers and networks that were made for the workspaces under the directory given. The program that made them is gone, so
// nobody waits for how they end. It is called before this process runs any step.
func (e *Executor) EndLeft(ctx context.Context, workspaces string) error {
	list, err := e.labelled(ctx, labelWorkspace)
	if err != nil {
		return err
	}
	ours := func(w string) bool { return filepath.Dir(w) == filepath.Clean(workspaces) }
	ids := guardsLast(slices.DeleteFunc(list, func(c listed) bool { return !ours(c.Labels[labelWorkspace]) }))
	if len(ids) > 0 {
		e.cfg.Log.Warn("ending the containers of steps that an earlier run of the Station left", "containers", len(ids))
	}
	ended := e.endAll(ctx, ids)
	return errors.Join(ended, e.removeNetworks(ctx, ours))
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
	return guardsLast(list), nil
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
	for _, v := range s.Services {
		if _, _, err := splitImage(v.Image); err != nil {
			return err
		}
	}
	for _, kv := range s.Env {
		if k, _, ok := strings.Cut(kv, "="); !ok || k == "" {
			return fmt.Errorf("%w: an environment entry is not KEY=value", ErrStep)
		}
	}
	return nil
}

// filesDir is where the files of a step are while it runs: beside its workspace, so neither a cache nor an artifact of the workspace
// holds them.
func filesDir(s agent.Step) string {
	return filepath.Join(filepath.Dir(s.Workspace), ".files-"+filepath.Base(s.Workspace))
}

// placeFiles writes the step's files and gives the binds that show them to it, and how to remove them. The directory above them is the
// Station's alone; what is shown to the step is readable by whatever user its image runs as.
func placeFiles(s agent.Step) (binds []string, remove func() error, err error) {
	if len(s.Files) == 0 {
		return nil, func() error { return nil }, nil
	}
	root := filesDir(s)
	remove = func() error { return os.RemoveAll(root) }
	if err = errors.Join(remove(), os.MkdirAll(root, 0o700)); err != nil {
		return nil, remove, fmt.Errorf("container: the files of the step: %w", err)
	}
	for _, set := range s.Files {
		if !element(set.Name) {
			return nil, remove, fmt.Errorf("%w: a directory of files has a name that is not one path element", ErrStep)
		}
		dir := filepath.Join(root, set.Name)
		if err = errors.Join(os.Mkdir(dir, 0o700), showToStep(dir, 0o755)); err != nil {
			return nil, remove, fmt.Errorf("container: the files of the step: %w", err)
		}
		for name, content := range set.Files {
			if !element(name) {
				return nil, remove, fmt.Errorf("%w: a file has a name that is not one path element", ErrStep)
			}
			file := filepath.Join(dir, name)
			if err = errors.Join(os.WriteFile(file, []byte(content), 0o400), showToStep(file, 0o444)); err != nil {
				return nil, remove, fmt.Errorf("container: the files of the step: %w", err)
			}
		}
		binds = append(binds, dir+":"+agent.FilesAt+"/"+set.Name+":ro")
	}
	return binds, remove, nil
}

// showToStep lets whatever user a step's image runs as read what is bound into it; the directory above is the Station's alone.
func showToStep(name string, mode os.FileMode) error { return os.Chmod(name, mode) }

// element says the name is one path element that a bind can name.
func element(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/:\x00")
}

// noLogs is the log driver of a step's container: none, which Docker and Podman both take.
const noLogs = "none"

// fileLogs is the log driver of a service: a file beside the container, which Docker and Podman both take and can hold to a size.
const fileLogs = "json-file"

// logConfig names the driver a runtime keeps a container's output with.
type logConfig struct {
	Type   string            `json:"Type"`
	Config map[string]string `json:"Config,omitempty"`
}

// hostConfig is what a container may do on the host.
type hostConfig struct {
	Binds          []string          `json:"Binds,omitempty"`
	Memory         int64             `json:"Memory"`
	NanoCpus       int64             `json:"NanoCpus"`
	PidsLimit      int64             `json:"PidsLimit"`
	Privileged     bool              `json:"Privileged"`
	CapDrop        []string          `json:"CapDrop"`
	CapAdd         []string          `json:"CapAdd,omitempty"`
	SecurityOpt    []string          `json:"SecurityOpt"`
	ReadonlyRootfs bool              `json:"ReadonlyRootfs"`
	NetworkMode    string            `json:"NetworkMode"`
	Tmpfs          map[string]string `json:"Tmpfs"`
	LogConfig      logConfig         `json:"LogConfig"`
}

// containerBody is a container to make, as the runtime's API takes it.
type containerBody struct {
	Image      string            `json:"Image"`
	Entrypoint []string          `json:"Entrypoint,omitempty"`
	Cmd        []string          `json:"Cmd,omitempty"`
	Env        []string          `json:"Env"`
	User       string            `json:"User,omitempty"`
	WorkingDir string            `json:"WorkingDir,omitempty"`
	Labels     map[string]string `json:"Labels"`
	HostConfig hostConfig        `json:"HostConfig"`
}

// stepBody is the container of a step, on the network named, with the workspace and the step's files bound into it.
func stepBody(s agent.Step, size size, network string, binds []string) containerBody {
	return containerBody{
		Image:      s.Image,
		Entrypoint: []string{"/bin/sh", "-c", firstProcess},
		Cmd:        []string{strings.Join(s.Commands, "\n")},
		Env:        s.Env,
		WorkingDir: "/workspace",
		Labels:     map[string]string{labelWorkspace: s.Workspace},
		HostConfig: hostConfig{
			Binds:      append([]string{s.Workspace + ":/workspace:rw"}, binds...),
			Memory:     size.memory,
			NanoCpus:   size.nanoCPUs,
			PidsLimit:  pids,
			Privileged: false,
			CapDrop:    []string{"ALL"},
			// label=disable: the workspace is on the Station's home directory, which SELinux labels for the user, not for a container; the
			// old executor disabled the label for the same reason. It is the one sandbox setting that is not a restriction.
			SecurityOpt:    []string{"no-new-privileges", "label=disable"},
			ReadonlyRootfs: true,
			NetworkMode:    network,
			Tmpfs:          map[string]string{"/tmp": tmpfs},
			// The runtime keeps no copy of the output: it comes through the attached stream alone (attach). A copy would be the raw
			// output, secrets not yet masked, in the machine's journal or in a file with no limit.
			LogConfig: logConfig{Type: noLogs},
		},
	}
}

// asInstaller makes a step's container one in which a package manager works: root there, which is only the Station's own user here, with
// the few rights it needs, and a file system it may write to.
func asInstaller(body *containerBody) {
	body.User = "0:0"
	body.HostConfig.CapAdd, body.HostConfig.ReadonlyRootfs = sandbox.Capabilities(), false
}

// create makes a container and returns its id.
func (e *Executor) create(ctx context.Context, body containerBody) (string, error) {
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

// demux copies the frames of a container's attached output to stdout and stderr, and ends cleanly at the end of the stream, at a frame
// boundary. A frame is an eight-byte header, the stream (1 for standard output, 2 for standard error, 3 for an error of the runtime),
// three zero bytes and the length of the payload, then the payload. The writers take as long as they take: the runtime holds the step
// back meanwhile.
func demux(r io.Reader, stdout, stderr io.Writer) error {
	var header [8]byte
	for {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("container: reading the output: %w", err)
		}
		n := int64(binary.BigEndian.Uint32(header[4:]))
		var dst io.Writer
		switch header[0] {
		case 1:
			dst = stdout
		case 2:
			dst = stderr
		default:
			said, err := io.ReadAll(io.LimitReader(r, min(n, saidBound)))
			return errors.Join(fmt.Errorf("container: the runtime gave a frame of stream %d: %q", header[0], said), err)
		}
		if _, err := io.CopyN(dst, r, n); err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return fmt.Errorf("container: copying the output: %w", err)
		}
	}
}

// holds says whether the runtime has the image of this name at this digest.
func (e *Executor) holds(ctx context.Context, name, digest string) (bool, error) {
	err := e.call(ctx, http.MethodGet, "/images/"+url.PathEscape(name+"@"+digest)+"/json", nil, nil, nil)
	if isStatus(err, http.StatusNotFound) {
		return false, nil
	}
	return err == nil, err
}

// notPulled says which registry did not give the image and what it answered. The runtime makes its own attempts before it answers, which
// for a registry that limits pulls can take some minutes; a request is never held longer than the client's timeout.
func notPulled(image, name string, err error) error {
	registry := "docker.io"
	if host, _, cut := strings.Cut(name, "/"); cut && (strings.ContainsAny(host, ".:") || host == "localhost") {
		registry = host
	}
	var r *refusal
	if errors.As(err, &r) && (r.code == http.StatusTooManyRequests || strings.Contains(r.message, "toomanyrequests")) {
		return fmt.Errorf("%w: the registry %s refused %s: its pull limit is used up. Wait until the limit resets, name by digest an image the Station's machine already holds, or name a mirror of it: %w", ErrPull, registry, image, err)
	}
	return fmt.Errorf("%w: the registry %s did not give %s: %w", ErrPull, registry, image, err)
}

// pull asks the runtime to pull the image, reading its progress until it ends. The runtime reports a failed pull in the progress, with
// its status still 200, so each message is read for an error.
func (e *Executor) pull(ctx context.Context, name, ref string) error {
	resp, err := e.open(ctx, http.MethodPost, "/images/create", url.Values{"fromImage": {name}, "tag": {ref}}, nil)
	if err != nil {
		return err
	}
	return errors.Join(readPull(resp.Body), resp.Body.Close())
}

// readPull reads the progress of a pull to its end. A message with an error in it is the pull's failure.
func readPull(r io.Reader) error {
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
			return &refusal{http.MethodPost, "/images/create", "the pull failed", msg.Error, http.StatusOK}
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

// tarBody is a request body that is an archive, sent as it is.
type tarBody []byte

// open makes a request to the runtime and returns its answer when it is a success. The caller closes the body. A failure is the
// runtime's message, read from its answer.
func (e *Executor) open(ctx context.Context, method, path string, query url.Values, body any) (*http.Response, error) {
	return openWith(ctx, e.http, method, path, query, body)
}

// openWith is open with the client that makes the request.
func openWith(ctx context.Context, client *httpclient.Client, method, path string, query url.Values, body any) (*http.Response, error) {
	target := engine + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var rd io.Reader
	contentType := "application/json"
	if archive, ok := body.(tarBody); ok {
		rd, contentType = bytes.NewReader(archive), "application/x-tar"
	} else if body != nil {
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
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := client.Do(ctx, req)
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
