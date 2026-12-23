package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// lastWords is how long a client is given to take why its command was ended, before its channel is closed.
const lastWords = time.Second

// SSHRequest is one Git command that arrived over a secure shell connection whose caller has been checked: the service, the
// repository by the provisional ids the door's decision replaces, the client's address, and the three streams of the command. The
// streams are those of the channel; Interrupt ends a read of In and a write of Out that are blocked on a client that has gone quiet,
// and is called when the request's time ends.
type SSHRequest struct {
	// Service is "git-upload-pack" (a fetch) or "git-receive-pack" (a push).
	Service string
	// Organization and Repository are the provisional ids of the address; the Authorizer's decision names the real ones.
	Organization, Repository uuid.UUID
	// Client is the address of the peer of the connection.
	Client netip.Addr
	// Protocol is the Git protocol value the client sent in GIT_PROTOCOL, as CheckProtocol returned it, or empty.
	Protocol string
	// In, Out and Err are what the client sends, what the server answers and what the client shows its person.
	In  io.Reader
	Out io.Writer
	Err io.Writer
	// Interrupt must not block. It may be called more than once.
	Interrupt func()
}

// CheckProtocol validates the value of a GIT_PROTOCOL setting a client sent, as checkProtocol does for the header of a request, and
// returns what is passed on to Git: only the version entry.
func CheckProtocol(value string) (string, error) { return checkProtocol(value) }

// ServeSSH serves one Git command of a secure shell connection and returns the status it ends with: zero for a transfer that
// completed. It runs the same checks a request of the smart HTTP protocol runs (the rate of an address and of a caller, the bound on
// requests waiting, the Authorizer asked again if its decision is old when Git starts, the lease on the repository, the share of the
// server's Git processes one caller may hold, the Gate before a push, the Notifier after it, and the time limits), and the same Git
// commands. What differs is the shape of the protocol: Git speaks to the client directly instead of once for each request, so a push
// is not held until its end before Git starts; its refs are judged by the Gate, and Git runs with the ref commands it was given, as soon
// as they have been read.
func (s *Server) ServeSSH(ctx context.Context, r SSHRequest) int {
	start := s.clock.Now()
	c := &call{outcome: OutcomeError, out: new(atomic.Int64), client: r.Client, req: request{org: r.Organization, repo: r.Repository, service: r.Service}}
	defer s.finishSSH(c, start)
	say := func(format string, a ...any) {
		if _, err := fmt.Fprintf(r.Err, "Launchway: "+format+"\n", a...); err != nil {
			s.log.Debug("ssh: telling the person", "error", err)
		}
	}
	if !s.requests.begin(s.stopped, 0) {
		c.outcome = OutcomeBusy
		say("This Git server is stopping. Try again in a minute.")
		return 1
	}
	defer s.requests.done()
	ctx = s.bindContext(ctx, c, s.limits.MaxDuration)
	if !s.sshRate(c, say, "address "+addressKey(c.client)) {
		return 1
	}
	leave, err := s.slots.admit()
	if err != nil {
		c.outcome = OutcomeBusy
		say("This Git server is already holding %d requests that wait their turn. Try again in a minute.", s.limits.MaxPending)
		return 1
	}
	defer leave()
	if !s.sshAuthorize(r, c, say) || !s.sshRate(c, say, "caller "+c.caller) {
		return 1
	}
	l, err := s.storage.acquire(c.req.org, c.req.repo)
	if err != nil {
		s.sshUnservable(c, say, err)
		return 1
	}
	defer l.release()
	release, ok := s.sshSlot(c, l, say)
	if !ok {
		return 1
	}
	defer release()
	leave()
	if c.req.service == receivePack {
		return s.sshPush(ctx, r, c, l, say)
	}
	return s.sshFetch(ctx, r, c, l, say)
}

