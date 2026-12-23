package role

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// notifyTimeout is how long the Notifier has to take a push's notice, whatever became of the request's own time.
const notifyTimeout = 30 * time.Second

// transfer runs Git for an allowed request and streams the answer.
func (s *Server) transfer(parent context.Context, w *respWriter, r *http.Request, c *call, l *lease, protocol string, limit int64) {
	switch {
	case c.req.advertise:
		s.advertise(parent, w, r, c, l, protocol)
	case c.req.service == uploadPack:
		s.fetch(parent, w, r, c, l, protocol, limit)
	default:
		s.push(parent, w, r, c, l, protocol, limit)
	}
}

// stage starts a stretch of a request that holds the connection's deadlines: a guard that ends what is blocked when the stretch is
// ended, and the watch for idleness. It returns the context of the stretch, the deadlines to move as bytes move, and the function
// that ends it. The guard is stopped before the context is cancelled, so that the end of a stretch that went well does not move
// the deadlines of an answer that is still being written.
func (s *Server) stage(parent context.Context, c *call, l *lease) (context.Context, deadlines, func()) {
	ctx, cancel := context.WithCancelCause(parent)
	touch, stopIdle := watchIdle(ctx, cancel, s.log, s.clock, s.pacer, s.limits.IdleTimeout)
	stopAccess := s.watchCall(ctx, cancel, c)
	stopGuard := guard(ctx, cancel, l.gone(), c.rc, s.clock, s.log)
	c.stop = func() {
		stopGuard()
		stopAccess()
		stopIdle()
	}
	d := deadlines{rc: c.rc, clock: s.clock, idle: s.limits.IdleTimeout, abs: c.abs, touch: touch, log: s.log}
	return ctx, d, func() {
		c.settle()
		cancel(nil)
	}
}

// fullDuplex lets the request's body be read after the answer has begun, which a push needs for its status, and a fetch for the
// check of what was left.
func (s *Server) fullDuplex(c *call) {
	note(s.log, "allow reading the body while answering", c.rc.EnableFullDuplex())
}

// advertise answers the request for the refs a client starts from.
func (s *Server) advertise(parent context.Context, w *respWriter, r *http.Request, c *call, l *lease, protocol string) {
	ctx, d, done := s.stage(parent, c, l)
	defer done()
	out := &streamWriter{w: w, d: d, log: s.log}
	c.out = &out.n
	stderr, started, err := s.runGit(ctx, c, l, protocol, 0, nil, nil, out)
	if !started {
		return
	}
	if err != nil {
		s.failed(ctx, w, r, c, nil, errors.Join(err, out.err), stderr, 0)
		return
	}
	c.outcome = OutcomeOK
}

// fetch answers a fetch or a clone. Git reads the request as it is sent, and the whole of it is read to its end after Git is
// done, so that a request that was not valid to its end (excess bytes, a gzip stream with a bad trailer) is not reported as served.
func (s *Server) fetch(parent context.Context, w *respWriter, r *http.Request, c *call, l *lease, protocol string, limit int64) {
	ctx, d, done := s.stage(parent, c, l)
	defer done()
	s.fullDuplex(c)
	track, closeBody, ok := s.openBody(ctx, w, r, c, d, limit)
	if !ok {
		return
	}
	defer closeBody()
	stdin, err := checkFirstPacket(track)
	if err != nil {
		s.refuseBody(ctx, w, r, c, err, limit)
		return
	}
	out := &streamWriter{w: w, d: d, log: s.log}
	c.out = &out.n
	stderr, started, runErr := s.runGit(ctx, c, l, protocol, 0, nil, stdin, out)
	if !started {
		return
	}
	if runErr != nil {
		s.failed(ctx, w, r, c, track, errors.Join(runErr, out.err), stderr, limit)
		return
	}
	if _, err = io.Copy(io.Discard, track); err != nil || track.err != nil {
		s.inputFailed(ctx, r, c, errors.Join(err, track.err), limit)
		return
	}
	c.outcome = OutcomeOK
}

