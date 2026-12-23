package flight

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/pattern"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
	"github.com/jk-magic-creations/launchway-kernel/station/mask"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// StepHandler handles the items of kind pipelines.step. It reads what to run, makes the workspace (a checkout of the Flight's commit),
// resolves the step's secrets on the Station, runs the step through the agent's step handler (pull to a digest, run, clean up), and
// reports the result to the module's route. A clone or a secret that fails is a result with a code, not an error of the handler.
type StepHandler struct {
	Git    Git
	Caller CallerOf
	// Workspaces is the directory the step's workspace is made in, named after the item; the inner handler uses the same one.
	Workspaces string
	// Objects says where the step's log and artifacts are sent; the default is the client of the item's work. A Station with none keeps
	// the log in its own file only.
	Objects ObjectsOf
	// Pacer is the beat the log of a running step is looked at on (default wait.Real()). Log is the Station's own log.
	Pacer wait.Pacer
	Log   *slog.Logger
	// LogMax is the most of a step's log the Station sends (default DefaultLogMax); Artifacts are the bounds of the sets of files it packs
	// (the defaults are DefaultArtifactFiles, DefaultArtifactFileBytes and DefaultArtifactBytes).
	LogMax int64
	// SendLimit is how long one call that sends a log or an artifact is tried again (default five minutes).
	SendLimit                                     time.Duration
	ArtifactFiles, ArtifactFileBytes, ArtifactMax int64
	// Reports bounds what is read of the test reports of a step, and ReadReport reads one (default ReadReportHere, in this process).
	Reports    ReportLimits
	ReadReport ReportReader
	reading    chan struct{}
	logDir     string
	inner      *agent.StepHandler

	mu       sync.Mutex
	prepared map[uuid.UUID]*prepared
	// live are the items whose steps run here, and busy those whose kept result is being sent; both are read and set under mu.
	live map[string]bool
	busy map[string]chan struct{}
	// worked says this run of the program has taken up a step: the logs in logDir are then not all of an earlier run.
	worked atomic.Bool
}

// prepared is a step that is about to run, with what is kept of it once it ended.
type prepared struct {
	step agent.Step
	kept *keptResult
}

// NewStepHandler returns a step handler over the executor. logDir is where the step's output is written, masked, until the server takes
// logs.
func NewStepHandler(exec agent.Executor, g Git, caller CallerOf, workspaces, logDir string) *StepHandler {
	h := &StepHandler{Git: g, Caller: caller, Workspaces: workspaces, logDir: logDir, Reports: DefaultReportLimits(), ReadReport: ReadReportHere, reading: make(chan struct{}, 1), prepared: map[uuid.UUID]*prepared{}, live: map[string]bool{}, busy: map[string]chan struct{}{}}
	h.inner = agent.NewStepHandler(exec, h.plan, workspaces, logDir)
	h.inner.Waiting = func(w agent.Work, why error) {
		h.logger().Info("a step waits for room", "item", w.Item.String(), "error", why)
	}
	h.inner.Left = func(w agent.Work, why error) {
		h.logger().Warn("something of a step that ended was not removed; it is removed when the Station starts again", "item", w.Item.String(), "error", why)
	}
	h.inner.Lost = func(w agent.Work, why error) {
		h.logger().Warn("some of the output of a step is missing from its log", "item", w.Item.String(), "error", why)
	}
	h.inner.Ran = h.keepRan
	return h
}

// The handlers are the agent's: the step handler also stops what it runs, all of it or one item's, and what an earlier run left.
var (
	_ agent.Stopper     = (*StepHandler)(nil)
	_ agent.ItemStopper = (*StepHandler)(nil)
	_ agent.Recoverer   = (*StepHandler)(nil)
	_ agent.Handler     = (*StepHandler)(nil)
	_ agent.Deliverer   = (*StepHandler)(nil)
)

// StopAll ends the containers of the steps that run, under ctx. It makes the handler a Stopper.
func (h *StepHandler) StopAll(ctx context.Context) error { return h.inner.StopAll(ctx) }

// StopItem ends the containers of one item's step. It makes the handler an ItemStopper.
func (h *StepHandler) StopItem(ctx context.Context, item uuid.UUID) error {
	return h.inner.StopItem(ctx, item)
}