// finishSSH ends the command: its context is released and it is observed.
func (s *Server) finishSSH(c *call, start time.Time) {
	if c.cancel != nil {
		c.cancel()
	}
	if s.observe == nil {
		return
	}
	s.observe.Observe(Observation{Transport: TransportSSH, Service: c.req.service[len("git-"):], Outcome: c.outcome, Duration: s.clock.Since(start),
		BytesIn: c.in.Load(), BytesOut: c.out.Load(), Organization: c.req.org, Repository: c.req.repo, Caller: c.caller, Verdict: c.verdict, Push: c.push})
}

// sshRate counts a command against the rate of one caller or address.
func (s *Server) sshRate(c *call, say func(string, ...any), key string) bool {
	if key == "caller " {
		return true
	}
	if _, ok := s.slots.allow(key); ok {
		return true
	}
	c.outcome = OutcomeLimited
	say("This caller is making requests faster than the %d a second this server allows. Slow down and try again in a moment.", s.limits.RatePerCaller)
	return false
}

// sshAuthorize puts the command to the Authorizer, within the command's time, and says why when it does not allow it. A caller who
// may not read the repository is told what a missing repository is told.
func (s *Server) sshAuthorize(r SSHRequest, c *call, say func(string, ...any)) bool {
	access := Access{Organization: c.req.org, Repository: c.req.repo, Operation: c.req.op(), Header: map[string][]string{}, RemoteAddr: r.Client.String(), ClientAddr: r.Client.String(), Secure: true}
	c.access = access
	decision, err := s.askAuthorizer(c.ctx, access)
	if err != nil {
		if s.sshEndedEarly(c, say) {
			return false
		}
		var refused CredentialRefused
		if errors.As(err, &refused) {
			// The credential of the connection is no longer good (its key was removed or has ended): a refusal, not a failure of the server.
			s.log.Info("ssh: a command was refused: the credential is no longer accepted", "organization", c.req.org, "repository", c.req.repo)
			c.outcome = OutcomeDenied
			say("Your key is no longer accepted. Sign in again with a key that is.")
			return false
		}
		s.log.Error("deciding who may use a repository", "error", err)
		c.outcome = OutcomeError
		say("Access to this repository could not be checked just now. Try again in a minute.")
		return false
	}
	decision = s.applyDecision(c, decision)
	if decision.Verdict == Allow {
		return true
	}
	switch {
	case decision.Verdict == Deny && c.req.op() == Write:
		c.outcome = OutcomeDenied
		say("You may read this repository but not push to it. Ask a maintainer for write access.")
	case decision.Verdict == Deny:
		c.outcome = OutcomeDenied
		say("You may not read this repository.")
	default:
		c.outcome = OutcomeNotFound
		say("%s", msgNotFound)
	}
	return false
}

// sshEndedEarly says why a command whose time is over, or whose server is stopping, ended, and whether it did.
func (s *Server) sshEndedEarly(c *call, say func(string, ...any)) bool {
	switch {
	case isStopped(s.stopped):
		c.outcome = OutcomeError
		say("This Git server is stopping. Try again in a minute.")
	case c.ctx.Err() != nil:
		c.outcome = OutcomeTimeout
		say("The request took longer than the %s one request may last, before the transfer began, and was ended. Try again in a moment.", s.limits.MaxDuration)
	default:
		return false
	}
	return true
}

// sshUnservable answers a repository that cannot be served, as unservable does.
func (s *Server) sshUnservable(c *call, say func(string, ...any), err error) {
	if errors.Is(err, ErrNotFound) {
		c.outcome = OutcomeBusy
		say("%s", msgNotMade)
		return
	}
	s.log.Error("opening a repository", "organization", c.req.org, "repository", c.req.repo, "error", err)
	c.outcome = OutcomeError
	say("This repository cannot be served right now. The server's log has the details.")
}