// inputFailed ends a request whose answer is already sent, because the request proved not to be valid to its end: the outcome says
// why and the answer is cut short, so the client sees a transfer that failed and not one that succeeded.
func (s *Server) inputFailed(ctx context.Context, r *http.Request, c *call, err error, limit int64) {
	outcome, _, _ := s.bodyProblem(ctx, r, c, err, limit)
	s.log.Warn("a request was not valid to its end", "organization", c.req.org, "repository", c.req.repo, "service", c.req.service, "error", err)
	c.outcome = outcome
	c.abort = true
}

// heldPush is a push that was read to its end and is held in a file: the head the server checked and framed, and the rest of the
// request as it was sent.
type heldPush struct {
	file *os.File
	req  pushRequest
}

// push answers a push. The whole request is read, and checked to its end, before Git is started: Git updates refs as soon as it has
// the pack, long before it has read the end of the request, so a request that is cut short, over its limit or not valid gzip to its
// last byte would otherwise change refs. It is held in a file under the storage's own staging directory, which is at most the
// push limit for each of the Git processes the server runs at once.
func (s *Server) push(parent context.Context, w *respWriter, r *http.Request, c *call, l *lease, protocol string, limit int64) {
	held, ok := s.receive(parent, w, r, c, l, limit)
	if !ok {
		return
	}
	defer func() {
		if err := unstage(held.file); err != nil {
			s.log.Error("removing a held push", "error", err)
		}
	}()
	job := &pushJob{w: w, r: r, c: c, l: l, protocol: protocol, limit: limit, held: held, done: make(chan struct{})}
	// Refresh at Git start may install a notifier even if there isn't one now.
	if !s.audits.begin(s.stopped, s.limits.MaxConcurrent) {
		if isStopped(s.stopped) {
			s.refuse(w, c, OutcomeError, http.StatusServiceUnavailable, "This Git server is stopping. Try again in a minute.")
			return
		}
		s.readyToAnswer(w, c)
		w.Header().Set("Retry-After", "30")
		s.refuseTransfer(w, c, OutcomeBusy, "This Git server is still reporting earlier pushes. Nothing was changed. Try again in a minute.")
		return
	}
	job.audit = &s.audits
	// A worker is waiting for every request that holds a slot, so this does not wait; it does not give up when the client leaves,
	// which is the case it is here for.
	select {
	case s.pushes <- job:
	case <-s.stopped:
		job.audit.done()
		s.refuse(w, c, OutcomeError, http.StatusServiceUnavailable, "This Git server is stopping. Try again in a minute.")
		return
	}
	<-job.done // the worker writes the answer, so the handler may not return before it is done
}

// pushJob is a push that was held and is to be run by one of the server's workers.
type pushJob struct {
	w        *respWriter
	r        *http.Request
	c        *call
	l        *lease
	protocol string
	limit    int64
	held     *heldPush
	audit    *activity // one reserved count, nil once handed to the notifier task
	done     chan struct{}
}

// worker runs the pushes that were held, under the context of the server's own life and not the request's. A push is received by
// its handler, and Git is run on it here: what ends Git is the request's total time, the deletion of the repository or the server
// stopping, and not the client leaving, which would kill it between two refs and lose what it reported.
func (s *Server) worker(ctx context.Context) error {
	for {
		select {
		case job := <-s.pushes:
			s.runJob(ctx, job)
		case <-ctx.Done():
			return nil
		}
	}
}

// runJob gives one push its own panic boundary. The job itself closes done on every path, and a panic is never allowed to leave
// the handler waiting or to turn an uncertain push into a success.
func (s *Server) runJob(life context.Context, job *pushJob) {
	defer close(job.done)
	defer func() {
		if job.audit != nil {
			job.audit.done()
		}
	}()
	finished := make(chan struct{})
	returned := false
	task := spawn.Go(life, "git push job", func(ctx context.Context) error {
		defer close(finished)
		s.runPush(ctx, job)
		returned = true
		return nil
	})
	<-finished // the push has returned or panicked; its defers have released the stage
	err := task.Wait(life)
	if !returned {
		// A panic is unknown even when shutdown wins Task.Wait's select and hides the PanicError behind cancellation.
		w, c := job.w, job.c
		s.log.Error("a push job ended badly", "organization", c.req.org, "repository", c.req.repo, "error", err)
		c.push, c.outcome = PushUnknown, OutcomeUnknown
		if job.audit != nil { // a panic after dispatch must not notify twice
			s.notifyPush(job, PushResult{State: PushUnknown, Unknown: append([]RefUpdate(nil), job.held.req.updates...)})
		}
		if w.status != 0 {
			c.abort = true
			return
		}
		s.refuse(w, c, OutcomeUnknown, http.StatusInternalServerError,
			msgPushUnknown)
	}
}