// Recover ends the containers an earlier run of the program left, and removes the tar files it was killed with. It makes the handler a Recoverer.
func (h *StepHandler) Recover(ctx context.Context) error {
	if err := removeTars(h.logDir); err != nil { // it costs room on the disk, and is no reason to take no work
		h.logger().Warn("files of an earlier run of the program were not removed", "error", err)
	}
	if err := h.inner.Recover(ctx); err != nil {
		return err
	}
	// Nothing of an earlier run runs any more. Its checkouts are customers' code and its step logs what their steps wrote, and
	// a step this Station does not get again would leave its own for good. Those of a step that ended and whose result waits
	// for the server stay: Deliver, which comes next, sends from them and removes them.
	if err := removeOfItems(h.Workspaces, "", h.isKept); err != nil {
		h.logger().Warn("workspaces of an earlier run of the program were not removed: remove them by hand", "error", err)
	}
	// A Station also asks this as it stops; the logs of its own steps stay until it starts again.
	if h.worked.Load() {
		return nil
	}
	if err := removeOfItems(h.logDir, logSuffix, h.isKept); err != nil {
		h.logger().Warn("step logs of an earlier run of the program were not removed: remove them by hand", "error", err)
	}
	return nil
}

// removeOfItems removes everything in dir that is named after an item with the suffix, but for the items isHeld says are
// still needed. What else is in dir stays.
func removeOfItems(dir, suffix string, isHeld func(uuid.UUID) bool) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var failed []error
	for _, e := range entries {
		name, found := strings.CutSuffix(e.Name(), suffix)
		if id, perr := uuid.Parse(name); !found || perr != nil || id.String() != name || isHeld(id) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			failed = append(failed, nameless(err))
		}
	}
	return errors.Join(failed...)
}

// plan gives the inner handler the step this handler prepared for the item.
func (h *StepHandler) plan(w agent.Work) (agent.Step, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.prepared[w.Item]
	if p == nil {
		return agent.Step{}, errors.New("flight: no prepared step for the item")
	}
	return p.step, nil
}

func (h *StepHandler) setPrepared(item uuid.UUID, s *prepared) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s == nil {
		delete(h.prepared, item)
		return
	}
	h.prepared[item] = s
}

// Handle runs the step work the item holds.
func (h *StepHandler) Handle(ctx context.Context, w agent.Work) (res agent.Result, err error) {
	c, err := callerOf(h.Caller, w)
	if err != nil {
		return agent.Result{}, err
	}
	if err = h.begins(ctx, w.Item); err != nil {
		return agent.Result{}, err
	}
	defer h.ends(w.Item)
	if err = h.voidKept(w.Item); err != nil {
		return agent.Result{Release: true}, err
	}
	var work stepWork
	if err = readWork(ctx, c, w, "step", &work); err != nil {
		return readFailed(ctx, err)
	}
	if w.Began != nil {
		w.Began(ctx)
	}
	h.worked.Store(true)
	workspace := filepath.Join(h.Workspaces, w.Item.String())
	k := &keptResult{Item: w.Item, Fence: w.Fence, Flight: work.Flight, Step: work.Step, Artifacts: work.Artifacts, Outputs: work.Outputs, HasReports: len(work.Reports.Tests) > 0}
	isLogTaken, isHeld, isLeft := false, false, false
	defer func() { err = errors.Join(err, h.tidy(ctx, w, isHeld, isLogTaken)) }()
	step, failure := h.prepareUntilStopped(ctx, w, work, workspace)
	if failure != "" {
		k.Result = stepResult{Outcome: outcomeFailed, Code: failure}
	} else {
		var held bool
		if held, isLeft, err = h.runAndSend(ctx, c, w, work, &step, k); !held {
			return agent.Result{Started: true}, err // the lease is lost or the Station is stopping: the server is not told a result
		}
		isLogTaken = k.isLogTaken()
	}
	// A step that was never begun has nothing that runs either: a lease that cannot be renewed does not end the report. The item may be lost.
	if w.IsLost() || (w.Ended != nil && !w.Ended()) {
		return agent.Result{Started: true}, nil
	}
	k.Result.Fence = w.Fence
	if isLeft {
		isHeld = h.holdForLater(w, k)
		return agent.Result{Started: true, Reported: true}, nil
	}
	res, isHeld, err = h.reportRan(ctx, c, w, k)
	return res, err
}

