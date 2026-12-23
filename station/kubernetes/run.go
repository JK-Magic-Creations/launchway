package kubernetes

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	utilexec "k8s.io/client-go/util/exec"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/sandbox"
)

// oomStatus is the exit status of a process the kernel killed for memory, or that was killed with SIGKILL.
const oomStatus = 137

// Bounds of the workspace's copy back and of the signals of a stop: a step that was stopped gets less time, as the run is going away.
const (
	copyBack        = 10 * time.Minute
	copyBackStopped = 30 * time.Second
	signalWithin    = 15 * time.Second
)

// Run runs the step in a pod of its own and returns when the pod has ended and been removed. The pod's lifetime is the step's: the step's
// context ends at the step's timeout, at a Cancel, or when ctx ends. A step that is stopped is asked to end with TERM, and killed with KILL
// after the stop grace; its pod is removed under ctx before Run returns. When ctx has ended by then, the removal fails, which the Station's
// log says, and Cleanup removes the pod later.
func (e *Executor) Run(ctx context.Context, stdout, stderr io.Writer, s agent.Step) (out agent.Outcome, err error) {
	if cerr := checkStep(s); cerr != nil {
		return out, cerr
	}
	limit := e.cfg.MaxTimeout
	if s.Timeout > 0 {
		limit = min(s.Timeout, limit)
	}
	if aerr := e.most.Admit(s); aerr != nil {
		return out, aerr
	}
	// sctx is the step's own context, which Cancel ends. The step's timeout starts only when its pod runs and its services are ready (rctx
	// below): the wait for a node with room is not the step's time.
	sctx, stop := context.WithCancel(ctx)
	defer stop()
	name, err := newPodName()
	if err != nil {
		return out, err
	}
	st := e.track(stop, name)
	defer e.untrack(st)
	endWatch := e.watchStop(sctx, s, st)
	defer endWatch()
	if reason := e.cancelled(st); reason != "" {
		return out, fmt.Errorf("%w: %s", ErrCancelled, reason)
	}
	// The limits and the pod are checked and made under the step's context, so a step whose Cancel comes first makes no pod.
	made, merr := e.makePod(sctx, s, st, name)
	if merr != nil {
		return e.stoppedBeforeStart(ctx, sctx, st, out, merr)
	}
	defer func() {
		// How the step ended does not depend on this: what is left is removed by Cleanup, or by the reaper.
		if derr := e.deletePod(ctx, name, made.UID); derr != nil {
			e.log.Warn("the pod of a step was not removed", "pod", name, "error", derr)
		}
	}()

	if werr := e.keptAsAsked(st, made); werr != nil {
		return out, werr
	}

	// A step stopped before its script runs has no output and no exit status: it ends as a timeout, or as cancelled.
	if werr := e.waitRunning(sctx, name, s.RoomLeft, st.installer); werr != nil {
		return e.stoppedBeforeStart(ctx, sctx, st, out, werr)
	}
	beside := beside{e: e, pod: name}
	if werr := agent.AwaitServices(sctx, stderr, s.Services, beside); werr != nil {
		return e.stoppedBeforeStart(ctx, sctx, st, out, werr)
	}
	rctx, cancel := context.WithTimeout(sctx, limit)
	defer cancel()
	if cerr := e.copyIn(rctx, name, s); cerr != nil {
		return e.stoppedBeforeStart(ctx, rctx, st, out, cerr)
	}
	code, stopped, err := e.execute(ctx, rctx, name, stdout, stderr)
	if out, err = e.settle(ctx, name, s, st, stderr, code, stopped, err); err != nil {
		// The script had begun, so whatever went wrong since, this is not a step that could not run.
		return out, fmt.Errorf("%w: %w", agent.ErrBegun, err)
	}
	return out, agent.SayAfter(ctx, stderr, s.Services, beside, out)
}