// receive reads a push to its end into a file.
func (s *Server) receive(parent context.Context, w *respWriter, r *http.Request, c *call, l *lease, limit int64) (*heldPush, bool) {
	ctx, d, done := s.stage(parent, c, l)
	defer done()
	s.fullDuplex(c)
	if !s.recheck(w, c, l) {
		return nil, false
	}
	track, closeBody, ok := s.openBody(ctx, w, r, c, d, limit)
	if !ok {
		return nil, false
	}
	defer closeBody()
	req, err := readPushRequest(track, s.limits.MaxCommandBytes, l.state.format.object)
	if err != nil {
		s.refuseBody(ctx, w, r, c, err, limit)
		return nil, false
	}
	c.sideband = req.sideband
	if !s.allowPush(ctx, w, r, c, req) {
		return nil, false
	}
	switch why, rerr := s.roomFor(ctx, c, l, req.updates); {
	case rerr != nil:
		s.log.Error("reading the size of a repository", "organization", c.req.org, "repository", c.req.repo, "error", rerr)
		s.refuse(w, c, OutcomeError, http.StatusServiceUnavailable, "The size of this repository could not be read just now, so the push was refused. Try again in a minute.")
		return nil, false
	case why != "":
		s.refuse(w, c, OutcomeRefused, http.StatusForbidden, why)
		return nil, false
	}
	f, err := s.storage.stage()
	if err != nil {
		s.log.Error("holding a push", "error", err)
		s.refuse(w, c, OutcomeError, http.StatusServiceUnavailable, "This Git server cannot hold your push just now. Try again in a minute.")
		return nil, false
	}
	if err = hold(f, req, track); err != nil {
		s.discardFailed(f)
		if _, isDisk := errors.AsType[*diskError](err); isDisk {
			s.log.Error("holding a push", "error", err)
			s.refuse(w, c, OutcomeError, http.StatusServiceUnavailable, "This Git server cannot hold your push just now. Try again in a minute.")
			return nil, false
		}
		s.refuseBody(ctx, w, r, c, err, limit)
		return nil, false
	}
	return &heldPush{file: f, req: req}, true
}

func (s *Server) discardFailed(f *os.File) {
	if err := unstage(f); err != nil {
		s.log.Error("removing a push that was not held", "error", err)
	}
}

// diskError is a failure to write the file a push is held in, which is the server's and not the client's.
type diskError struct{ err error }

func (e *diskError) Error() string { return "role: write the held push: " + e.err.Error() }
func (e *diskError) Unwrap() error { return e.err }

// diskWriter tells a failure to write apart from a failure to read, which io.Copy does not.
type diskWriter struct{ f *os.File }

func (d diskWriter) Write(p []byte) (int, error) {
	n, err := d.f.Write(p)
	if err != nil {
		return n, &diskError{err}
	}
	return n, nil
}

// hold writes the head the server framed and then the rest of the request, to its end, and rewinds the file. The reader checks the
// body as it is read: its size as sent and as inflated, and the end of a gzip stream with its checksum.
func hold(f *os.File, req pushRequest, rest io.Reader) error {
	w := diskWriter{f}
	if _, err := w.Write(req.encode()); err != nil {
		return err
	}
	if _, err := io.Copy(w, rest); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return &diskError{err}
	}
	return nil
}