// runAndSend runs the prepared step and sends what it left, but not its result. It is not held when the item was lost or the Station
// stopped meanwhile. isLeft says that something waits to be sent later, with the result.
func (h *StepHandler) runAndSend(ctx context.Context, c Caller, w agent.Work, work stepWork, step *agent.Step, k *keptResult) (held, isLeft bool, err error) {
	workspace := filepath.Join(h.Workspaces, w.Item.String())
	stream, part, held, err := h.runStep(ctx, c, w, work, step, k)
	if !held {
		if !w.IsLost() { // the Station stops: what the commands left is no result of theirs
			err = errors.Join(err, removeFile(h.keptPath(w.Item)))
		}
		return false, false, err
	}
	// Nothing of the step runs any more. The agent hears it before anything is sent, or a server that is away for longer than the lease would
	// have it end the sending and call a step lost whose result is here.
	if w.Ended != nil && !w.Ended() {
		stream.abandon(ctx)
		return false, false, nil
	}
	hide := func(why error) error { return masked(step, why) }
	// What the server cannot take now is left for later, with the result, as after a restart.
	waits, waitsForLog := k.waitsAt(w.Clock)
	isLeft = h.handOn(ctx, w, stream, k, hide, waits) || h.sendRest(ctx, w, stream, k, hide, waitsForLog)
	if isLeft {
		stream.abandon(ctx)
	}
	k.Result.Tests, k.Result.ItemTimes = h.readTests(ctx, w, workspace, work, step, part)
	h.keep(k)
	return true, isLeft, nil
}

// tidy removes what the Station has of a step once the server took its result or refused it for good, and when the item is lost. A result
// the server did not take stays: it is sent beside the claims, or when the program starts again.
func (h *StepHandler) tidy(ctx context.Context, w agent.Work, isHeld, isLogTaken bool) error {
	isLost := w.IsLost()
	if !isLost && (isHeld || ctx.Err() != nil && h.isKept(w.Item)) {
		return nil
	}
	return h.forget(w.Item, isLogTaken || isLost)
}

// voidKept removes what was kept of an item the server gives again: it does so under a higher fence, so the earlier result is void, and
// nothing of it is used again.
func (h *StepHandler) voidKept(item uuid.UUID) error {
	if !h.isKept(item) {
		return nil
	}
	h.logger().Warn("the server gave a step again whose result was still kept; that result is removed", "item", item.String())
	return h.forget(item, true)
}

// reportRan sends the result of a step of this run, for the send limit or as long as the lease lasts. isHeld says that the server did not take
// it by then and it stays to be sent later, beside the claims and not for longer than keptFor.
func (h *StepHandler) reportRan(ctx context.Context, c Caller, w agent.Work, k *keptResult) (_ agent.Result, isHeld bool, err error) {
	out := k.Result
	if err = report(ctx, c, limited(w, h.SendLimit), "step-result", out); err != nil {
		if ctx.Err() == nil && !isRefused(ctx, w, w.Item, w.Fence, err) {
			h.logger().Warn("the server did not take the result of a step: it stays on this Station's disk and is tried again", "item", w.Item.String(), "error", err)
			isHeld = h.holdForLater(w, k)
		}
		// The generic finish does not take a module's item, so whatever the agent does next, it must not try it: a lost lease leaves the
		// item to its lease, and a final answer of the server is its own decision.
		return agent.Result{Started: true, Reported: ctx.Err() == nil}, isHeld, fmt.Errorf("flight: reporting the step: %w", err)
	}
	return agent.Result{Outcome: out.Outcome, Code: out.Code, Reported: true, Digest: out.ImageDigest}, false, nil
}

// holdForLater keeps the result of a step of this run so that it is sent later, and says whether it is on the disk.
func (h *StepHandler) holdForLater(w agent.Work, k *keptResult) bool {
	k.IsNoted = true // the Station was not started again, so the log does not say it was
	h.keep(k.at(w))
	return h.isKept(k.Item)
}

