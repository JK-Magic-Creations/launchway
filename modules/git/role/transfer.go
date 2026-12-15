package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// parse reads the address and the method. It returns a status and a message when the request is not one the server serves, and
// says nothing of any repository.
func parse(r *http.Request) (request, int, string) {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 3)
	if len(parts) != 3 || !strings.HasSuffix(parts[1], ".git") {
		return request{}, http.StatusNotFound, msgNotFound
	}
	org, okOrg := canonicalID(parts[0])
	repo, okRepo := canonicalID(strings.TrimSuffix(parts[1], ".git"))
	if !okOrg || !okRepo {
		return request{}, http.StatusNotFound, msgNotFound
	}
	req := request{org: org, repo: repo}
	query := r.URL.Query()
	if hasCredential(query) {
		return req, http.StatusBadRequest, "A credential in the address is refused, because addresses are written to logs and shell history. Give Git the credential through a credential helper, or send it in an Authorization header."
	}
	service, advertise, status, msg := route(r.Method, parts[2], query)
	req.service, req.advertise = service, advertise
	return req, status, msg
}

// hasCredential says the query holds a name that carries a credential.
func hasCredential(query url.Values) bool {
	for k := range query {
		switch strings.ToLower(k) {
		case "token", "access_token", "private_token", "password", "api_key":
			return true
		}
	}
	return false
}

const msgDumb = "This server speaks the smart HTTP protocol only, and a client that asks for the plain \"dumb\" protocol, one file of the repository at a time, is refused. Update your Git client."

// route says which service a method and the rest of the path ask for. The service it returns is always one of the two constants,
// never text of the request.
func route(method, tail string, query url.Values) (service string, advertise bool, status int, msg string) {
	switch {
	case tail == "info/refs" && method == http.MethodGet:
		switch query.Get("service") {
		case uploadPack:
			return uploadPack, true, 0, ""
		case receivePack:
			return receivePack, true, 0, ""
		}
		return "", true, http.StatusForbidden, msgDumb
	case tail == uploadPack && method == http.MethodPost:
		return uploadPack, false, 0, ""
	case tail == receivePack && method == http.MethodPost:
		return receivePack, false, 0, ""
	case tail == uploadPack || tail == receivePack || tail == "info/refs":
		return "", false, http.StatusMethodNotAllowed, "This address answers GET for the list of refs and POST for the transfer."
	case method == http.MethodGet:
		return "", false, http.StatusForbidden, msgDumb
	}
	return "", false, http.StatusNotFound, msgNotFound
}

// canonicalID reads a UUID in the one form the server writes: lower case, with dashes.
func canonicalID(s string) (uuid.UUID, bool) {
	id, err := uuid.Parse(s)
	if err != nil || id == uuid.Nil || id.String() != s {
		return uuid.Nil, false
	}
	return id, true
}

// checkBody checks the headers of a transfer request, before anything is read.
func checkBody(r *http.Request, req request, limit int64) (int, string) {
	want := "application/x-" + req.service + "-request"
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != want {
		return http.StatusUnsupportedMediaType, "The request is not a " + req.service + " request: its content type should be " + want + ". Use a Git client."
	}
	switch strings.ToLower(r.Header.Get("Content-Encoding")) {
	case "", "gzip":
	default:
		return http.StatusUnsupportedMediaType, "The request body uses an encoding the server does not read. Git sends it plain or gzip."
	}
	if r.ContentLength > limit {
		return http.StatusRequestEntityTooLarge, tooLargeMessage(req, limit)
	}
	return 0, ""
}

func tooLargeMessage(req request, limit int64) string {
	if req.service == receivePack {
		return fmt.Sprintf("This push is larger than the %s a single push may be on this server, and nothing was changed. Push less at a time: push a branch in steps (git push origin <older-commit>:refs/heads/<branch> and then the rest), or remove large files from the history. The administrator can raise the push size limit.", sizeText(limit))
	}
	return fmt.Sprintf("The fetch request is larger than the %s this server reads for the list of what a client wants. Ask for fewer refs at a time, or fetch with a depth or a filter (git fetch --depth 1, git clone --filter=blob:none).", sizeText(limit))
}