// runPush runs Git on a push that was held. The refs of the push move as soon as Git has the pack, so from here Git is stopped only
// by the request's time, the repository's deletion or the server's stop. What Git says is read whether or not it can be delivered,
// and the Notifier is told what Git reported.
func (s *Server) runPush(life context.Context, j *pushJob) {
	w, r, c, l := j.w, j.r, j.c, j.l
	remaining := c.abs.Sub(s.clock.Now())
	if remaining <= 0 {
		s.refuse(w, c, OutcomeTimeout, http.StatusGatewayTimeout, fmt.Sprintf(
			"The push took longer than the %s one request may last to be received, and nothing was changed. Push less at a time.", s.limits.MaxDuration))
		return
	}
	base, cancelBase := context.WithTimeout(life, remaining)
	defer cancelBase()
	ctx, d, done := s.stage(withRequestValues(base, r.Context()), c, l)
	defer done()
	rep := newReport(j.held.req.sideband)
	out := &streamWriter{w: w, d: d, log: s.log, tee: rep.write, keep: true}
	c.out = &out.n
	stderr, started, runErr := s.runGit(ctx, c, l, j.protocol, j.limit, j.held.req.updates, j.held.file, out)
	if !started {
		return
	}
	res := rep.result(j.held.req.updates)
	c.push = res.State
	s.notifyPush(j, res)
	if runErr != nil {
		s.failed(ctx, w, r, c, nil, errors.Join(runErr, out.err), stderr, j.limit)
		if res.State == PushUnknown && (c.outcome == OutcomeBadRequest || c.outcome == OutcomeError) {
			c.outcome = OutcomeUnknown
		}
		return
	}
	switch res.State {
	case PushDone:
		c.outcome = OutcomeOK
	case PushRefused:
		c.outcome = OutcomeRefsRefused
	default:
		c.outcome = OutcomeUnknown
	}
}

// runGit checks the decision and lease just before invoking the runner. If it refuses the request, started is false: there
// is no Git output to parse, and in particular no push result to record.
func (s *Server) runGit(ctx context.Context, c *call, l *lease, protocol string, limit int64, updates []RefUpdate, stdin io.Reader, out *streamWriter) (string, bool, error) {
	var stderr bytes.Buffer
	refreshed := false
	for {
		if s.startEnded(ctx, out.w, c) {
			return "", false, nil
		}
		if s.startExpired(c) {
			if refreshed {
				s.authFailed(out.w, c, errors.New("refreshed access expired before Git could start"))
				return "", false, nil
			}
			if !s.refresh(ctx, out.w, c) {
				return "", false, nil
			}
			refreshed = true
			continue
		}
		if !s.recheck(out.w, c, l) {
			return "", false, nil
		}
		if len(updates) > 0 && !s.judgeAtStart(ctx, out.w, c, updates) {
			return "", false, nil
		}
		proc := s.packProcess(c, l, protocol, limit, updates, stdin, out, &stderr)
		// Checking the lease and reading HEAD can take time. Do not extend a decision past either filesystem read.
		if s.startExpired(c) {
			continue
		}
		if s.startEnded(ctx, out.w, c) {
			return "", false, nil
		}
		prepareAnswer(out.w, out, c.req, protocol)
		// The push is held whole before Git starts, so this may go out ahead of Git's answer.
		note(s.log, "tell which refs are taken", tellRefused(out, c.sideband, updates))
		err := s.storage.git.runner.Run(ctx, proc)
		return stderr.String(), true, err
	}
}

// judgeAtStart judges a push once more just before Git is given it, and answers when it is refused: its pack took as long to come as its
// sender let it.
func (s *Server) judgeAtStart(ctx context.Context, w http.ResponseWriter, c *call, updates []RefUpdate) bool {
	err := s.lastJudgement(ctx, c, updates)
	refusal, refused := errors.AsType[*Refusal](err)
	switch {
	case refused:
		s.refuse(w, c, OutcomeRefused, http.StatusForbidden, refusal.Message)
	case err == nil:
		return true
	case s.startEnded(ctx, w, c):
	default:
		s.log.Error("judging a push", "organization", c.req.org, "repository", c.req.repo, "error", err)
		s.refuse(w, c, OutcomeError, http.StatusServiceUnavailable, msgNotJudged)
	}
	return false
}

