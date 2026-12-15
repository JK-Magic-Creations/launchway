package role

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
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
	// Clock moves the connection's deadlines and times each request: clock.Real() in the server's wiring. A deadline is set on a
	// real connection, so the clock must be one that moves with the machine's.
	Clock clock.Clock
	// Pacer sets how often a transfer is checked for progress. Nil is the machine's clock.
	Pacer  wait.Pacer
	Logger *slog.Logger
	Limits Limits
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
	storage *Storage
	auth    Authorizer
	notify  Notifier
	gate    Gate
	observe Observer
	clock   clock.Clock
	pacer   wait.Pacer
	log     *slog.Logger
	limits  Limits
	realm   string
	slots   *limiter
}

// NewServer makes a Server.
func NewServer(c Config) (*Server, error) {
	if c.Storage == nil || c.Authorizer == nil || c.Clock == nil {
		return nil, errors.New("role: a Server needs a Storage, an Authorizer and a Clock")
	}
	limits, err := c.Limits.withDefaults()
	if err != nil {
		return nil, err
	}
	s := &Server{storage: c.Storage, auth: c.Authorizer, notify: c.Notifier, gate: c.Gate, observe: c.Observer, clock: c.Clock,
		pacer: c.Pacer, log: c.Logger, limits: limits, realm: c.Realm, slots: newLimiter(limits.MaxConcurrent, limits.MaxPerCaller)}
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

// call is what one request did, for its Observation.
type call struct {
	req     request
	outcome Outcome
	caller  string
	verdict Verdict
	// told says the reason a push was stopped was put into the answer already.
	told atomic.Bool
	// sideband says a push asked for sideband packets, which changes how an error is sent to it.
	sideband bool
	in       atomic.Int64
	out      *atomic.Int64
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
	c := &call{outcome: OutcomeError, out: new(atomic.Int64)}
	s.serve(w, r, c)
	if s.observe == nil {
		return
	}
	svc := strings.TrimPrefix(c.req.service, "git-")
	s.observe.Observe(Observation{Transport: TransportHTTPS, Service: svc, Advertise: c.req.advertise, Outcome: c.outcome,
		Status: w.status, Duration: s.clock.Since(start), BytesIn: c.in.Load(), BytesOut: c.out.Load(),
		Organization: c.req.org, Repository: c.req.repo, Caller: c.caller, Verdict: c.verdict})
}

// note logs a failure the server can do nothing about (a connection that went away while it was being answered), at a level that
// is off in production, so that it is recorded and not lost.
func note(log *slog.Logger, what string, err error) {
	if err != nil {
		log.Debug("ignored a failure", "while", what, "error", err)
	}
}

// refuse answers with a status and a sentence. The sentence is plain text. For a transfer (the POST of a fetch or a push) that Git
// started, a refusal that the person can act on is sent as refuseTransfer does, so that Git shows it.
func (s *Server) refuse(w http.ResponseWriter, c *call, outcome Outcome, status int, msg string) {
	if c.req.service != "" && !c.req.advertise {
		switch status {
		case http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusRequestEntityTooLarge:
			s.refuseTransfer(w, c, outcome, msg)
			return
		}
	}
	c.outcome = outcome
	h := w.Header()
	h.Del("Content-Encoding")
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	if status == http.StatusUnauthorized {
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
	msgSignIn   = "Authentication is required to use this repository. Sign in, and check the repository address."
	msgNotFound = "Repository not found. Check the address, and that your account may read the repository."
)

// serve is the life of one request: it is screened, authorized, opened, given a slot and served, and each step that refuses has
// answered by the time it says so.
func (s *Server) serve(w *respWriter, r *http.Request, c *call) {
	protocol, limit, ok := s.screen(w, r, c)
	if !ok || !s.authorize(w, r, c) {
		return
	}
	lease, ok := s.lease(w, c)
	if !ok {
		return
	}
	defer lease.release()
	release, ok := s.takeSlot(w, r, c, lease)
	if !ok {
		return
	}
	defer release()
	if !s.recheck(w, c, lease) {
		return
	}
	s.transfer(w, r, c, lease, protocol, limit)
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

// recheck confirms, once the request has its turn, that the repository is still the one it was authorized for.
func (s *Server) recheck(w http.ResponseWriter, c *call, l *lease) bool {
	if err := l.verify(); err != nil {
		s.unservable(w, c, err)
		return false
	}
	return true
}

// unservable answers a repository that cannot be served: a missing one as any missing repository is answered, and one that is not
// as the server made it, or that could not be looked at, as a failure of the server, with the reason kept in the server's log and
// none in the answer.
func (s *Server) unservable(w http.ResponseWriter, c *call, err error) {
	if errors.Is(err, ErrNotFound) {
		s.refuse(w, c, OutcomeNotFound, http.StatusNotFound, msgNotFound)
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

// authorize puts the request to the Authorizer and answers when it does not allow it.
func (s *Server) authorize(w *respWriter, r *http.Request, c *call) bool {
	req := c.req
	decision, err := s.auth.Authorize(r.Context(), Access{Organization: req.org, Repository: req.repo, Operation: req.op(),
		Header: r.Header, RemoteAddr: r.RemoteAddr, Secure: r.TLS != nil})
	if err != nil {
		s.log.Error("deciding who may use a repository", "error", err)
		s.refuse(w, c, OutcomeError, http.StatusServiceUnavailable, "Access to this repository could not be checked just now. Try again in a minute.")
		return false
	}
	c.caller, c.verdict = decision.Caller, decision.Verdict
	switch decision.Verdict {
	case Allow:
		return true
	case Deny, NotFound:
	default:
		s.log.Error("an authorizer gave an answer that is not allow, deny or not found", "verdict", int(decision.Verdict))
		decision.Verdict = NotFound
	}
	s.answerNotAllowed(w, c, decision)
	return false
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

// takeSlot waits for one of the server's Git processes, within the caller's share, and answers when there is none.
func (s *Server) takeSlot(w *respWriter, r *http.Request, c *call, l *lease) (func(), bool) {
	key := c.caller
	if key == "" {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		key = "anonymous " + host
	}
	release, err := s.slots.acquire(r.Context(), key, s.limits.QueueWait, l.gone())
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
	}
	return nil, false
}