// transfer runs Git for an allowed request and streams the answer.
func (s *Server) transfer(w *respWriter, r *http.Request, c *call, l *lease, protocol string, limit int64) {
	path := l.path
	req := c.req
	timeout := s.limits.MaxDuration
	if req.advertise {
		timeout = s.limits.AdvertiseTimeout
	}
	ctx, cancelTimeout := context.WithTimeout(r.Context(), timeout)
	defer cancelTimeout()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	touch, stop := watchIdle(ctx, cancel, s.log, s.clock, s.pacer, s.limits.IdleTimeout)
	defer stop()

	d := deadlines{rc: http.NewResponseController(w), clock: s.clock, idle: s.limits.IdleTimeout, touch: touch, log: s.log}
	out := &streamWriter{w: w, d: d, log: s.log}
	c.out = &out.n

	var stdin io.Reader
	var track *trackReader
	var push pushRequest
	if !req.advertise {
		var closeBody func()
		stdin, track, push, closeBody = s.readRequest(w, r, c, d, limit)
		if closeBody != nil {
			defer closeBody()
		}
		if stdin == nil {
			return
		}
	}
	prepareAnswer(w, out, req, protocol)
	var rep *report
	if req.service == receivePack && !req.advertise {
		rep = newReport(push.sideband)
		out.tee, out.boundary = rep.write, rep.atBoundary
		if track != nil && push.sideband {
			track.onTooLarge = func() { tellTooLarge(c, out, limit) }
		}
	}

	var stderr bytes.Buffer
	runErr := s.storage.git.runner.Run(ctx, s.storage.git.process(command(req, path, protocol, limit), stdin, out, &limitedBuffer{buf: &stderr, max: 64 << 10}))
	if rep != nil {
		s.notifyPush(ctx, c, push, rep)
	}
	if runErr == nil {
		c.outcome = OutcomeOK
		return
	}
	s.failed(ctx, w, r, c, track, runErr, stderr.String(), limit)
}

// command is the git command for a request.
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
		cmd.maxInput = limit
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

// tellTooLarge puts the reason a push was stopped into Git's own answer. Git only says that its input ended early; a client that
// reads sideband packets shows band 3 as the remote's error, so the reason and what to do about it are said between Git's packets.
func tellTooLarge(c *call, out *streamWriter, limit int64) {
	pkt := "\x03" + tooLargeMessage(c.req, limit) + "\n"
	c.told.Store(true)
	out.inject([]byte(fmt.Sprintf("%04x%s", len(pkt)+4, pkt)))
}

// notifyPush tells the Notifier the refs Git reported as updated.
func (s *Server) notifyPush(ctx context.Context, c *call, push pushRequest, rep *report) {
	applied := rep.applied(push.updates)
	if s.notify == nil || len(applied) == 0 {
		return
	}
	p := Push{Organization: c.req.org, Repository: c.req.repo, Caller: c.caller, Updates: applied}
	if err := s.notify.PushReceived(ctx, p); err != nil {
		s.log.Error("telling that a push was received", "organization", c.req.org, "repository", c.req.repo, "error", err)
	}
}

// readRequest opens the body of a transfer request: the limits on its size, as sent and as inflated, the check that it is the
// Git protocol, and for a push the read of the refs it names and the Gate. It returns the stream Git is to read, or nil when it has
// already answered.
func (s *Server) readRequest(w *respWriter, r *http.Request, c *call, d deadlines, limit int64) (io.Reader, *trackReader, pushRequest, func()) {
	var in io.Reader = &progressReader{r: http.MaxBytesReader(w, r.Body, limit), d: d, n: &c.in}
	var closeBody func()
	if strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") {
		inflated, gz, err := inflate(in, limit)
		if err != nil {
			s.refuse(w, c, OutcomeBadRequest, http.StatusBadRequest, "The request body is not valid gzip. Use a Git client.")
			return nil, nil, pushRequest{}, nil
		}
		in, closeBody = inflated, func() { note(s.log, "close the gzip reader", gz.Close()) }
	}
	track := &trackReader{r: in}
	if c.req.service == uploadPack {
		stdin, err := checkFirstPacket(track)
		if err != nil {
			s.badBody(w, c, track, err, limit)
			return nil, nil, pushRequest{}, closeBody
		}
		return stdin, track, pushRequest{}, closeBody
	}
	push, err := readPushRequest(track, s.limits.MaxCommandBytes)
	if err != nil {
		s.badBody(w, c, track, err, limit)
		return nil, nil, pushRequest{}, closeBody
	}
	c.sideband = push.sideband
	if !s.allowPush(w, r, c, push) {
		return nil, nil, pushRequest{}, closeBody
	}
	return io.MultiReader(bytes.NewReader(push.head), track), track, push, closeBody
}