// lastJudgement asks every judgement of the push again, for the plan Git is run with.
func (s *Server) lastJudgement(ctx context.Context, c *call, updates []RefUpdate) error {
	if s.gate == nil && c.judge == nil {
		return nil
	}
	push := Push{Organization: c.req.org, Repository: c.req.repo, Caller: c.caller, Updates: updates}
	return s.bounded(ctx, "git gate", func(ctx context.Context) error { return s.judgePush(ctx, c, push) })
}

func (s *Server) packProcess(c *call, l *lease, protocol string, limit int64, updates []RefUpdate, stdin io.Reader, out io.Writer, stderr *bytes.Buffer) Process {
	cmd := command(c.req, l.path, protocol, limit)
	c.mayForce.Store(nil) // Git may be prepared again, by rules that changed since
	if c.req.service == receivePack {
		cmd.clientPush = !c.keeps
		cmd.denyNonFastForward = c.denyForce || s.storage.touchesDefault(l.path, updates)
		if c.room > 0 {
			cmd.maxInput = min(cmd.maxInput, c.room)
		}
		if !cmd.denyNonFastForward && !c.req.advertise {
			c.mayForce.Store(&l.path)
		}
	}
	return s.storage.git.process(cmd, stdin, out, &limitedBuffer{buf: stderr, max: 64 << 10})
}

// command is the git command for a request. The repository is the exact path the lease was taken on, given as the argument of the
// pack service. upload-pack --strict disables fallback lookup. receive-pack has no strict option: enter_repo tries <path>/.git,
// <path>, <path>.git/.git and <path>.git. Inspection refuses every candidate, and a retired lease key is not published again until
// all old starts and processes have drained, so a delete between verification and process start leaves no repository to fall back to.
func command(req request, path, protocol string, limit int64) gitCommand {
	args := []string{strings.TrimPrefix(req.service, "git-"), "--stateless-rpc"}
	if req.advertise {
		args = append(args, "--advertise-refs")
	}
	if req.service == uploadPack {
		args = append(args, "--strict")
	}
	cmd := gitCommand{repo: path, args: append(args, path), protocol: protocol}
	if req.service == receivePack {
		cmd.maxInput, cmd.clientPush = limit, true
	}
	return cmd
}

// prepareAnswer sets the headers of the answer, and the introduction of an advertisement, which goes out with Git's first output.
func prepareAnswer(w http.ResponseWriter, out *streamWriter, req request, protocol string) {
	h := w.Header()
	h.Set("Cache-Control", "no-cache, max-age=0, must-revalidate")
	h.Set("Pragma", "no-cache")
	h.Set("Expires", "Fri, 01 Jan 1980 00:00:00 GMT")
	if !req.advertise {
		h.Set("Content-Type", "application/x-"+req.service+"-result")
		return
	}
	h.Set("Content-Type", "application/x-"+req.service+"-advertisement")
	if req.service != uploadPack || !strings.Contains(protocol, "version=2") {
		pkt := "# service=" + req.service + "\n"
		out.prefix = []byte(fmt.Sprintf("%04x%s0000", len(pkt)+4, pkt))
	}
}

// notifyPush tells the Notifier, within the audit life (which outlives the server's own life) and not the request's, which may be over, what Git reported of a push:
// the commands it acknowledged, the ones it refused, and the ones it said nothing of if it stopped. A push with no acknowledgment
// and nothing unknown is not told.
func (s *Server) notifyPush(j *pushJob, res PushResult) {
	c := j.c
	// Whatever the push came to, refs of the repository may have moved: what the reads remember of it is no longer known to be true.
	s.lasts.forgetRepo(c.req.org.String() + "/" + c.req.repo.String())
	notify := c.notify
	if notify == nil {
		notify = s.notify
	}
	if notify == nil || (len(res.Updates) == 0 && res.State != PushUnknown) {
		return
	}
	res.Push = Push{Organization: c.req.org, Repository: c.req.repo, RepositoryVersion: c.version, Caller: c.caller, Updates: res.Updates}
	if len(res.Updates) > 0 {
		res.Changed = s.changedPaths(s.auditLife, j.l.path, res.Updates)
	}
	if err := s.auditLife.Err(); err != nil {
		s.log.Error("telling that a push was received", "organization", c.req.org, "repository", c.req.repo, "error", err)
		return
	}
	audit := j.audit
	j.audit = nil
	// The notice is a task of its own on the audit life, which outlives the server's own, with its own timeout. The count it holds is
	// given back when it ends, even if this wait ends first.
	task := spawn.Go(s.auditLife, "git notify", func(ctx context.Context) error {
		defer audit.done()
		ctx, cancel := context.WithTimeout(ctx, s.noticeTimeout)
		defer cancel()
		return notify.PushReceived(ctx, res)
	})
	// The wait is bounded too: a notifier that ignores its context keeps its count, and does not hold the worker and the handler.
	// It is a task of its own on the audit life, so its bound is made from that task's context.
	bounded := spawn.Go(s.auditLife, "git notice bound", func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, s.noticeTimeout)
		defer cancel()
		return task.Wait(ctx)
	})
	if err := bounded.Wait(s.auditLife); err != nil {
		s.log.Error("telling that a push was received", "organization", c.req.org, "repository", c.req.repo, "error", err)
	}
}