// makePod holds the step's pod to the namespace's limits and makes it. Where the pod of a step that was to have users of its own is
// refused for another reason than a full quota, the cluster is asked again: what the namespace admits may have changed since the
// Station started. If it cannot now, the step runs strict.
func (e *Executor) makePod(ctx context.Context, s agent.Step, st *stepRun, name string) (*corev1.Pod, error) {
	if s.Strict == "" {
		e.askIfDue(ctx)
	}
	made, err := e.createPod(ctx, s, st, name)
	if err == nil || !st.installer || !admissionRefused(err) {
		return made, err
	}
	e.learnUsers(ctx)
	if installs, why := e.users(); !installs {
		e.log.Warn("steps run strict and cannot install packages", "why", why)
		return e.createPod(ctx, s, st, name)
	}
	return nil, err
}

func (e *Executor) createPod(ctx context.Context, s agent.Step, st *stepRun, name string) (*corev1.Pod, error) {
	pod := e.podFor(s, name)
	st.installer = pod.Spec.HostUsers != nil && !*pod.Spec.HostUsers
	if err := e.checkLimits(ctx, pod); err != nil {
		return nil, err
	}
	return e.create(ctx, pod)
}

// settle is the outcome of a step whose script ran: what it exited with, whether the executor stopped it, and whether the kernel killed it
// for memory. What the step was told decides its outcome: a Cancel, or the step's end. A step that was stopped is never a success, whatever
// its exit status says; one that had ended before it was asked to is not stopped.
func (e *Executor) settle(ctx context.Context, name string, s agent.Step, st *stepRun, stderr io.Writer, code int, stopped bool, err error) (agent.Outcome, error) {
	var out agent.Outcome
	canceled := e.cancelled(st) != ""
	// A step that was killed while its Cancel was under way (its pod removed) was stopped, though this run did not ask it to end.
	stopped = stopped || canceled && (err != nil || code == oomStatus)
	canceled = canceled && stopped
	timedOut := stopped && !canceled
	// The container's recorded state is read on both paths: a stream that broke after the kernel killed the step is still a kill for memory.
	oom, note := e.killedForMemory(ctx, name)
	oom = oom && !timedOut && !canceled
	if err != nil {
		if !oom {
			return out, err
		}
		code = oomStatus
	}
	out.Exit, out.Canceled, out.TimedOut, out.OOM = code, canceled, timedOut, oom
	if err := e.handBack(ctx, name, s, stderr, code, stopped); err != nil {
		return out, err
	}
	if oom {
		e.say(stderr, note)
	}
	if code != 0 && !st.installer {
		// Without this a package manager's "read-only file system" tells a person nothing.
		_, why := e.users()
		e.say(stderr, strings.TrimSuffix(sandbox.StrictNote(cmp.Or(s.Strict, why, notGiven)), "\n"))
	}
	return out, nil
}

// handBack copies the workspace the step left back to the Station, and writes a note when the files cannot be copied for a step that failed
// or was stopped. The error of a copy back is the step's own error when the step succeeded.
func (e *Executor) handBack(ctx context.Context, name string, s agent.Step, stderr io.Writer, code int, stopped bool) error {
	backWithin := copyBack
	if stopped {
		backWithin = copyBackStopped
	}
	back, backCancel := context.WithTimeout(ctx, backWithin)
	defer backCancel()
	if cerr := e.receiveWorkspace(back, name, s.Workspace); cerr != nil {
		if code == 0 && !stopped {
			return cerr
		}
		// The step failed or was stopped already: the files that could not be copied back are a note, and the cause is logged.
		e.log.Warn("copying the workspace back from a step's pod", "pod", name, "error", cerr)
		e.say(stderr, "the workspace could not be copied back from the pod; files this step left may be missing")
	}
	return nil
}