// sshSlot waits for one of the server's Git processes, within the caller's share.
func (s *Server) sshSlot(c *call, l *lease, say func(string, ...any)) (func(), bool) {
	release, err := s.slots.acquire(c.ctx, c.caller, s.limits.QueueWait, l.gone())
	switch {
	case err == nil:
		return release, true
	case errors.Is(err, errGone):
		c.outcome = OutcomeNotFound
		say("%s", msgNotFound)
	case errors.Is(err, errCallerCap):
		c.outcome = OutcomeBusy
		say("You already have %d Git requests running on this server, which is the most one caller may have. Wait for one to finish and try again.", s.limits.MaxPerCaller)
	case errors.Is(err, errBusy):
		c.outcome = OutcomeBusy
		say("This Git server is serving its limit of %d requests and none became free within %s. Try again in a minute.", s.limits.MaxConcurrent, s.limits.QueueWait)
	default:
		c.outcome = OutcomeCanceled
		if errors.Is(err, context.DeadlineExceeded) {
			c.outcome = OutcomeTimeout
			say("The request took longer than one request may last while it waited for its turn. Try again in a moment.")
		}
	}
	return nil, false
}

// sshReady is the check just before Git starts: the decision is put again when it is older than the Authorizer allowed, and the
// repository is confirmed to be the one the request was authorized for.
func (s *Server) sshReady(ctx context.Context, c *call, l *lease, say func(string, ...any)) bool {
	refreshed := false
	for {
		if s.sshStageEnded(ctx, c, say) {
			return false
		}
		if s.startExpired(c) {
			if refreshed {
				c.outcome = OutcomeError
				say("Access to this repository could not be checked just now. Try again in a minute.")
				return false
			}
			if !s.sshRefresh(ctx, c, say) {
				return false
			}
			refreshed = true
			continue
		}
		if err := l.verify(); err != nil {
			s.sshUnservable(c, say, err)
			return false
		}
		if s.startExpired(c) {
			continue
		}
		return true
	}
}

// sshRefresh puts the command's original Access to the Authorizer again, as refresh does for a request.
func (s *Server) sshRefresh(ctx context.Context, c *call, say func(string, ...any)) bool {
	decision, err := s.askAuthorizer(ctx, c.access)
	if s.sshStageEnded(ctx, c, say) {
		return false
	}
	if err != nil {
		s.log.Error("deciding who may use a repository", "error", err)
		c.outcome = OutcomeError
		say("Access to this repository could not be checked just now. Try again in a minute.")
		return false
	}
	if decision.Verdict == Allow {
		org, repo := decision.Organization, decision.Repository
		if org == uuid.Nil && repo == uuid.Nil {
			org, repo = c.access.Organization, c.access.Repository
		}
		if org != c.req.org || repo != c.req.repo || decision.Caller != c.caller {
			c.outcome = OutcomeError
			say("Access to this repository could not be checked just now. Try again in a minute.")
			return false
		}
	} else {
		decision.Organization, decision.Repository = uuid.Nil, uuid.Nil
	}
	decision = s.applyDecision(c, decision)
	if decision.Verdict != Allow {
		c.outcome = OutcomeNotFound
		say("%s", msgNotFound)
		return false
	}
	return true
}

// sshStageEnded says why a command whose stage context ended did, and whether it did.
func (s *Server) sshStageEnded(ctx context.Context, c *call, say func(string, ...any)) bool {
	outcome, words, ended := s.sshStageEnd(ctx, c)
	if ended {
		c.outcome = outcome
		c.sayEnd(say, words)
	}
	return ended
}

// sshStageEnd is how a command whose stage context ended is observed and what its person is told, which is nothing when they left.
func (s *Server) sshStageEnd(ctx context.Context, c *call) (Outcome, string, bool) {
	if isStopped(s.stopped) {
		return OutcomeError, "This Git server is stopping. Try again in a minute.", true
	}
	if _, outcome, msg, ok := s.stageProblem(ctx); ok {
		return outcome, stopMessage(c, msg), true
	}
	if !s.clock.Now().Before(c.abs) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return OutcomeTimeout, fmt.Sprintf("The request took longer than the %s one request may last and was ended. Try again; a push can be made in smaller steps.", s.limits.MaxDuration), true
	}
	return OutcomeCanceled, "", ctx.Err() != nil
}

// sayEnd says why the command ended, once: the guard of its stage and the command itself both come to it.
func (c *call) sayEnd(say func(string, ...any), words string) {
	c.said.Do(func() {
		if words != "" {
			say("%s", words)
		}
	})
}