// openBody opens the body of a transfer request: the limits on its size, as sent and as inflated, with every read bound by the
// connection's deadlines. It answers when the body is gzip and is not.
func (s *Server) openBody(ctx context.Context, w *respWriter, r *http.Request, c *call, d deadlines, limit int64) (*trackReader, func(), bool) {
	var in io.Reader = &progressReader{r: http.MaxBytesReader(w, r.Body, limit), d: d, n: &c.in}
	closeBody := func() {}
	if strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") {
		c.gzip = true
		inflated, gz, err := inflate(in, limit)
		if err != nil {
			s.refuseBody(ctx, w, r, c, err, limit)
			return nil, nil, false
		}
		in, closeBody = inflated, func() { note(s.log, "close the gzip reader", gz.Close()) }
	}
	return &trackReader{r: in}, closeBody, true
}

// allowPush checks a push's list of refs against the Gate, within the request's time, and answers when it refuses.
func (s *Server) allowPush(ctx context.Context, w http.ResponseWriter, r *http.Request, c *call, req pushRequest) bool {
	if !req.reportStatus {
		s.refuse(w, c, OutcomeBadRequest, http.StatusBadRequest, "This push did not ask the server for the status of each ref, which the server needs to report how Git answered each command. Update your Git client.")
		return false
	}
	if why := atomicRefused(req); why != "" {
		s.refuse(w, c, OutcomeRefused, http.StatusForbidden, why)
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
		s.refuse(w, c, OutcomeRefused, http.StatusForbidden, refusal.Message)
	case errors.Is(context.Cause(ctx), errDeleted):
		s.refuse(w, c, OutcomeNotFound, http.StatusNotFound, msgNotFound)
	case errors.Is(context.Cause(ctx), ErrAccessEnded):
		s.refuse(w, c, OutcomeDenied, http.StatusForbidden, msgAccessEnded)
	case errors.Is(context.Cause(ctx), errIdle):
		s.refuse(w, c, OutcomeTimeout, http.StatusGatewayTimeout, s.idleMessage())
	case s.endedEarly(w, r, c):
	default:
		s.log.Error("judging a push", "organization", c.req.org, "repository", c.req.repo, "error", err)
		s.refuse(w, c, OutcomeError, http.StatusServiceUnavailable, msgNotJudged)
	}
	return false
}

// refuseBody answers a body that could not be read as a request, from the reason it could not.
func (s *Server) refuseBody(ctx context.Context, w http.ResponseWriter, r *http.Request, c *call, err error, limit int64) {
	outcome, status, msg := s.bodyProblem(ctx, r, c, err, limit)
	if outcome == OutcomeCanceled {
		c.outcome = outcome
		return
	}
	s.refuse(w, c, outcome, status, msg)
}

const msgPushUnknown = "Git stopped while it was applying this push, so it is not known whether any ref moved. Check with git ls-remote before you push again."