// runStep runs the prepared step with its log on the way to the server, and keeps its result. It is not held when the item was lost or the
// Station stopped meanwhile. part is what a part of a divided step was given.
func (h *StepHandler) runStep(ctx context.Context, c Caller, w agent.Work, work stepWork, step *agent.Step, k *keptResult) (_ *running, part *share, held bool, err error) {
	part = h.divided(c, w, work, filepath.Join(h.Workspaces, w.Item.String()), step)
	h.setPrepared(w.Item, &prepared{step: *step, kept: k})
	defer h.setPrepared(w.Item, nil)
	stream := h.startLog(ctx, w)
	inner, herr := h.inner.Handle(ctx, w)
	if w.IsLost() || errors.Is(herr, agent.ErrStopping) || (herr != nil && ctx.Err() != nil) {
		stream.abandon(ctx)
		return stream, part, false, herr
	}
	if herr != nil {
		h.sayWhy(work, step, herr)
	}
	k.Result = resultOf(inner, herr)
	h.keep(k.at(w))
	return stream, part, true, nil
}

// keepRan keeps the result of a step as soon as its commands ended, before what is left of it is cleaned up. One that was ended because the
// Station stops or lost the item has no result of its own.
func (h *StepHandler) keepRan(w agent.Work, res agent.Result) {
	h.mu.Lock()
	p := h.prepared[w.Item]
	h.mu.Unlock()
	if p == nil || w.IsLost() || (res.Code == agent.CodeCanceled && !w.IsStopped()) {
		return
	}
	k := *p.kept
	k.Result = resultOf(res, nil)
	h.keep(k.at(w))
}

// sayWhy says in the Station's log why a step could not run, with the step's secrets masked: the result carries only a code.
func (h *StepHandler) sayWhy(work stepWork, step *agent.Step, herr error) {
	h.logger().Warn("a step could not run", "flight", work.Flight, "step", work.Step, "error", masked(step, herr))
}

// masked is an error as it may be written to a log, of the Station or of the step: with the step's secrets hidden. A step chooses the names of
// its files, so an error that names one can hold a secret. A step with more secrets than the masker takes did not run for that reason, and that
// reason, which holds none of them, is what is said.
func masked(step *agent.Step, err error) error {
	masker, merr := mask.New(step.Secrets...)
	if merr != nil {
		return merr
	}
	return masker.Hide(err)
}

// logger is the Station's log, or one that says nothing.
func (h *StepHandler) logger() *slog.Logger {
	if h.Log != nil {
		return h.Log
	}
	return slog.New(slog.DiscardHandler)
}

// objectsFor is where the item's objects go: none when the Station has no client for it. A write that is answered with a conflict is made
// once more after a renewal of the lease that worked (held.go).
func (h *StepHandler) objectsFor(w agent.Work) Objects {
	if h.Objects != nil {
		return heldBy(h.Objects(w), w)
	}
	if w.Client == nil {
		return nil
	}
	return heldBy(w.Client, w)
}

// running is the log of a step that runs, as it is sent: the stream and the end of the goroutine that sends it.
type running struct {
	*logStream
	stop context.CancelFunc
	task *spawn.Task
}

// startLog begins sending the masked log file of the step while it runs. It returns a stream that does nothing when the Station has no
// way to send.
func (h *StepHandler) startLog(ctx context.Context, w agent.Work) *running {
	obj := h.objectsFor(w)
	if obj == nil {
		return &running{}
	}
	s := newLogStream(obj, limited(w, h.SendLimit), h.logPath(w.Item), h.LogMax, h.logger())
	pacer := h.Pacer
	if pacer == nil {
		pacer = wait.Real()
	}
	rctx, cancel := context.WithCancel(ctx)
	task := spawn.Go(rctx, "log "+w.Item.String(), func(c context.Context) error {
		s.run(c, pacer)
		return nil
	})
	return &running{logStream: s, stop: cancel, task: task}
}

// abandon ends the sending of a log when the step's own context ended: nothing more is sent.
func (r *running) abandon(ctx context.Context) {
	if r.task == nil {
		return // there is no way to send, or nothing sends beside the caller
	}
	r.stop()
	if err := r.task.Wait(ctx); err != nil && ctx.Err() == nil {
		r.log.Warn("the sending of the log of a step ended with an error", "error", err)
	}
}

// packLimits are the bounds of one artifact and of one output.
func (h *StepHandler) packLimits() artifactLimits {
	return artifactLimits{files: orDefault(h.ArtifactFiles, DefaultArtifactFiles), fileBytes: orDefault(h.ArtifactFileBytes, DefaultArtifactFileBytes), bytes: orDefault(h.ArtifactMax, DefaultArtifactBytes)}
}