// interruptSSH ends what a stage that is over is blocked on. The interrupt closes the channel, and with it the way to the person, so they are
// told first; a client that takes nothing any more is waited for no longer than lastWords.
func (s *Server) interruptSSH(ctx context.Context, c *call, say func(string, ...any), interrupt func()) {
	if interrupt == nil {
		return
	}
	defer interrupt()
	_, words, ended := s.sshStageEnd(ctx, c)
	if !ended {
		return
	}
	limit, done := context.WithTimeout(withRequestValues(s.life, ctx), lastWords)
	defer done()
	told := spawn.Go(limit, "git ssh last words", func(context.Context) error {
		c.sayEnd(say, words)
		return nil
	})
	if err := told.Wait(limit); err != nil {
		s.log.Debug("ssh: the client did not take why its command ended", "error", err)
	}
}

// sshStage is a stretch of a command that holds the streams: the idle watch, and a guard that interrupts a blocked read or write when
// the stretch ends. It returns the stretch's context, the function that says bytes moved, and the function that ends it.
func (s *Server) sshStage(parent context.Context, c *call, l *lease, say func(string, ...any), interrupt func()) (context.Context, func(), func()) {
	ctx, cancel := context.WithCancelCause(parent)
	touch, stopIdle := watchIdle(ctx, cancel, s.log, s.clock, s.pacer, s.limits.IdleTimeout)
	stopAccess := watchAccess(ctx, cancel, s.log, s.clock, s.pacer, s.standing(c))
	stopped := make(chan struct{})
	finished := make(chan struct{})
	var once sync.Once
	task := spawn.Go(ctx, "git ssh guard", func(context.Context) error {
		defer close(finished)
		select {
		case <-stopped:
			return nil
		case <-l.gone():
			cancel(errDeleted)
		case <-ctx.Done():
		}
		s.interruptSSH(ctx, c, say, interrupt)
		return nil
	})
	return ctx, touch, func() {
		once.Do(func() { close(stopped) })
		<-finished
		if err := task.Wait(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("the guard of a transfer ended badly", "error", err)
		}
		stopAccess()
		stopIdle()
		cancel(nil)
	}
}

// lifeContext is the context a push runs Git under once its commands are read: bound to the command's total time and the server's own
// life, and not to the client, so that a client that leaves does not stop Git between two refs and lose what it reported. The
// command's values (the door's decision among them) are carried over.
func (s *Server) lifeContext(ctx context.Context, c *call) (context.Context, context.CancelFunc) {
	return context.WithDeadline(withRequestValues(s.life, ctx), c.abs)
}

// sshInput gives Git the client's input through a pipe that can be closed, so that a command whose Git has ended is not held by a
// read of a channel that waits for a client that has nothing more to say. The error that ended the input is kept.
type sshInput struct {
	pr   *io.PipeReader
	err  atomic.Pointer[error]
	pump *spawn.Task
}

func newSSHInput(ctx context.Context, src io.Reader) *sshInput {
	pr, pw := io.Pipe()
	in := &sshInput{pr: pr}
	in.pump = spawn.Go(ctx, "git ssh input", func(context.Context) error {
		_, err := io.Copy(pw, src)
		if err != nil {
			in.err.Store(&err)
		}
		return pw.CloseWithError(err)
	})
	return in
}

func (i *sshInput) Read(p []byte) (int, error) { return i.pr.Read(p) }
func (i *sshInput) close() {
	if err := i.pr.Close(); err != nil {
		i.err.CompareAndSwap(nil, &err)
	}
}

func (i *sshInput) failure() error {
	if e := i.err.Load(); e != nil {
		return *e
	}
	return nil
}

// touchReader counts what the client sends and tells the idle watch that something moved.
type touchReader struct {
	r     io.Reader
	touch func()
	n     *atomic.Int64
}

func (t *touchReader) Read(b []byte) (int, error) {
	n, err := t.r.Read(b)
	t.n.Add(int64(n))
	if n > 0 {
		t.touch()
	}
	return n, err
}