// stopMessage is what a transfer that was ended under it is told, with the sentence about git ls-remote when what it pushed may or
// may not have been applied.
func stopMessage(c *call, msg string) string {
	if c.push == PushUnknown {
		// A refusal that says nothing was changed cannot say it here.
		msg = strings.Replace(msg, ", so nothing was changed", "", 1)
		return msg + " It is not known whether any ref moved: check with git ls-remote."
	}
	return msg
}

// stageProblem classifies cancellation raised by a stage itself rather than by the process or body it was running.
func (s *Server) stageProblem(ctx context.Context) (int, Outcome, string, bool) {
	cause := context.Cause(ctx)
	if refusal, ok := errors.AsType[*Refusal](cause); ok {
		return http.StatusForbidden, OutcomeRefused, refusal.Message, true
	}
	switch {
	case errors.Is(cause, errServerStopped):
		return http.StatusServiceUnavailable, OutcomeError, "This Git server is stopping. Try again in a minute.", true
	case errors.Is(cause, errDeleted):
		return http.StatusNotFound, OutcomeNotFound, msgNotFound, true
	case errors.Is(cause, ErrAccessEnded):
		return http.StatusForbidden, OutcomeDenied, msgAccessEnded, true
	case errors.Is(cause, errIdle):
		return http.StatusGatewayTimeout, OutcomeTimeout, s.idleMessage(), true
	}
	return 0, OutcomeError, "", false
}

// bodyProblem says how a request whose body failed ended: with the outcome, the status and the sentence.
func (s *Server) bodyProblem(ctx context.Context, r *http.Request, c *call, err error, limit int64) (Outcome, int, string) {
	if status, outcome, msg, ok := s.stageProblem(ctx); ok {
		return outcome, status, msg
	}
	svc := c.req.service
	switch {
	case isDeadline(err) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		if !s.clock.Now().Before(c.abs) {
			return OutcomeTimeout, http.StatusGatewayTimeout, fmt.Sprintf("The request took longer than the %s one request may last and was ended. Try again; a push can be made in smaller steps.", s.totalTime(c))
		}
		return OutcomeTimeout, http.StatusGatewayTimeout, s.idleMessage()
	case r.Context().Err() != nil:
		return OutcomeCanceled, 499, "The client went away."
	case errors.Is(err, errTooManyUpdates):
		return OutcomeTooLarge, http.StatusRequestEntityTooLarge, fmt.Sprintf(
			"This push names more refs than the %s the server reads before it starts. Push fewer refs at a time (for example, tags in several batches).", sizeText(s.limits.MaxCommandBytes))
	case isTooLarge(err):
		return OutcomeTooLarge, http.StatusRequestEntityTooLarge, tooLargeMessage(c.req, limit)
	case c.gzip && isGzipFailure(err):
		return OutcomeBadRequest, http.StatusBadRequest, "The request body is not valid gzip. Use a Git client."
	case errors.Is(err, errRefName):
		return OutcomeBadRequest, http.StatusBadRequest, "This push names a ref that is not a valid ref name, " + refShown(err) + " and nothing was changed. A ref is named refs/ and then a path (refs/heads/<branch>, refs/tags/<tag>, refs/pull/<n>/head and so on), by the rules of git check-ref-format."
	case errors.Is(err, errDuplicateRef):
		return OutcomeBadRequest, http.StatusBadRequest, "This push names the same ref more than once, and nothing was changed. Push each ref once."
	case errors.Is(err, errObjectID), errors.Is(err, errCapability):
		return OutcomeBadRequest, http.StatusBadRequest, "This push does not match the repository: an object id or the object format it names is not the one this repository uses, and nothing was changed."
	case errors.Is(err, errMalformed):
		return OutcomeBadRequest, http.StatusBadRequest, "The request is not a " + svc + " request of the Git protocol. Use a Git client."
	}
	return OutcomeBadRequest, http.StatusBadRequest, "The request body could not be read: the client stopped sending or the connection was too slow."
}

func (s *Server) idleMessage() string {
	return fmt.Sprintf("The transfer made no progress for %s and was ended. Check the connection and try again.", s.limits.IdleTimeout)
}

// isDeadline says err is a deadline of the connection passing.
func isDeadline(err error) bool {
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	ne, ok := errors.AsType[net.Error](err)
	return ok && ne.Timeout()
}