// stoppedBeforeStart is the outcome of a step whose wait or copy ended because its context did: a Cancel is an error, as the step never
// started, and a timeout is an outcome. A failure of the caller's own context is returned as it is.
func (e *Executor) stoppedBeforeStart(ctx, rctx context.Context, st *stepRun, out agent.Outcome, err error) (agent.Outcome, error) {
	if rctx.Err() == nil || ctx.Err() != nil {
		return out, err
	}
	if reason := e.cancelled(st); reason != "" {
		return out, fmt.Errorf("%w: %s", ErrCancelled, reason)
	}
	out.Exit, out.TimedOut = agent.NoExit, true
	return out, nil
}

// execute runs the step's script in the step container and returns its exit status. The exec runs as a task of its own, so that a stop
// can outlive the step's context: when rctx ends first, the script is asked to stop with TERM, then killed with KILL after the stop grace,
// and stopped is then true, unless the script had ended before the TERM reached it. A stream that failed without an exit status is an error.
func (e *Executor) execute(ctx, rctx context.Context, pod string, stdout, stderr io.Writer) (code int, stopped bool, err error) {
	var mu sync.Mutex
	lo, le := &lockedWriter{mu: &mu, w: stdout}, &lockedWriter{mu: &mu, w: stderr}
	cmd := []string{"sh", "-c", stepShell}
	streamCtx, stop := context.WithCancel(ctx)
	stream := spawn.Go(streamCtx, "step output", func(c context.Context) error {
		return e.exec(c, pod, stepContainer, cmd, nil, lo, le)
	})
	// Whatever way execute returns, the stream is cancelled and waited for before it does (for at most the stop grace, and not past ctx):
	// the writers are the caller's, which closes them after Run, so a stream that outlives the wait has its late writes dropped.
	defer func() {
		stop()
		if _, ended, aerr := awaitEnd(ctx, stream, e.stopGrace); !ended {
			e.log.Warn("a step's output stream did not end when the step did; its late writes are dropped")
		} else if aerr != nil && !errors.Is(aerr, context.Canceled) {
			e.log.Debug("a step's output stream ended with an error", "error", aerr)
		}
	}()
	if ended, werr := endedBefore(rctx, stream); ended {
		// It ended before it was asked to: what it ended with is its own result, whatever was asked for meanwhile.
		code, err = exitStatus(werr)
		return code, false, err
	}
	asked := e.signal(ctx, pod, "TERM")
	if code, ok, err := awaitEnd(ctx, stream, e.stopGrace); ok {
		return code, asked, err
	}
	e.signal(ctx, pod, "KILL")
	if code, ok, err := awaitEnd(ctx, stream, e.stopGrace); ok {
		return code, true, err
	}
	// The stream is cancelled, which ends the exec; a stream that still does not end is left to end with the cancel.
	stop()
	if code, ok, err := awaitEnd(ctx, stream, e.stopGrace); ok {
		return code, true, err
	}
	return agent.NoExit, true, nil
}

// endedBefore waits for the stream task or for the context, whichever ends first. It reports whether the task ended, and the task's error.
// A wait that returns the context's own error did not see the task end: the context ended first. An exec that fails with the same error
// as the context at the same moment is read as the context's end, and the stop that follows ends it.
func endedBefore(ctx context.Context, stream *spawn.Task) (bool, error) {
	werr := stream.Wait(ctx)
	if ctx.Err() != nil && werr != nil && errors.Is(werr, ctx.Err()) {
		return false, nil
	}
	return true, werr
}

// awaitEnd waits for the stream task to end, for at most d. ok is false when it did not end in time.
func awaitEnd(ctx context.Context, stream *spawn.Task, d time.Duration) (int, bool, error) {
	wctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	ended, werr := endedBefore(wctx, stream)
	if !ended {
		return 0, false, nil
	}
	code, err := exitStatus(werr)
	return code, true, err
}

// exitStatus is the exit status of an exec that ended: 0 for success, the status of an exit error, and an error for anything else.
func exitStatus(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var ee utilexec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitStatus(), nil
	}
	return -1, err
}

