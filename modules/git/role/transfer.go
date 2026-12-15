package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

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