// isGzipFailure says err is a gzip stream that is not valid, or that ends before its end.
func isGzipFailure(err error) bool {
	_, corrupt := errors.AsType[flate.CorruptInputError](err)
	return corrupt || errors.Is(err, gzip.ErrHeader) || errors.Is(err, gzip.ErrChecksum) || errors.Is(err, io.ErrUnexpectedEOF)
}

func isTooLarge(err error) bool {
	_, big := errors.AsType[*http.MaxBytesError](err)
	return errors.Is(err, errTooLarge) || big
}

// failed answers a Git process that ended badly: with a status and a sentence when nothing has been sent, and otherwise by cutting
// the answer short, so the client sees a transfer that failed and not one that was cut short and looks complete.
func (s *Server) failed(ctx context.Context, w *respWriter, r *http.Request, c *call, track *trackReader, runErr error, stderr string, limit int64) {
	status, outcome, msg := s.classify(ctx, r, c, track, runErr, limit)
	switch outcome {
	case OutcomeError:
		s.log.Error("git failed", "organization", c.req.org, "repository", c.req.repo, "service", c.req.service, "error", runErr, "stderr", stderr)
	case OutcomeBadRequest:
		// Git ended on a body that framed correctly: most often a request that does not make sense. A damaged repository ends the
		// same way, so the server's log keeps what Git said.
		s.log.Warn("git failed on a request", "organization", c.req.org, "repository", c.req.repo, "service", c.req.service, "error", runErr, "stderr", stderr)
	}
	if w.status == 0 {
		w.Header().Del("Content-Type")
		s.refuse(w, c, outcome, status, msg)
		return
	}
	c.outcome = outcome
	c.abort = true
}

// classify says how a transfer that failed ended, from what was seen while it ran.
func (s *Server) classify(ctx context.Context, r *http.Request, c *call, track *trackReader, runErr error, limit int64) (int, Outcome, string) {
	if status, outcome, msg, ok := s.stageProblem(ctx); ok {
		return status, outcome, stopMessage(c, msg)
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded) && c.req.advertise:
		return http.StatusGatewayTimeout, OutcomeTimeout, fmt.Sprintf("Listing the refs took longer than %s and was ended. Try again; if it keeps happening the repository has too many refs, and the administrator can raise the advertisement limit.", s.limits.AdvertiseTimeout)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return http.StatusGatewayTimeout, OutcomeTimeout, fmt.Sprintf("The transfer took longer than the %s one request may last and was ended. Try again; a fetch continues from what Git already has, and a push can be made in smaller steps.", s.limits.MaxDuration)
	case isDeadline(runErr) || (track != nil && isDeadline(track.err)):
		if !s.clock.Now().Before(c.abs) {
			return http.StatusGatewayTimeout, OutcomeTimeout, fmt.Sprintf("The transfer took longer than the %s one request may last and was ended.", s.totalTime(c))
		}
		return http.StatusGatewayTimeout, OutcomeTimeout, s.idleMessage()
	case r.Context().Err() != nil:
		return 499, OutcomeCanceled, "The client went away."
	case track != nil && isTooLarge(track.err):
		return http.StatusRequestEntityTooLarge, OutcomeTooLarge, tooLargeMessage(c.req, limit)
	case c.push == PushUnknown:
		return http.StatusInternalServerError, OutcomeUnknown, msgPushUnknown
	case !c.req.advertise:
		return http.StatusBadRequest, OutcomeBadRequest, "Git could not process the request. Try again with a current Git client; if it keeps failing the repository may be damaged, and the server's log has the details."
	}
	return http.StatusInternalServerError, OutcomeError, "Something went wrong on the server while it ran Git. The server's log has the details."
}

// refShown names the ref a refused push was refused for, quoted and cut short so a hostile name cannot fill the answer.
func refShown(err error) string {
	var rn *refNameError
	if !errors.As(err, &rn) {
		return "which ref is not known:"
	}
	name := []rune(rn.ref)
	if len(name) > 120 {
		name = append(name[:120], '.', '.', '.')
	}
	return "which is " + strconv.Quote(string(name)) + ","
}