// handOn sends the outputs of a step that ended well. One that cannot be handed on makes the step a failed one, and its log says which and why:
// the steps that need it would fail for it later and not know the reason. It comes before the log is ended. hide makes an error fit to be written.
// One that could not be sent for a failure waits says is left as not handed on, and it answers true.
func (h *StepHandler) handOn(ctx context.Context, w agent.Work, stream *running, k *keptResult, hide func(error) error, waits func(error) bool) bool {
	out := &k.Result
	if k.IsHandedOn || out.Outcome != outcomeSucceeded || out.Idle || len(k.Outputs) == 0 {
		return false
	}
	code, failed, why := stepOutputNotKept, k.Outputs[0].Name, errors.New("the Station has no way to send it")
	if stream.logStream != nil {
		out.Outputs, code, failed, why = sendOutputs(ctx, stream.obj, limited(w, h.SendLimit), filepath.Join(h.Workspaces, k.Item.String()), h.logDir, k.Outputs, h.packLimits())
	}
	if code != "" && ctx.Err() != nil {
		return false // the Station stops: they are sent at its next start
	}
	if code == stepOutputNotKept && stream.logStream != nil && waits(why) {
		h.logger().Warn("an output of the step was not sent", "item", k.Item.String(), "output", failed, "error", hide(why))
		return true
	}
	if code != "" {
		why = hide(why)
		h.logger().Warn("an output of the step was not handed on", "item", k.Item.String(), "output", failed, "code", code, "error", why)
		if err := addNote(h.logPath(k.Item), "the step failed: its output "+failed+" was not handed on", why); err != nil {
			h.logger().Warn("the log of the step does not say why its output was not handed on", "error", err)
		}
		out.Outcome, out.Code, out.Output, out.Outputs = outcomeFailed, code, failed, nil
	}
	k.IsHandedOn = true
	h.keep(k)
	return false
}