// stepShell is the first process of the step's exec, and the leader of its process group: it runs the step's script in a process of its own and
// passes its exit status on. The exec ends with it and the pod soon after, so once it had the TERM of a stop it waits until no other process
// of the group is left: a tool that cleans up after the TERM outlives the shell that started it. Processes that have ended and were not yet
// collected (Z) do not count. A step that ends by itself waits for nothing it left behind.
const stepShell = `echo $$ > ` + stepDir + `/pid; cd ` + workspaceDir + `; . ` + stepDir + `/env
LAUNCHWAY_STOPPING=; LAUNCHWAY_EXIT=143; trap 'LAUNCHWAY_STOPPING=1' TERM
[ -n "$LAUNCHWAY_STOPPING" ] || { sh -e ` + stepDir + `/script; LAUNCHWAY_EXIT=$?; }
launchway_others() {
	for LAUNCHWAY_STAT in /proc/[0-9]*/stat; do
		[ "$LAUNCHWAY_STAT" != "/proc/$$/stat" ] || continue
		{ read -r LAUNCHWAY_LINE < "$LAUNCHWAY_STAT"; } 2>/dev/null || continue
		set -- ${LAUNCHWAY_LINE##*) }
		[ "$3" != "$$" ] || [ "$1" = Z ] || return 0
	done
	return 1
}
while [ -n "$LAUNCHWAY_STOPPING" ] && launchway_others; do sleep 0.2 2>/dev/null || sleep 1 2>/dev/null || break; done
exit $LAUNCHWAY_EXIT`

// nobodyLeft is the exit status of a signal's command when the step had ended by itself.
const nobodyLeft = 3

// signal sends TERM or KILL to the step's process group. The request runs under the step's context for at most signalWithin, so a stop that
// starts when the step's context has ended cannot be made. It is false when the step had ended before the signal could reach it. A request
// that failed is told in the Station's log: the step may then not have been asked.
func (e *Executor) signal(ctx context.Context, pod, sig string) (asked bool) {
	sctx, cancel := context.WithTimeout(ctx, signalWithin)
	defer cancel()
	cmd := fmt.Sprintf(`p=$(cat %[1]s/pid 2>/dev/null) || exit %[3]d; kill -%[2]s -"$p" || { kill -0 -"$p" 2>/dev/null && exit 4; exit %[3]d; }`, stepDir, sig, nobodyLeft)
	var said bytes.Buffer
	err := e.exec(sctx, pod, stepContainer, []string{"sh", "-c", cmd}, nil, io.Discard, &said)
	if code, serr := exitStatus(err); serr == nil && code == nobodyLeft {
		return false
	}
	if err != nil {
		e.log.Warn("a step could not be asked to end; it is killed when its time to end is over", "pod", pod, "signal", sig, "error", err, "said", strings.TrimSpace(said.String()))
	}
	return true
}

// copyIn fills the pod: the step's environment, script and home directory in the shared volumes, then the workspace.
func (e *Executor) copyIn(ctx context.Context, pod string, s agent.Step) error {
	env, err := envFile(s.Env)
	if err != nil {
		return err
	}
	stepFiles := []tarEntry{
		{name: "step/", dir: true},
		{name: "step/env", data: []byte(env)},
		{name: "step/script", data: []byte(strings.Join(s.Commands, "\n") + "\n")},
	}
	if err := e.upload(ctx, pod, "/launchway", stepFiles); err != nil {
		return err
	}
	if err := e.upload(ctx, pod, homeVolume, []tarEntry{{name: "user/", dir: true}}); err != nil {
		return err
	}
	return e.sendWorkspace(ctx, pod, s.Workspace)
}