// touchWriter sends Git's output to the client as it is produced. What Git writes goes to tee first. When keep is set and the client
// cannot be written to, the output is read and dropped so that Git finishes what it began; without it an error ends Git's work.
type touchWriter struct {
	w     io.Writer
	touch func()
	n     *atomic.Int64
	tee   func([]byte)
	keep  bool
	gone  bool
	err   error
}

func (t *touchWriter) Write(p []byte) (int, error) {
	if t.tee != nil {
		t.tee(p)
	}
	t.touch()
	if t.gone {
		return len(p), nil
	}
	n, err := t.w.Write(p)
	t.n.Add(int64(n))
	if err != nil {
		if t.err == nil {
			t.err = err
		}
		if !t.keep {
			return n, err
		}
		t.gone = true
		return len(p), nil
	}
	return n, nil
}

// sshFetch serves a fetch or a clone: Git's upload-pack, speaking to the client directly. The client's input is held to the size a
// request of a fetch is held to, since it holds only the objects the client asks for and has.
func (s *Server) sshFetch(parent context.Context, r SSHRequest, c *call, l *lease, say func(string, ...any)) int {
	ctx, touch, done := s.sshStage(parent, c, l, say, r.Interrupt)
	defer done()
	if !s.sshReady(ctx, c, l, say) {
		return 1
	}
	in := newSSHInput(ctx, &capReader{r: &touchReader{r: r.In, touch: touch, n: &c.in}, left: s.limits.MaxFetchBytes})
	defer in.close()
	out := &touchWriter{w: r.Out, touch: touch, n: c.out}
	var stderr bytes.Buffer
	cmd := gitCommand{repo: l.path, args: []string{"upload-pack", "--strict", l.path}, protocol: r.Protocol}
	err := s.storage.git.runner.Run(ctx, s.storage.git.process(cmd, in, out, &limitedBuffer{buf: &stderr, max: 64 << 10}))
	if err != nil {
		s.sshFailed(ctx, c, say, errors.Join(err, in.failure(), out.err), stderr.String(), s.limits.MaxFetchBytes)
		return 1
	}
	c.outcome = OutcomeOK
	return 0
}

// sshPush serves a push. The refs are advertised by the stateless advertisement, which is what Git's receive-pack says first
// over a secure shell connection too; the commands of the push are read and judged by the Gate before Git is started with them,
// and Git then reads the pack from the client directly. From there Git is stopped only by the command's time, the repository's
// deletion or the server's stop, and what Git reports is read whether or not it can be delivered.
func (s *Server) sshPush(parent context.Context, r SSHRequest, c *call, l *lease, say func(string, ...any)) int {
	ctx, firstTouch, done := s.sshStage(parent, c, l, say, r.Interrupt)
	defer done()
	if !s.sshReady(ctx, c, l, say) {
		return 1
	}
	// The client's bytes are the stretch's progress until the commands are read, and the run's after: one reader serves both.
	var current atomic.Pointer[func()]
	current.Store(&firstTouch)
	touch := func() { (*current.Load())() }
	out := &touchWriter{w: r.Out, touch: touch, n: c.out}
	var stderr bytes.Buffer
	advertise := command(request{org: c.req.org, repo: c.req.repo, service: receivePack, advertise: true}, l.path, "", 0)
	if err := s.storage.git.runner.Run(ctx, s.storage.git.process(advertise, nil, out, &limitedBuffer{buf: &stderr, max: 64 << 10})); err != nil {
		s.sshFailed(ctx, c, say, errors.Join(err, out.err), stderr.String(), 0)
		return 1
	}
	in := newSSHInput(ctx, &capReader{r: &touchReader{r: r.In, touch: touch, n: &c.in}, left: s.limits.MaxPushBytes})
	defer in.close()
	req, err := readPushRequest(in, s.limits.MaxCommandBytes, l.state.format.object)
	if err != nil {
		s.sshPushRefused(ctx, c, say, errors.Join(err, in.failure()))
		return 1
	}
	if len(req.updates) == 0 {
		c.outcome = OutcomeOK // a client that has nothing to push says so with the flush alone
		return 0
	}
	c.sideband = req.sideband
	if !s.sshAllowPush(ctx, c, say, req) {
		return 1
	}
	switch why, rerr := s.roomFor(ctx, c, l, req.updates); {
	case rerr != nil:
		s.log.Error("reading the size of a repository", "organization", c.req.org, "repository", c.req.repo, "error", rerr)
		c.outcome = OutcomeError
		say("The size of this repository could not be read just now, so the push was refused. Try again in a minute.")
		return 1
	case why != "":
		c.outcome = OutcomeRefused
		say("%s", why)
		return 1
	}
	done() // the commands are judged: the idle watch of the first stretch ends, and the run has its own
	return s.sshReceive(ctx, r, c, l, say, req, in, &current)
}