// addNote writes a line of the Station's own, with the reason, at the end of the log of a step that has ended, as the lines at its start are written.
func addNote(file, note string, why error) (err error) {
	root, err := os.OpenRoot(filepath.Dir(file))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	f, err := root.OpenFile(filepath.Base(file), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if _, err = f.WriteString("\n"); err != nil { // the last line of the step may have no end
		return err
	}
	slog.New(slog.NewTextHandler(f, nil)).Error(note, "reason", why)
	return nil
}

func orDefault(v, def int64) int64 {
	if v <= 0 {
		return def
	}
	return v
}

// prepareUntilStopped is prepare, ended at once when the server asks for the step to be stopped: nothing of the step runs yet.
func (h *StepHandler) prepareUntilStopped(ctx context.Context, w agent.Work, work stepWork, workspace string) (agent.Step, string) {
	stopping, end := agent.UntilStopped(ctx, w)
	defer end()
	step, failure := h.prepare(stopping, w, work, workspace)
	if w.IsStopped() {
		return agent.Step{}, stepCanceled
	}
	return step, failure
}

// digestPattern is the form of an image digest the module takes.
var digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// envName is the form of the name of an environment variable of a step.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,254}$`)

// prepare makes the step to run: the checkout, the environment and the secrets resolved into it. It returns a failure code instead when
// the step cannot be made, and nothing has been started then.
func (h *StepHandler) prepare(ctx context.Context, w agent.Work, work stepWork, workspace string) (agent.Step, string) {
	if strings.TrimSpace(work.Run) == "" || work.Image.Ref == "" {
		return agent.Step{}, stepCouldNotRun
	}
	run := secrets.Request{Repository: repositoryName(work.RepositoryURL), Event: work.Event}
	if work.RefKind == "branch" {
		run.Branch = strings.TrimPrefix(work.Ref, "refs/heads/") // the full name of the ref, as a rule of the ceiling names a branch
	}
	step := agent.Step{Strict: work.Strict, Image: work.Image.Ref, Commands: []string{work.Run}, Timeout: time.Duration(work.TimeoutSeconds) * time.Second, LogMax: orDefault(h.LogMax, DefaultLogMax),
		Notes: withheldNotes(work), Size: agent.Size(work.Resources)}
	var ok bool
	if step.Env, ok = environment(work.Env); !ok {
		return agent.Step{}, stepCouldNotRun
	}
	if step.Services, ok = servicesOf(work.Services); !ok {
		return agent.Step{}, stepCouldNotRun
	}
	for _, s := range work.Secrets {
		// The second line behind the server: a secret is resolved only for a step whose full ref is one the secret may be used on.
		if !refAllowed(work.Ref, work.RefKind, s.Refs) {
			return agent.Step{}, stepSecretUnavailable
		}
		grant, ok := secret(ctx, w, s, run)
		if !ok || !envName.MatchString(s.Name) {
			return agent.Step{}, stepSecretUnavailable
		}
		if grant.Files != nil {
			// A store that makes files (ecr): the variable names the directory they are in.
			step.Files = append(step.Files, agent.StepFiles{Name: s.Name, Files: grant.Files})
			step.Env = append(step.Env, s.Name+"="+path.Join(agent.FilesAt, s.Name))
			step.Secrets = append(step.Secrets, grant.Masks...)
			continue
		}
		step.Env = append(step.Env, s.Name+"="+grant.Value)
		step.Secrets = append(step.Secrets, grant.Value)
	}
	committed, code := h.checkout(ctx, work, workspace, run)
	if code != "" {
		return agent.Step{}, code
	}
	step.Env = append(step.Env, commitTime(committed, work.Env)...)
	if len(work.Inputs) > 0 {
		if err := h.fetchInputs(ctx, w, work, workspace); err != nil {
			h.logger().Warn("a step does not start without the files of the steps it needs", "flight", work.Flight, "step", work.Step, "error", masked(&step, err))
			return agent.Step{}, stepInputUnavailable
		}
	}
	return step, ""
}

// fetchInputs puts what the steps before handed on into the workspace.
func (h *StepHandler) fetchInputs(ctx context.Context, w agent.Work, work stepWork, workspace string) error {
	c, err := callerOf(h.Caller, w)
	if err != nil {
		return err
	}
	return placeInputs(ctx, c, limited(w, h.SendLimit), workspace, h.logDir, work.Inputs)
}

// environment is the variables of a step or a service as NAME=value; ok is false for one that cannot be a variable.
func environment(env []envWork) (out []string, ok bool) {
	for _, e := range env {
		if !envName.MatchString(e.Name) || strings.ContainsRune(e.Value, 0) {
			return nil, false
		}
		out = append(out, e.Name+"="+e.Value)
	}
	return out, true
}

// serviceName is the form of a service's name, which becomes part of the name of a container.
var serviceName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)

// servicesOf are the services to start beside the step; ok is false when one is not well formed, so that no step runs without a service it
// asked for.
func servicesOf(work []serviceWork) (out []agent.Service, ok bool) {
	for _, w := range work {
		env, fine := environment(w.Env)
		if !fine || !serviceName.MatchString(w.Name) || w.Image == "" || w.MemoryBytes < 0 || w.CPUMillis < 0 {
			return nil, false
		}
		s := agent.Service{Name: w.Name, Image: w.Image, Env: env, Command: w.Command, CPUMillis: w.CPUMillis, MemoryBytes: w.MemoryBytes}
		if w.Ready != nil {
			if s.Ready = readyOf(*w.Ready); s.Ready == nil {
				return nil, false
			}
		}
		out = append(out, s)
	}
	return out, true
}

// readyOf is the check of a service, nil for one the Station does not know or that lacks what it checks.
func readyOf(r readyWork) *agent.Ready {
	out := &agent.Ready{Every: time.Duration(r.EverySeconds) * time.Second, Within: time.Duration(r.WithinSeconds) * time.Second}
	switch {
	case r.Kind == "run" && r.Run != "":
		out.Run = r.Run
	case r.Kind == "tcp" && r.Port > 0:
		out.TCP = r.Port
	case r.Kind == "http" && r.Port > 0:
		out.HTTP, out.Path = r.Port, r.Path
	default:
		return nil
	}
	return out
}