// upload writes small entries into dir in the pod, through the helper container.
func (e *Executor) upload(ctx context.Context, pod, dir string, entries []tarEntry) error {
	var buf bytes.Buffer
	if err := writeEntries(&buf, entries); err != nil {
		return err
	}
	var stderr bytes.Buffer
	if err := e.exec(ctx, pod, helperContainer, []string{"tar", "xf", "-", "-C", dir}, &buf, io.Discard, &stderr); err != nil {
		return fmt.Errorf("kubernetes: copying files into the pod: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// sendWorkspace copies the Station's workspace into the pod's, through the helper container, as a tar stream. A workspace that a copy back
// left missing, by a stop between its two renames, is repaired first, so the step starts from the last whole tree.
func (e *Executor) sendWorkspace(ctx context.Context, pod, workspace string) error {
	// Only the start of an attempt sweeps. A copy back that outlives its lease still runs after a stop, and a sweep there could remove the
	// staging directory of a new attempt, or put back the set-aside tree that attempt is replacing.
	if err := sweepTree(workspace); err != nil {
		return err
	}
	pr, pw := io.Pipe()
	writer := spawn.Go(ctx, "send the workspace", func(context.Context) error {
		if err := writeTree(pw, workspace); err != nil {
			_ = pw.CloseWithError(err)
			return err
		}
		return pw.Close()
	})
	var stderr bytes.Buffer
	err := e.exec(ctx, pod, helperContainer, []string{"tar", "xf", "-", "-C", workspaceDir}, pr, io.Discard, &stderr)
	// The helper may stop reading before the stream's end: the writer then fails with a closed pipe, which is not an error here.
	if cerr := pr.Close(); cerr != nil {
		return cerr
	}
	werr := writer.Wait(ctx)
	if err == nil && errors.Is(werr, io.ErrClosedPipe) {
		werr = nil
	}
	if err != nil {
		return fmt.Errorf("kubernetes: copying the workspace into the pod: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return werr
}

// receiveWorkspace copies the pod's workspace back over the Station's, through the helper container, as a tar stream. The stream is
// extracted into a staging directory, and the Station's workspace is replaced only when the stream and the exec both ended in success: a
// copy that fails, or is over a limit, leaves the workspace as it was.
func (e *Executor) receiveWorkspace(ctx context.Context, pod, workspace string) error {
	staged, err := stageTree(workspace)
	if err != nil {
		return err
	}
	lim := copyLimits{archive: e.cfg.MaxArchiveBytes, extracted: e.cfg.MaxExtractedBytes, entries: e.cfg.MaxEntries}
	pr, pw := io.Pipe()
	extracted := make(chan struct{})
	reader := spawn.Go(ctx, "receive the workspace", func(tctx context.Context) error {
		defer close(extracted)
		if xerr := extractTar(tctx, staged, pr, lim); xerr != nil {
			_ = pr.CloseWithError(xerr)
			return xerr
		}
		// Whatever follows the archive's end is read and dropped, so that the helper's stream finishes.
		_, drainErr := io.Copy(io.Discard, pr)
		return drainErr
	})
	var stderr bytes.Buffer
	err = e.exec(ctx, pod, helperContainer, []string{"tar", "cf", "-", "-C", workspaceDir, "."}, nil, pw, &stderr)
	_ = pw.CloseWithError(err)
	// The extractor is waited for before anything is removed, whatever ended the wait of the task: it is writing into the staging directory
	// until it ends. It ends at once, as the pipe is closed and it checks its context at each entry.
	<-extracted
	rerr := reader.Wait(ctx)
	// A copy that stopped at a limit fails the exec as well, as its reader closed the pipe: the limit is the cause, and is reported.
	switch {
	case errors.Is(rerr, ErrWorkspaceTooLarge):
		return errors.Join(rerr, os.RemoveAll(staged))
	case err != nil:
		return errors.Join(fmt.Errorf("kubernetes: copying the workspace out of the pod: %w: %s", err, strings.TrimSpace(stderr.String())), os.RemoveAll(staged))
	case rerr != nil:
		return errors.Join(rerr, os.RemoveAll(staged))
	}
	return publishTree(staged, workspace)
}