// sshReceive runs Git's receive-pack for the commands that were read and allowed, with the rest of the client's input as the pack. The
// push is noticed as Git reported it.
func (s *Server) sshReceive(ctx context.Context, r SSHRequest, c *call, l *lease, say func(string, ...any), req pushRequest, in *sshInput, current *atomic.Pointer[func()]) int {
	if !s.audits.begin(s.stopped, s.limits.MaxConcurrent) {
		c.outcome = OutcomeBusy
		say("This Git server is still reporting earlier pushes. Nothing was changed. Try again in a minute.")
		return 1
	}
	job := &pushJob{c: c, l: l, held: &heldPush{req: req}, audit: &s.audits}
	defer func() {
		if job.audit != nil {
			job.audit.done()
		}
	}()
	// A push whose pack is on its way is not ended by a client that leaves.
	life, endLife := s.lifeContext(ctx, c)
	defer endLife()
	runCtx, runTouch, endRun := s.sshStage(life, c, l, say, r.Interrupt)
	defer endRun()
	current.Store(&runTouch)
	if !s.sshReady(runCtx, c, l, say) || !s.sshJudgeAtStart(runCtx, c, say, req.updates) {
		return 1
	}
	rep := newReport(req.sideband)
	pushOut := &touchWriter{w: r.Out, touch: runTouch, n: c.out, tee: rep.write, keep: true}
	var stderr bytes.Buffer
	head := io.MultiReader(bytes.NewReader(req.encode()), in)
	proc := s.packProcess(c, l, "", s.limits.MaxPushBytes, req.updates, head, pushOut, &stderr)
	note(s.log, "tell which refs are taken", tellRefused(pushOut, req.sideband, req.updates))
	runErr := s.storage.git.runner.Run(runCtx, proc)
	res := rep.result(req.updates)
	c.push = res.State
	s.notifyPush(job, res)
	if runErr != nil {
		s.sshFailed(runCtx, c, say, errors.Join(runErr, in.failure(), pushOut.err), stderr.String(), s.limits.MaxPushBytes)
		if res.State == PushUnknown && (c.outcome == OutcomeBadRequest || c.outcome == OutcomeError) {
			c.outcome = OutcomeUnknown
		}
		return 1
	}
	switch res.State {
	case PushDone:
		c.outcome = OutcomeOK
	case PushRefused:
		c.outcome = OutcomeRefsRefused
	default:
		c.outcome = OutcomeUnknown
	}
	return 0
}

// sshAllowPush checks a push's list of refs against the Gate, within the command's time, and says why when it refuses.
func (s *Server) sshAllowPush(ctx context.Context, c *call, say func(string, ...any), req pushRequest) bool {
	if !req.reportStatus {
		c.outcome = OutcomeBadRequest
		say("This push did not ask the server for the status of each ref, which the server needs to report how Git answered each command. Update your Git client.")
		return false
	}
	if why := atomicRefused(req); why != "" {
		c.outcome = OutcomeRefused
		say("%s", why)
		return false
	}
	if s.gate == nil && c.judge == nil {
		return true
	}
	push := Push{Organization: c.req.org, Repository: c.req.repo, Caller: c.caller, Updates: req.updates}
	err := s.bounded(ctx, "git gate", func(ctx context.Context) error { return s.judgePush(ctx, c, push) })
	var refusal *Refusal
	switch {
	case err == nil:
		return true
	case errors.As(err, &refusal):
		c.outcome = OutcomeRefused
		say("%s", refusal.Message)
	case s.sshStageEnded(ctx, c, say):
	default:
		s.log.Error("judging a push", "organization", c.req.org, "repository", c.req.repo, "error", err)
		c.outcome = OutcomeError
		say("%s", msgNotJudged)
	}
	return false
}