// refAllowed says whether a secret may be used at the ref: the step has a full ref that is not a commit, and one of the secret's patterns
// matches the whole of it, a star standing for any characters inside one name of the ref and never across a slash. A step with no ref, a
// commit, or a secret with no pattern is refused: nothing the server did not say is allowed.
func refAllowed(ref, kind string, patterns []string) bool {
	if ref == "" || kind == "commit" || kind == "" {
		return false
	}
	for _, p := range patterns {
		if pattern.Scope(p, ref) {
			return true
		}
	}
	return false
}

// noteBound is the longest note the Station writes in the log, and a line holds no control character, so the server cannot shape the log.
const noteBound = 400

// withheldNotes are the lines for the head of the step's log that say what the server withheld and what to grant: names, never values.
func withheldNotes(w stepWork) []string {
	var out []string
	if w.SecretsWithheld != "" {
		out = append(out, fmt.Sprintf("secrets withheld by the server (%s): %d", oneLine(w.SecretsWithheld), len(w.Withheld)))
		for _, s := range w.Withheld {
			out = append(out, "  "+oneLine(s.Name)+" from "+oneLine(s.Store)+"/"+oneLine(s.Key))
		}
		if w.GrantHint != "" {
			out = append(out, "to grant: "+oneLine(w.GrantHint))
		}
	}
	if w.CredentialWithheld != "" {
		out = append(out, "clone credential withheld by the server ("+oneLine(w.CredentialWithheld)+"): the clone ran with none")
	}
	return out
}

// oneLine is the text on one line with no control character, cut at noteBound.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	if len(s) > noteBound {
		s = s[:noteBound]
		for !utf8.ValidString(s) { // the cut may fall inside a character: drop its start
			s = s[:len(s)-1]
		}
	}
	return s
}

// secret resolves one reference of the step through the Station's layer, as a value of its environment.
func secret(ctx context.Context, w agent.Work, s secretWork, run secrets.Request) (secrets.Grant, bool) {
	if w.Secrets == nil {
		return secrets.Grant{}, false
	}
	run.Ref = secrets.Ref{Store: s.Store, Key: s.Key, Field: s.Field}
	run.Use = secrets.UseEnv
	grant, err := w.Secrets.Resolve(ctx, run)
	if err != nil {
		return secrets.Grant{}, false
	}
	return grant, true
}

// commitTime is the variables that say when the commit of the checkout was made, in words and in the number that build tools read for a build
// that gives the same bytes each time. A step without a checkout has none, and what the file writes itself stays.
func commitTime(at time.Time, written []envWork) []string {
	if at.IsZero() {
		return nil
	}
	out := []string{"LAUNCHWAY_COMMIT_TIME=" + at.Format(time.RFC3339)}
	if slices.ContainsFunc(written, func(e envWork) bool { return e.Name == "SOURCE_DATE_EPOCH" }) {
		return out
	}
	return append(out, "SOURCE_DATE_EPOCH="+strconv.FormatInt(at.Unix(), 10))
}

// checkout makes the workspace: a clone of the Flight's commit when the step asks for one, and then it says when the commit was made; an
// empty directory when it does not.
func (h *StepHandler) checkout(ctx context.Context, work stepWork, workspace string, run secrets.Request) (committed time.Time, code string) {
	if !work.Checkout.Enabled {
		if os.MkdirAll(workspace, 0o700) != nil {
			return committed, stepCouldNotRun
		}
		return committed, ""
	}
	auth, err := authOf(work.Credential, work.CloneToken, work.RepositoryURL, run)
	if err != nil {
		return committed, stepCouldNotRun
	}
	// What an earlier try of this item left is not a checkout of this one.
	if os.RemoveAll(workspace) != nil {
		return committed, stepCouldNotRun
	}
	history := git.HistoryShallow
	if work.Checkout.Depth == 0 {
		history = git.HistoryFull
	}
	src := git.Source{URL: work.RepositoryURL, Ref: work.Commit, Auth: auth}
	co := git.Checkout{History: history, Sparse: work.Checkout.Sparse, Submodules: work.Checkout.Submodules != "off", LargeFiles: work.Checkout.LargeFiles, CommittedAt: &committed}
	if _, err = h.Git.Clone(ctx, src, workspace, co); err != nil {
		code = stepCouldNotRun
		switch {
		case git.Refused(err):
			code = stepRefused
		case git.Unreachable(err):
			code = stepUnreachable
		}
		if ctx.Err() == nil {
			h.logger().Warn("the Station could not read the repository", "flight", work.Flight, "step", work.Step, "reason", code)
		}
		return committed, code
	}
	return committed, ""
}