// allowPush checks a push's list of refs against what the server needs of it and against the Gate, and answers when it refuses.
func (s *Server) allowPush(w http.ResponseWriter, r *http.Request, c *call, push pushRequest) bool {
	if !push.reportStatus {
		s.refuse(w, c, OutcomeBadRequest, http.StatusBadRequest, "This push did not ask the server for the status of each ref, which the server needs to record what moved. Update your Git client.")
		return false
	}
	if s.gate == nil {
		return true
	}
	err := s.gate.BeforePush(r.Context(), Push{Organization: c.req.org, Repository: c.req.repo, Caller: c.caller, Updates: push.updates})
	var refusal *Refusal
	switch {
	case err == nil:
		return true
	case errors.As(err, &refusal):
		s.refuse(w, c, OutcomeRefused, http.StatusForbidden, refusal.Message)
	default:
		s.log.Error("judging a push", "organization", c.req.org, "repository", c.req.repo, "error", err)
		s.refuse(w, c, OutcomeError, http.StatusServiceUnavailable, "The rules for this repository could not be checked just now, so the push was refused. Try again in a minute.")
	}
	return false
}

// badBody answers a body that could not be read as the start of a request, from the reason it could not.
func (s *Server) badBody(w *respWriter, c *call, track *trackReader, err error, limit int64) {
	switch {
	case errors.Is(err, errTooManyUpdates):
		s.refuse(w, c, OutcomeTooLarge, http.StatusRequestEntityTooLarge, fmt.Sprintf(
			"This push names more refs than the %s the server reads before it starts. Push fewer refs at a time (for example, tags in several batches).", sizeText(s.limits.MaxCommandBytes)))
	case isTooLarge(track.err):
		s.refuse(w, c, OutcomeTooLarge, http.StatusRequestEntityTooLarge, tooLargeMessage(c.req, limit))
	case track.err != nil:
		s.refuse(w, c, OutcomeBadRequest, http.StatusBadRequest, "The request body could not be read: the client stopped sending or the connection was too slow.")
	default:
		s.refuse(w, c, OutcomeBadRequest, http.StatusBadRequest, "The request is not a "+c.req.service+" request of the Git protocol. Use a Git client.")
	}
}

func isTooLarge(err error) bool {
	var big *http.MaxBytesError
	return errors.Is(err, errTooLarge) || errors.As(err, &big)
}

// failed answers a Git process that ended badly: with a status and a sentence when nothing has been sent, and otherwise by ending the
// connection, so the client sees a transfer that failed and not one that was cut short and looks complete.
func (s *Server) failed(ctx context.Context, w *respWriter, r *http.Request, c *call, track *trackReader, runErr error, stderr string, limit int64) {
	status, outcome, msg := s.classify(ctx, r, c, track, limit)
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
	if c.told.Load() {
		return // the reason was put into Git's own answer, which ended with its own error: the client can read it to its end
	}
	if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
		note(s.log, "end a connection after a failed transfer", conn.Close())
	}
}

// classify says how a transfer that failed ended, from what was seen while it ran.
func (s *Server) classify(ctx context.Context, r *http.Request, c *call, track *trackReader, limit int64) (int, Outcome, string) {
	switch {
	case errors.Is(context.Cause(ctx), errIdle):
		return http.StatusGatewayTimeout, OutcomeTimeout, fmt.Sprintf("The transfer made no progress for %s and was ended. Check the connection and try again.", s.limits.IdleTimeout)
	case errors.Is(ctx.Err(), context.DeadlineExceeded) && c.req.advertise:
		return http.StatusGatewayTimeout, OutcomeTimeout, fmt.Sprintf("Listing the refs took longer than %s and was ended. Try again; if it keeps happening the repository has too many refs, and the administrator can raise the advertisement limit.", s.limits.AdvertiseTimeout)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return http.StatusGatewayTimeout, OutcomeTimeout, fmt.Sprintf("The transfer took longer than the %s one request may last and was ended. Try again; a fetch continues from what Git already has, and a push can be made in smaller steps.", s.limits.MaxDuration)
	case r.Context().Err() != nil:
		return 499, OutcomeCanceled, "The client went away."
	case track != nil && isTooLarge(track.err):
		return http.StatusRequestEntityTooLarge, OutcomeTooLarge, tooLargeMessage(c.req, limit)
	case !c.req.advertise:
		return http.StatusBadRequest, OutcomeBadRequest, "Git could not process the request. Try again with a current Git client; if it keeps failing the repository may be damaged, and the server's log has the details."
	}
	return http.StatusInternalServerError, OutcomeError, "Something went wrong on the server while it ran Git. The server's log has the details."
}