// sshJudgeAtStart judges a push once more just before Git is started for it, as judgeAtStart does. The pack is then still on its way, so what
// holds the push to what its sender may do while it comes is the watch of the stage (standing).
func (s *Server) sshJudgeAtStart(ctx context.Context, c *call, say func(string, ...any), updates []RefUpdate) bool {
	err := s.lastJudgement(ctx, c, updates)
	refusal, refused := errors.AsType[*Refusal](err)
	switch {
	case refused:
		c.outcome = OutcomeRefused
		say("%s", refusal.Message)
	case err == nil:
		return true
	case s.sshStageEnded(ctx, c, say):
	default:
		s.log.Error("judging a push", "organization", c.req.org, "repository", c.req.repo, "error", err)
		c.outcome = OutcomeError
		say("%s", msgNotJudged)
	}
	return false
}

// sshPushRefused says why the commands of a push could not be read, as bodyProblem does for a request.
func (s *Server) sshPushRefused(ctx context.Context, c *call, say func(string, ...any), err error) {
	if s.sshStageEnded(ctx, c, say) {
		return
	}
	switch {
	case errors.Is(err, errTooManyUpdates):
		c.outcome = OutcomeTooLarge
		say("This push names more refs than the %s the server reads before it starts. Push fewer refs at a time (for example, tags in several batches).", sizeText(s.limits.MaxCommandBytes))
	case isTooLarge(err):
		c.outcome = OutcomeTooLarge
		say("%s", tooLargeMessage(c.req, s.limits.MaxPushBytes))
	case errors.Is(err, errRefName):
		c.outcome = OutcomeBadRequest
		say("This push names a ref that is not a valid ref name, and nothing was changed. Refs are named refs/heads/<branch> or refs/tags/<tag>, by the rules of git check-ref-format.")
	case errors.Is(err, errDuplicateRef):
		c.outcome = OutcomeBadRequest
		say("This push names the same ref more than once, and nothing was changed. Push each ref once.")
	case errors.Is(err, errObjectID), errors.Is(err, errCapability):
		c.outcome = OutcomeBadRequest
		say("This push does not match the repository: an object id or the object format it names is not the one this repository uses, and nothing was changed.")
	case errors.Is(err, errMalformed):
		c.outcome = OutcomeBadRequest
		say("The request is not a git-receive-pack request of the Git protocol. Use a Git client.")
	case isDeadline(err):
		c.outcome = OutcomeTimeout
		say("%s", s.idleMessage())
	default:
		c.outcome = OutcomeBadRequest
		say("The request could not be read: the client stopped sending or the connection was too slow.")
	}
}

// sshFailed says how a Git process that ended badly ended, as failed does for a request: with the reason a person can act on and
// none of the server's own.
func (s *Server) sshFailed(ctx context.Context, c *call, say func(string, ...any), err error, stderr string, limit int64) {
	if s.sshStageEnded(ctx, c, say) {
		return
	}
	switch {
	case isTooLarge(err):
		c.outcome = OutcomeTooLarge
		say("%s", tooLargeMessage(c.req, limit))
	case isDeadline(err):
		c.outcome = OutcomeTimeout
		say("%s", s.idleMessage())
	case c.push == PushUnknown:
		c.outcome = OutcomeUnknown
		say(msgPushUnknown)
	default:
		c.outcome = OutcomeBadRequest
		s.log.Warn("git failed on a command over a secure shell", "organization", c.req.org, "repository", c.req.repo, "service", c.req.service, "error", err, "stderr", stderr)
		say("Git could not process the request. Try again with a current Git client; if it keeps failing the repository may be damaged, and the server's log has the details.")
	}
}
