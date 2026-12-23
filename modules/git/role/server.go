package role

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// The two services of the smart HTTP protocol, as they are named in an address and a content type.
const (
	uploadPack  = "git-upload-pack"  // fetch and clone
	receivePack = "git-receive-pack" // push
)

// Config makes a Server. Storage, Authorizer and Clock are required; the rest has a default.
type Config struct {
	Storage    *Storage
	Authorizer Authorizer
	// Notifier is told after each push. Nil tells no one.
	Notifier Notifier
	// Gate is called before each push. Nil allows every push.
	Gate Gate
	// Observer receives an Observation of each request. Nil observes nothing.
	Observer Observer
	// Context is the context of the server's own life, which ends when the server is stopped. The workers that run a push that has been
	// received are bound to it, and not to the request, so that a client that leaves does not stop Git in the middle of changing refs;
	// they are still bound by the request's total time. Other request stages end with it too, and Wait drains handlers, workers and
	// outstanding callbacks after it ends.
	Context context.Context
	// AuditContext gives an already reserved push notice time to finish after Context ends. Nil uses Context.
	// The owner cancels it at the end of its shutdown grace; a notifier also has its own shorter timeout.
	AuditContext context.Context
	// Clock moves the connection's deadlines and times each request: clock.Real() in the server's wiring. A deadline is set on a
	// real connection, so the clock must be one that moves with the machine's.
	Clock clock.Clock
	// Pacer sets how often a transfer is checked for progress. Nil is the machine's clock.
	Pacer  wait.Pacer
	Logger *slog.Logger
	Limits Limits
	// Network says who a request came from and whether it came over TLS. The server's wiring gives the rule it reads the proxies in
	// front of it by (kernel/forwarded). Nil is no proxy at all: the client is the socket's peer, and a request is secure only when
	// its own connection is TLS.
	Network Network
	// Realm is the name shown in the request to sign in. Default "Git".
	Realm string
}

// Server serves the smart HTTP protocol for the repositories of its Storage. An address is
//
//	/{organization id}/{repository id}.git/info/refs?service=git-upload-pack   (the refs a fetch starts from)
//	/{organization id}/{repository id}.git/info/refs?service=git-receive-pack  (the refs a push starts from)
//	/{organization id}/{repository id}.git/git-upload-pack                     (fetch and clone)
//	/{organization id}/{repository id}.git/git-receive-pack                    (push)
//
// with both ids in the lower-case form of a UUID. The address a person types names the Organization and the repository by name; the
// caller that resolves those names (and an old name) to ids mounts the Server behind the ids, so a rename changes nothing here.
// The dumb HTTP protocol is not served.
//
// Protocol version 2 is served whenever the client asks for it, which every Git client since 2.26 does by default.
type Server struct {
	pushes    chan *pushJob
	life      context.Context
	stopped   <-chan struct{}
	auditLife context.Context
	// noticeTimeout bounds one push notice and the wait for it: notifyTimeout, which a test shortens.
	noticeTimeout time.Duration
	workers       []*spawn.Task
	storage       *Storage
	auth          Authorizer
	notify        Notifier
	gate          Gate
	observe       Observer
	clock         clock.Clock
	pacer         wait.Pacer
	log           *slog.Logger
	limits        Limits
	realm         string
	network       Network
	// archives are the places of archives, held from making one until it is closed.
	archives *gitview.Places
	// making is the one place in which a snapshot is made.
	making *gitview.Places
	slots  *limiter
	// reads is the share of the slots the read operations may take, and lasts holds what is known of the last commit of the entries of
	// a directory.
	reads    *limiter
	orgReads *limiter
	// writes bounds the commits the server makes of files, by Organization: how many are put together at once is how much of the staging
	// directory they can take.
	writes *limiter
	// unattended is the share of writes that the commits nobody waits for may take.
	unattended *limiter
	// prepareTime is how long a commit of files may take to be put together.
	prepareTime time.Duration
	lasts       *lastCache
	requests    activity
	callbacks   activity
	audits      activity
}