// resultOf is the module's result for what the agent's step handler gave: the outcome, the code the module knows, the exit status and the
// digest of the image.
func resultOf(r agent.Result, err error) stepResult {
	if err != nil && !errors.Is(err, agent.ErrBegun) {
		return stepResult{Outcome: outcomeFailed, Code: stepCouldNotRun}
	}
	out := stepResult{}
	if digestPattern.MatchString(r.Digest) {
		out.ImageDigest = r.Digest
	}
	if err != nil {
		// The commands had begun and nobody knows how they ended: it is not said that they did not run, which would have them repeated.
		out.Outcome, out.Code = outcomeFailed, stepOther
		return out
	}
	switch {
	case r.Outcome == outcomeSucceeded && r.Code == "exit_0" && digestPattern.MatchString(r.Digest):
		out.Outcome, out.Code = outcomeSucceeded, stepOK
	case r.Outcome == outcomeSucceeded && r.Code == agent.CodeNothing && digestPattern.MatchString(r.Digest):
		out.Outcome, out.Code, out.Idle = outcomeSucceeded, stepOK, true
	case r.Code == stepListFailed, r.Code == stepListTooLong, r.Code == stepListEmpty, r.Code == stepListDiffers:
		out.Outcome, out.Code = outcomeFailed, r.Code
	case r.Code == agent.CodeCanceled:
		out.Outcome, out.Code, out.ExitCode = outcomeFailed, stepCanceled, r.Exit
	case r.Code == "timed_out":
		out.Outcome, out.Code, out.ExitCode = outcomeFailed, stepTimeout, r.Exit
	default:
		out.Outcome, out.Code, out.ExitCode = outcomeFailed, stepOther, scriptExit(r.Code)
		if out.ExitCode != nil {
			out.Code = stepScriptExit
		}
	}
	return out
}

// scriptExit is the exit status of commands that failed, when the code of the agent's result names one.
func scriptExit(code string) *int {
	status, is := strings.CutPrefix(code, "exit_")
	n, err := strconv.Atoi(status)
	if !is || err != nil || n <= 0 || n > 255 {
		return nil
	}
	return &n
}

// readLimit is how long the read of an item's work is sent again while the server answers that it cannot serve it now.
const readLimit = 2 * time.Minute

// readWork reads the work of an item. A server that answers 503 has begun nothing (it waits for its Git server, say, or it is stopping), so the
// read is sent again through the item's retry, for readLimit and until the Station stops. Every other failure ends the read: one that was not
// answered may have begun the step.
func readWork(ctx context.Context, c Caller, w agent.Work, part string, out any) error {
	read := func(ctx context.Context) error { return call(ctx, c, w.Item, part, fenceBody{Fence: w.Fence}, out) }
	if w.Retry == nil {
		return read(ctx)
	}
	var last error
	again := func(ctx context.Context) error {
		if last = read(ctx); errors.Is(last, client.ErrUnavailable) && !closed(w.Stopping) {
			return last
		}
		return nil
	}
	waiting, cancel := context.WithTimeout(ctx, readLimit)
	defer cancel()
	if err := w.Retry(waiting, "the work of the item to be read", again); err != nil {
		return err
	}
	return last
}

// closed says whether a channel that may be nil was closed.
func closed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// readFailed is the result of a read of an item's work that failed. A server that refused the read knows what it decided, and nothing is
// written. One that could not serve it, or could not be reached, gets the item back: it takes it back unless the read did arrive and begun
// the step, and then hears that nothing of it runs here (agent.handBack).
func readFailed(ctx context.Context, err error) (agent.Result, error) {
	var answer *client.Error
	if errors.As(err, &answer) && !client.MayTryAgain(err) {
		return agent.Result{Reported: true}, fmt.Errorf("flight: reading the step work: %w", err)
	}
	if ctx.Err() != nil {
		// The lease is lost or the Station is stopping: the request may have been heard and begun the step, which the server refuses to
		// take back, so nothing is asked of it; the item is left to its lease.
		return agent.Result{Started: true}, fmt.Errorf("flight: reading the step work: %w", err)
	}
	return agent.Result{Release: true}, fmt.Errorf("flight: reading the step work: %w", err)
}