// NewServer makes a Server.
func NewServer(c Config) (*Server, error) {
	if c.Storage == nil || c.Authorizer == nil || c.Clock == nil || c.Context == nil {
		return nil, errors.New("role: a Server needs a Storage, an Authorizer, a Clock and a Context")
	}
	limits, err := c.Limits.withDefaults()
	if err != nil {
		return nil, err
	}
	if c.Network == nil {
		c.Network = socketNetwork{}
	}
	if c.AuditContext == nil {
		c.AuditContext = c.Context
	}
	s := &Server{pushes: make(chan *pushJob), life: c.Context, stopped: c.Context.Done(), auditLife: c.AuditContext, noticeTimeout: notifyTimeout, storage: c.Storage, auth: c.Authorizer, notify: c.Notifier, gate: c.Gate, observe: c.Observer, clock: c.Clock,
		pacer: c.Pacer, log: c.Logger, limits: limits, realm: c.Realm, network: c.Network, slots: newLimiter(limits, c.Clock), reads: newReadLimiter(limits, c.Clock), orgReads: newOrgLimiter(limits, c.Clock), archives: gitview.NewPlaces(gitview.ArchivesAtOnce, gitview.ArchivesPerOrgAtOnce, c.Clock), making: gitview.NewPlaces(1, 1, c.Clock), writes: newWriteLimiter(c.Clock), unattended: newUnattendedLimiter(c.Clock), prepareTime: prepareTime, lasts: newLastCache()}
	for range limits.MaxConcurrent {
		s.workers = append(s.workers, spawn.Go(c.Context, "git push worker", func(ctx context.Context) error { return s.worker(ctx) }))
	}
	if s.pacer == nil {
		s.pacer = wait.Real()
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	if s.realm == "" {
		s.realm = "Git"
	}
	return s, nil
}

// Wait waits for the server's workers, request stages and callbacks, which end when the Context the server was made with ends.
// A callback that ignored cancellation is still counted until it actually returns; ctx bounds only the caller's wait, not the work.
func (s *Server) Wait(ctx context.Context) error {
	select {
	case <-s.stopped:
	case <-ctx.Done():
		return ctx.Err()
	}
	var errs []error
	for _, w := range s.workers {
		errs = append(errs, w.Wait(ctx))
	}
	errs = append(errs, s.requests.wait(ctx), s.callbacks.wait(ctx), s.audits.wait(ctx))
	return errors.Join(errs...)
}

// request is what the address and method of a request come to.
type request struct {
	org, repo uuid.UUID
	service   string // uploadPack or receivePack
	advertise bool
}

func (r request) op() Operation {
	if r.service == receivePack {
		return Write
	}
	return Read
}

// call is what one request did, for its Observation, and the state its stages share.
type call struct {
	req     request
	outcome Outcome
	caller  string
	verdict Verdict
	notify  Notifier
	judge   Judge
	// denyForce is the judge's plan for the push of this request: Git runs with the refusal of non-fast-forward updates.
	denyForce bool
	// keeps says the server writes a ref of its own (ServerRefs), which no push of a client does.
	keeps bool
	// room is the most the pack of a push may hold for the repository to stay within its size limit; 0 is no limit of its own.
	room int64
	// judged is the push once it was judged and allowed: from then on it is judged again while its pack comes in (standing).
	judged atomic.Pointer[Push]
	// mayForce is the directory of the repository once Git runs on it for the push without the refusal of non-fast-forward updates.
	mayForce atomic.Pointer[string]
	startBy  time.Time
	still    func(context.Context) error
	version  int64
	// access is the request as it was first put to the Authorizer, before a decision replaced its provisional ids. A stale
	// decision is put again with it before Git starts.
	access Access
	// push is what is known of a push's refs, from Git's report.
	push PushState
	// client is the address the request came from, as the server believes it (see TrustedProxies).
	client netip.Addr
	// secure says the request came over TLS, itself or through a trusted proxy that ended it (see Network).
	secure bool
	// gzip says the request's body is gzip, which changes what a failure to read it means.
	gzip bool
	// sideband says a push asked for side-band-64k, which changes how an error is sent to it.
	sideband bool
	in       atomic.Int64
	out      *atomic.Int64
	rc       *http.ResponseController

	// abs is the end of the request's total time and ctx is bound to it. They are set before anyone is asked about the request.
	abs    time.Time
	ctx    context.Context
	cancel context.CancelFunc
	// stop ends the guard of the stage that is running, which holds the connection's deadlines; abort says the answer is to be
	// cut short, so that the client sees a transfer that failed. closeBody bounds net/http's last drain of an unread body.
	stop  func()
	abort bool
	// said is done once the person at a secure shell was told why the command ended.
	said      sync.Once
	closeBody bool
	http1     bool
}

// settle ends the guard that is running, so that the connection's deadlines are the caller's again.
func (c *call) settle() {
	if c.stop != nil {
		c.stop()
		c.stop = nil
	}
}

// respWriter remembers the status sent, and lets http.ResponseController reach the connection beneath.
type respWriter struct {
	http.ResponseWriter
	status int
}

func (w *respWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *respWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func (w *respWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// ServeHTTP answers one request.
func (s *Server) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	start := s.clock.Now()
	w := &respWriter{ResponseWriter: rw}
	c := &call{outcome: OutcomeError, out: new(atomic.Int64), rc: http.NewResponseController(w), http1: r.ProtoMajor == 1}
	if !s.requests.begin(s.stopped, 0) {
		defer s.finish(w, c, start)
		s.refuse(w, c, OutcomeBusy, http.StatusServiceUnavailable, "This Git server is stopping. Try again in a minute.")
		return
	}
	defer s.requests.done()
	defer s.finish(w, c, start)
	s.serve(w, r, c)
}

// finish ends the request: the guard is stopped, a response that is to be cut short is cut, and the request is observed.
//
// A response is cut short by moving the write deadline into the past, so that what ends the response (the last chunk of an HTTP/1
// answer, the end of a stream of HTTP/2) cannot be written: the connection is closed, or the stream reset, and the client sees an
// answer that did not finish. It does not hijack the connection, which an HTTP/2 stream cannot be.
func (s *Server) finish(w *respWriter, c *call, start time.Time) {
	c.settle()
	if c.cancel != nil {
		c.cancel()
	}
	if c.closeBody || c.abort {
		// The handler is over, but net/http may otherwise drain an unread HTTP/1 body before it finishes the connection.
		note(s.log, "end the final request-body drain", c.rc.SetReadDeadline(s.clock.Now()))
	}
	if c.abort {
		note(s.log, "cut an answer short", c.rc.SetWriteDeadline(s.clock.Now()))
	}
	if s.observe == nil {
		return
	}
	svc := strings.TrimPrefix(c.req.service, "git-")
	s.observe.Observe(Observation{Transport: TransportHTTPS, Service: svc, Advertise: c.req.advertise, Outcome: c.outcome,
		Status: w.status, Duration: s.clock.Since(start), BytesIn: c.in.Load(), BytesOut: c.out.Load(),
		Organization: c.req.org, Repository: c.req.repo, Caller: c.caller, Verdict: c.verdict, Push: c.push, Client: c.client})
}

// ConfigureHTTP sets the limits of an http.Server that serves this Server: how long a client may take to send its headers and how
// large they may be, which the handler cannot enforce because they are read before it runs. ReadTimeout and WriteTimeout are
// cleared, because they bound a whole request and would end a long clone; the Server bounds each transfer itself, by idleness and
// by total time (see Limits). The server that mounts the Git server must also serve it over TLS, which this package does not
// enforce: a credential sent in Basic form is readable by anyone on the path.
func (s *Server) ConfigureHTTP(srv *http.Server) {
	srv.ReadHeaderTimeout = s.limits.HeaderTimeout
	srv.MaxHeaderBytes = maxHeaderBytes
	srv.ReadTimeout = 0
	srv.WriteTimeout = 0
	if srv.IdleTimeout == 0 {
		srv.IdleTimeout = s.limits.IdleTimeout
	}
}

// note logs a failure the server can do nothing about (a connection that went away while it was being answered), at a level that
// is off in production, so that it is recorded and not lost.
func note(log *slog.Logger, what string, err error) {
	if err != nil {
		log.Debug("ignored a failure", "while", what, "error", err)
	}
}

// answerGrace is how long the answer to a request that is refused or ended may take to be written, whatever the request's own
// deadlines say: a refusal for running out of time has to be sent after the time is gone.
const answerGrace = 10 * time.Second

// readyToAnswer settles the guard of the stage that was running and gives the answer deadlines of its own. A refusal closes an
// HTTP/1 connection rather than letting net/http wait indefinitely to drain a body the client may never send.
func (s *Server) readyToAnswer(w http.ResponseWriter, c *call) {
	c.settle()
	c.closeBody = true
	if c.http1 {
		w.Header().Set("Connection", "close")
	}
	deadline := s.clock.Now().Add(min(answerGrace, s.limits.IdleTimeout))
	note(s.log, "bound the rest of a refused request's body", c.rc.SetReadDeadline(deadline))
	note(s.log, "set the deadline of an answer", c.rc.SetWriteDeadline(deadline))
}

// refuse answers with a status and a sentence. The sentence is plain text. For a transfer (the POST of a fetch or a push) that Git
// started, a refusal that the person can act on is sent as refuseTransfer does, so that Git shows it.
func (s *Server) refuse(w http.ResponseWriter, c *call, outcome Outcome, status int, msg string) {
	s.readyToAnswer(w, c)
	if c.req.service != "" && !c.req.advertise {
		switch status {
		case http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusRequestEntityTooLarge, http.StatusGatewayTimeout:
			s.refuseTransfer(w, c, outcome, msg)
			return
		case http.StatusInternalServerError:
			if c.push == PushUnknown { // the one failure whose words the pusher must be shown
				s.refuseTransfer(w, c, outcome, msg)
				return
			}
		}
	}
	c.outcome = outcome
	h := w.Header()
	h.Del("Content-Encoding")
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	if status == http.StatusUnauthorized && c.secure {
		// Basic is asked for only on a secure request: a client that answers a challenge on a plain one sends its password in the clear.
		h.Set("WWW-Authenticate", `Basic realm="`+s.realm+`", charset="UTF-8"`)
	}
	w.WriteHeader(status)
	_, err := io.WriteString(w, msg+"\n")
	note(s.log, "write a refusal", err)
}

// refuseTransfer refuses a transfer request in a way Git shows the person. Git reads the body of a failed request only when the
// request succeeded, so a status of 403 or 413 reaches the person as "HTTP 403" and nothing more; an ERR packet in a successful
// answer is printed as "fatal: remote error: <message>". The refusal is still counted by its outcome, and a caller that is not Git
// can tell it from a transfer by its content type.
func (s *Server) refuseTransfer(w http.ResponseWriter, c *call, outcome Outcome, msg string) {
	c.outcome = outcome
	h := w.Header()
	h.Set("Content-Type", "application/x-"+c.req.service+"-result")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	pkt := "ERR " + msg + "\n"
	if c.sideband {
		// A client that asked for sideband packets reads every packet as a band number and its data; band 3 is an error.
		pkt = "\x03" + msg + "\n"
	}
	_, err := fmt.Fprintf(w, "%04x%s", len(pkt)+4, pkt)
	note(s.log, "write a refusal", err)
}

// The answers that must not differ. An anonymous caller is given the first for a private repository and for one that does not
// exist, and for a write to a public one; a signed-in caller is given the second for a repository that is not theirs to see.
const (
	msgSignIn = "Authentication is required to use this repository. Sign in, and check the repository address."
	// msgNotMade is told only to a caller who may read the repository: it is not on this server.
	msgNotMade     = "This repository is not on the Git server: it is being made, or its making failed. Try again in a moment."
	msgNotFound    = "Repository not found. Check the address, and that your account may read the repository."
	msgAccessEnded = "Your access to this repository has ended, so the transfer was stopped."
)

// serve is the life of one request: it is screened, counted, authorized, opened, given a slot and served, and each step that
// refuses has answered by the time it says so. The request's total time starts before anyone is asked anything.
func (s *Server) serve(w *respWriter, r *http.Request, c *call) {
	protocol, limit, ok := s.screen(w, r, c)
	if !ok {
		return
	}
	total := s.totalTime(c)
	s.bindRequest(r, c, total)
	c.client = s.network.Client(r)
	c.secure = s.network.Secure(r)
	if !s.rateAllowed(w, c, "address "+addressKey(c.client)) {
		return
	}
	leave, ok := s.admit(w, c)
	if !ok {
		return
	}
	defer leave()
	if !s.authorize(w, r, c) || !s.rateAllowed(w, c, "caller "+c.caller) {
		return
	}
	s.boundAnonymous(c)
	lease, ok := s.lease(w, c)
	if !ok {
		return
	}
	defer lease.release()
	release, ok := s.takeSlot(w, c, lease)
	if !ok {
		return
	}
	defer release()
	leave()
	s.transfer(c.ctx, w, r, c, lease, protocol, limit)
}

var errServerStopped = errors.New("role: the Git server is stopping")

// valuesContext borrows the request's values for the worker. Consult the worker first so its cancellation cause stays its own.
type valuesContext struct {
	context.Context
	values context.Context
}

func (c valuesContext) Value(key any) any {
	if v := c.Context.Value(key); v != nil {
		return v
	}
	return c.values.Value(key)
}

func withRequestValues(worker, request context.Context) context.Context {
	return valuesContext{worker, request}
}

func isStopped(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// bindRequest gives a request both its own total-time context and the server's shutdown. The linking task is joined when the
// handler finishes, so no request-local watcher is left behind.
func (s *Server) bindRequest(r *http.Request, c *call, total time.Duration) {
	s.bindContext(r.Context(), c, total)
}

// bindContext is bindRequest for a request that is not an HTTP one: the context is the connection's.
func (s *Server) bindContext(parent context.Context, c *call, total time.Duration) context.Context {
	timed, cancelTime := context.WithTimeout(parent, total)
	ctx, cancel := context.WithCancelCause(timed)
	finished := make(chan struct{})
	task := spawn.Go(ctx, "git request shutdown", func(context.Context) error {
		defer close(finished)
		select {
		case <-s.stopped:
			cancel(errServerStopped)
		case <-ctx.Done():
		}
		return nil
	})
	c.ctx, c.abs = ctx, s.clock.Now().Add(total)
	c.cancel = func() {
		cancel(nil)
		cancelTime()
		<-finished
		if err := task.Wait(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("joining the request's shutdown link", "error", err)
		}
	}
	return ctx
}

// boundAnonymous gives a request of a caller with no sign-in the shorter total time.
func (s *Server) boundAnonymous(c *call) {
	if c.caller != "" || c.req.advertise || s.limits.AnonymousMaxDuration >= s.limits.MaxDuration {
		return
	}
	whole := c.cancel
	s.bindContext(c.ctx, c, s.limits.AnonymousMaxDuration)
	short := c.cancel
	c.cancel = func() {
		short()
		whole()
	}
}

// rateAllowed counts a request against the rate of one caller, which is an address before anyone is asked and the caller after.
// A request of an anonymous caller is counted by address only.
func (s *Server) rateAllowed(w http.ResponseWriter, c *call, key string) bool {
	if key == "caller " {
		return true
	}
	retry, ok := s.slots.allow(key)
	if ok {
		return true
	}
	w.Header().Set("Retry-After", fmt.Sprint(int(retry.Seconds())+1))
	s.refuse(w, c, OutcomeLimited, http.StatusTooManyRequests, fmt.Sprintf(
		"This caller is making requests faster than the %d a second this server allows. Slow down and try again in a moment; the administrator can raise the rate.", s.limits.RatePerCaller))
	return false
}

// admit counts the request as waiting to run, and refuses it when as many are waiting as may, before the authorizer, which may
// cost a query, is asked about it.
func (s *Server) admit(w http.ResponseWriter, c *call) (func(), bool) {
	leave, err := s.slots.admit()
	if err == nil {
		return leave, true
	}
	w.Header().Set("Retry-After", "30")
	s.refuse(w, c, OutcomeBusy, http.StatusServiceUnavailable, fmt.Sprintf(
		"This Git server is already holding %d requests that wait their turn. Try again in a minute.", s.limits.MaxPending))
	return func() {}, false
}

// lease takes the lease on the repository the request is for, which is the check that it is there and as the server made it, and
// answers when it is not.
func (s *Server) lease(w http.ResponseWriter, c *call) (*lease, bool) {
	l, err := s.storage.acquire(c.req.org, c.req.repo)
	if err != nil {
		s.unservable(w, c, err)
		return nil, false
	}
	return l, true
}

// recheck confirms, just before Git is started, that the repository is still the one the request was authorized for and is still as
// the server made it, configuration included: it is looked at before every run of Git, not only when the request began.
func (s *Server) recheck(w http.ResponseWriter, c *call, l *lease) bool {
	if err := l.verify(); err != nil {
		s.unservable(w, c, err)
		return false
	}
	return true
}

func (s *Server) startExpired(c *call) bool {
	return !c.startBy.IsZero() && !s.clock.Now().Before(c.startBy)
}

func (s *Server) refresh(ctx context.Context, w http.ResponseWriter, c *call) bool {
	decision, err := s.askAuthorizer(ctx, c.access)
	if s.startEnded(ctx, w, c) {
		return false
	}
	if err != nil {
		s.authFailed(w, c, err)
		return false
	}
	if decision.Verdict == Allow {
		org, repo := decision.Organization, decision.Repository
		if org == uuid.Nil && repo == uuid.Nil {
			org, repo = c.access.Organization, c.access.Repository
		}
		if org != c.req.org || repo != c.req.repo || decision.Caller != c.caller {
			s.authFailed(w, c, errors.New("refreshed access does not match the repository lease or caller slot"))
			return false
		}
	} else {
		// A fresh refusal keeps the lease's ids: only a fresh allow may name the repository.
		decision.Organization, decision.Repository = uuid.Nil, uuid.Nil
	}
	decision = s.applyDecision(c, decision)
	if decision.Verdict != Allow {
		s.answerNotAllowed(w, c, decision)
		return false
	}
	return true
}

// startEnded answers a refresh whose context ended, from the reason the staged work ended. A client that left a fetch or an
// advertisement is not answered; a push held by a worker runs under the server's life, so its client leaving does not end it.
func (s *Server) startEnded(ctx context.Context, w http.ResponseWriter, c *call) bool {
	if isStopped(s.stopped) {
		s.refuse(w, c, OutcomeError, http.StatusServiceUnavailable, "This Git server is stopping. Try again in a minute.")
		return true
	}
	if status, outcome, msg, ok := s.stageProblem(ctx); ok {
		s.refuse(w, c, outcome, status, msg)
		return true
	}
	if !s.clock.Now().Before(c.abs) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		s.refuse(w, c, OutcomeTimeout, http.StatusGatewayTimeout, fmt.Sprintf(
			"The request took longer than the %s one request may last, before the transfer began, and was ended. Try again in a moment.", s.totalTime(c)))
		return true
	}
	if ctx.Err() == nil {
		return false
	}
	c.outcome = OutcomeCanceled
	return true
}

// unservable answers a repository that cannot be served: a missing one as any missing repository is answered, and one that is not
// as the server made it, or that could not be looked at, as a failure of the server, with the reason kept in the server's log and
// none in the answer.
func (s *Server) unservable(w http.ResponseWriter, c *call, err error) {
	if errors.Is(err, ErrNotFound) {
		// The request was authorized against the repository's record, so it is one the platform keeps: the disk does not have it
		// (yet). A 404 would send the caller to check the name and the permission.
		w.Header().Set("Retry-After", "5")
		s.refuse(w, c, OutcomeBusy, http.StatusServiceUnavailable, msgNotMade)
		return
	}
	if errors.Is(err, ErrImportBusy) {
		w.Header().Set("Retry-After", "30")
		s.refuse(w, c, OutcomeBusy, http.StatusServiceUnavailable, "This repository is being imported and cannot be served until the import is over. Try again in a minute.")
		return
	}
	s.log.Error("opening a repository", "organization", c.req.org, "repository", c.req.repo, "error", err)
	s.refuse(w, c, OutcomeError, http.StatusInternalServerError, "This repository cannot be served right now. The server's log has the details.")
}

// screen reads the address, the headers and the declared size of a request, which says nothing of any repository: the same request
// for any ids is refused the same way. It returns the checked protocol value and the limit on the body.
func (s *Server) screen(w *respWriter, r *http.Request, c *call) (protocol string, limit int64, ok bool) {
	req, status, msg := parse(r)
	c.req = req
	if status != 0 {
		out := OutcomeBadRequest
		if status == http.StatusNotFound {
			out = OutcomeNotFound
		}
		if status == http.StatusMethodNotAllowed {
			w.Header().Set("Allow", "GET, POST")
		}
		s.refuse(w, c, out, status, msg)
		return "", 0, false
	}
	protocol, err := checkProtocol(r.Header.Get("Git-Protocol"))
	if err != nil {
		s.refuse(w, c, OutcomeBadRequest, http.StatusBadRequest,
			"The Git-Protocol header is not valid: it should be a list such as version=2. Update your Git client, or remove the setting that changes this header.")
		return "", 0, false
	}
	limit = s.limits.MaxFetchBytes
	if req.service == receivePack {
		limit = s.limits.MaxPushBytes
	}
	if !req.advertise {
		if status, msg = checkBody(r, req, limit); status != 0 {
			out := OutcomeBadRequest
			if status == http.StatusRequestEntityTooLarge {
				out = OutcomeTooLarge
			}
			s.refuse(w, c, out, status, msg)
			return "", 0, false
		}
	}
	return protocol, limit, true
}

// authorize puts the request to the Authorizer, within the request's time, and answers when it does not allow it.
func (s *Server) authorize(w *respWriter, r *http.Request, c *call) bool {
	req := c.req
	access := Access{Organization: req.org, Repository: req.repo, Operation: req.op(), Header: r.Header, RemoteAddr: r.RemoteAddr, Secure: c.secure}
	if c.client.IsValid() {
		access.ClientAddr = c.client.String()
	}
	c.access = access
	decision, err := s.askAuthorizer(c.ctx, access)
	if err != nil {
		if s.endedEarly(w, r, c) {
			return false
		}
		s.authFailed(w, c, err)
		return false
	}
	decision = s.applyDecision(c, decision)
	if decision.Verdict == Allow {
		return true
	}
	s.answerNotAllowed(w, c, decision)
	return false
}

// askAuthorizer puts one Access to the Authorizer, within the context's time and the bounded callback count.
func (s *Server) askAuthorizer(ctx context.Context, access Access) (Decision, error) {
	var decision Decision
	err := s.bounded(ctx, "git authorize", func(ctx context.Context) (err error) {
		decision, err = s.auth.Authorize(ctx, access)
		return err
	})
	if err != nil {
		return Decision{}, err
	}
	return decision, nil
}

// applyDecision records an Authorizer's answer on the call and returns it with its verdict normalized. A fresh pair of ids,
// when both are non-zero, replaces the provisional ids.
func (s *Server) applyDecision(c *call, decision Decision) Decision {
	switch decision.Verdict {
	case Allow, Deny, NotFound:
	default:
		s.log.Error("an authorizer gave an answer that is not allow, deny or not found", "verdict", int(decision.Verdict))
		decision.Verdict = NotFound
	}
	if decision.Organization != uuid.Nil && decision.Repository != uuid.Nil {
		c.req.org, c.req.repo = decision.Organization, decision.Repository
	}
	c.caller, c.verdict, c.notify, c.judge, c.startBy, c.still, c.version = decision.Caller, decision.Verdict, decision.Notify, decision.Judge, decision.StartBy, decision.Still, decision.RepositoryVersion
	return decision
}

// RateLimited is what an Authorizer returns when the caller's own limit is used: the request is answered 429 with Retry-After,
// not as a failure to check access.
type RateLimited struct{ RetryAfter time.Duration }

func (RateLimited) Error() string { return "role: the caller is over its limit" }

// CredentialRefused is what an Authorizer returns when the credential a connection signed in with is no longer accepted (a key that was
// removed, or has ended, since): the command is refused with a sentence, and logged as the refusal it is, not as a failure to check access.
type CredentialRefused struct{}

func (CredentialRefused) Error() string { return "role: the credential is no longer accepted" }

// authFailed answers an Authorizer that failed, with no detail in the answer; one that says the caller is over its limit
// (RateLimited) is answered 429 with Retry-After.
func (s *Server) authFailed(w http.ResponseWriter, c *call, err error) {
	var limited RateLimited
	if errors.As(err, &limited) {
		w.Header().Set("Retry-After", fmt.Sprint(int(limited.RetryAfter.Seconds())+1))
		s.refuse(w, c, OutcomeLimited, http.StatusTooManyRequests, "This credential is making requests faster than allowed. Slow down and try again in a moment.")
		return
	}
	s.log.Error("deciding who may use a repository", "error", err)
	s.refuse(w, c, OutcomeError, http.StatusServiceUnavailable, "Access to this repository could not be checked just now. Try again in a minute.")
}

var errCallbacksFull = errors.New("role: too many callbacks have not exited")

// bounded calls fn with ctx and returns its error, or ctx's when ctx ends first, whether or not fn heeds it: a callback that blocks
// cannot hold the request past its time. The callback count is held until fn actually returns, not merely until its context ends,
// so abandoned callbacks cannot grow without bound and Server.Wait can drain them. fn gives results through variables the caller
// reads only after bounded returns nil. A panic is a failure of the callback.
func (s *Server) bounded(ctx context.Context, name string, fn func(context.Context) error) error {
	if !s.callbacks.begin(s.stopped, s.limits.MaxPending) {
		return errCallbacksFull
	}
	return s.callbacks.runReserved(ctx, name, fn)
}

// endedEarly answers a request whose time is over, or whose client has gone, and says whether it did.
func (s *Server) endedEarly(w http.ResponseWriter, r *http.Request, c *call) bool {
	switch {
	case isStopped(s.stopped):
		s.refuse(w, c, OutcomeError, http.StatusServiceUnavailable, "This Git server is stopping. Try again in a minute.")
	case r.Context().Err() != nil:
		c.outcome = OutcomeCanceled
	case c.ctx.Err() != nil:
		s.refuse(w, c, OutcomeTimeout, http.StatusGatewayTimeout, fmt.Sprintf(
			"The request took longer than the %s one request may last, before the transfer began, and was ended. Try again in a moment.", s.totalTime(c)))
	default:
		return false
	}
	return true
}

// totalTime is the time one request of this kind may take in all.
func (s *Server) totalTime(c *call) time.Duration {
	if c.req.advertise {
		return s.limits.AdvertiseTimeout
	}
	return s.limits.MaxDuration
}

// answerNotAllowed gives the one answer for a repository the caller may not use. Whether the repository is missing or is private is
// told to no one who is not signed in, nor to a signed-in caller who may not read it (the Authorizer answers NotFound for them).
func (s *Server) answerNotAllowed(w http.ResponseWriter, c *call, d Decision) {
	switch {
	case d.Caller == "":
		s.refuse(w, c, OutcomeDenied, http.StatusUnauthorized, msgSignIn)
	case d.Verdict == NotFound:
		s.refuse(w, c, OutcomeNotFound, http.StatusNotFound, msgNotFound)
	case c.req.op() == Write:
		s.refuse(w, c, OutcomeDenied, http.StatusForbidden, "You may read this repository but not push to it. Ask a maintainer for write access.")
	default:
		s.refuse(w, c, OutcomeDenied, http.StatusForbidden, "You may not read this repository.")
	}
}

// takeSlot waits for one of the server's Git processes, within the caller's share, and answers when there is none. The wait ends
// when the request's time does, and when the repository is deleted.
func (s *Server) takeSlot(w *respWriter, c *call, l *lease) (func(), bool) {
	var release func()
	var err error
	if c.caller == "" {
		release, err = s.slots.acquireAnonymous(c.ctx, "anonymous "+addressKey(c.client), s.limits.QueueWait, l.gone())
	} else {
		release, err = s.slots.acquire(c.ctx, c.caller, s.limits.QueueWait, l.gone())
	}
	switch {
	case err == nil:
		return release, true
	case errors.Is(err, errGone):
		s.refuse(w, c, OutcomeNotFound, http.StatusNotFound, msgNotFound)
	case errors.Is(err, errCallerCap):
		w.Header().Set("Retry-After", "30")
		s.refuse(w, c, OutcomeBusy, http.StatusTooManyRequests, fmt.Sprintf(
			"You already have %d Git requests running on this server, which is the most one caller may have. Wait for one to finish and try again; the administrator can raise the per-caller limit.", s.limits.MaxPerCaller))
	case errors.Is(err, errBusy):
		w.Header().Set("Retry-After", "30")
		s.refuse(w, c, OutcomeBusy, http.StatusServiceUnavailable, fmt.Sprintf(
			"This Git server is serving its limit of %d requests and none became free within %s. Try again in a minute.", s.limits.MaxConcurrent, s.limits.QueueWait))
	default:
		c.outcome = OutcomeCanceled
		if errors.Is(err, context.DeadlineExceeded) {
			s.refuse(w, c, OutcomeTimeout, http.StatusGatewayTimeout, "The request took longer than one request may last while it waited for its turn. Try again in a moment.")
		}
	}
	return nil, false
}
