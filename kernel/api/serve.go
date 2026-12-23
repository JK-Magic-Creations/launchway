package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// maxPath is the longest path the server looks at.
const maxPath = 2048

// reqState is what the server knows about one request while it is served.
type reqState struct {
	// reading is how the request's address was read, for the operator who asks.
	reading forwarded.Reading
	// id is the server's: it names the request in the answer, the logs, the ledger and the trail.
	id string
	// correlation is the X-Request-Id the caller sent, when it is plain: a value of the logs only, never an id of the ledger.
	correlation string
	method      string
	start       time.Time
	route       *route
	// mu guards principal and org: a step that the request has already given up on may still be finishing.
	mu          sync.Mutex
	principal   string
	org         string
	undeclared  string
	writeFailed bool
	// streamReason is why a stream ended, for the log.
	streamReason string
	// hold is what the request holds against the caps on streams; respond gives it back on every path out.
	hold *slotHold
	// flight holds what the request is counted against in the caps on requests being served.
	flight *slotHold
	// readBy gives the connection the time by which what is left of the request must have arrived.
	readBy func(time.Time) error
	// addr is the network address of the client.
	addr string
	// client is the client's own address as the server believes it, and peer the proxy it came through; both for the log.
	client, peer string
	// rate is the limit the request is nearest to using up, as the limiter said, for the RateLimit headers.
	rate RateDecision
}

// noteRate keeps the decision of the limit nearest to being used up, so the answer tells the caller about the one that will
// refuse it first.
func (rq *reqState) noteRate(d RateDecision) {
	if d.Limit <= 0 {
		return
	}
	rq.mu.Lock()
	defer rq.mu.Unlock()
	if rq.rate.Limit == 0 || d.Remaining < rq.rate.Remaining {
		rq.rate = d
	}
}

// rateNow reads the decision noted for the request.
func (rq *reqState) rateNow() RateDecision {
	rq.mu.Lock()
	defer rq.mu.Unlock()
	return rq.rate
}

func (rq *reqState) setPrincipal(id string) {
	rq.mu.Lock()
	rq.principal = id
	rq.mu.Unlock()
}

func (rq *reqState) setOrg(id string) {
	rq.mu.Lock()
	rq.org = id
	rq.mu.Unlock()
}

func (rq *reqState) who() (principal, org string) {
	rq.mu.Lock()
	defer rq.mu.Unlock()
	return rq.principal, rq.org
}

func requestIDPattern() *regexp.Regexp { return regexp.MustCompile(`^[A-Za-z0-9._-]{8,64}$`) }

// correlationID is the X-Request-Id the caller sent when it is plain, and "" when it is not (or absent): a value from outside is
// copied into the logs, so only a safe form is kept. It is never the request's id, which the server makes: a caller could send
// the id of another request, or one id with many.
func correlationID(r *http.Request) string {
	if v := r.Header.Get("X-Request-Id"); requestIDPattern().MatchString(v) {
		return v
	}
	return ""
}

// ServeHTTP serves one request. The order is fixed, and documented in the package documentation: request id, route, size
// check, then a task that runs authentication, rate limits, parameters, Organization, authorization, the body, idempotency and
// the handler under the class's timeout and a recover; then the answer is written once, logged, counted and audited.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	for _, m := range s.cfg.Protocols {
		if r.URL.Path == m.Prefix || strings.HasPrefix(r.URL.Path, m.Prefix+"/") {
			m.Handler.ServeHTTP(w, r)
			return
		}
	}
	if s.cfg.Web != nil && !apiPath(r.URL.Path) {
		s.serveWeb(w, r)
		return
	}
	rq := &reqState{id: uuid.NewString(), correlation: correlationID(r), method: r.Method, start: s.cfg.Clock.Now(), hold: &slotHold{}, flight: &slotHold{}}
	resp := s.respond(w, r, rq)
	closeEnded(w, r)
	resp.write(w, rq, s.doc.ResponseHeaders())
	s.after(r, rq, resp)
}

// closeEnded closes an HTTP/1 connection whose context has ended with the answer on it: every later request on it would begin
// ended, and a proxy sends other people's requests there. The connection's context is the parent of the request's, and nothing
// else ends it here. HTTP/2 has a context for each request.
func closeEnded(w http.ResponseWriter, r *http.Request) {
	if r.ProtoMajor == 1 && r.Context().Err() != nil {
		w.Header().Set("Connection", "close")
	}
}

type originKey struct{}

// serveWeb hands a request to the web application, which writes its own log line: the context says where the request came from.
func (s *Server) serveWeb(w http.ResponseWriter, r *http.Request) {
	from := s.network.Read(r)
	s.warnProxies(r)
	s.cfg.Web.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), originKey{}, from)))
}

// RequestOrigin is where a request the server handed to Config.Web came from.
func RequestOrigin(ctx context.Context) (forwarded.Reading, bool) {
	from, ok := ctx.Value(originKey{}).(forwarded.Reading)
	return from, ok
}

// warnProxies says, now and then, that requests do not come the way the proxies named say they should.
func (s *Server) warnProxies(r *http.Request) {
	if say := s.watch.Warning(s.network, r, s.cfg.Clock.Now()); say != "" {
		s.cfg.Logger.LogAttrs(r.Context(), slog.LevelWarn, say)
	}
}

// apiPath says a path belongs to the API: /v1 and everything under it.
func apiPath(p string) bool { return p == "/v1" || strings.HasPrefix(p, "/v1/") }

// respond makes the answer for a request.
func (s *Server) respond(w http.ResponseWriter, r *http.Request, rq *reqState) *response {
	defer rq.flight.Release()
	rc := http.NewResponseController(w)
	rq.readBy = rc.SetReadDeadline
	rt, values, refusal := s.admit(rc, r, rq)
	if refusal != nil {
		return refusal
	}
	defer rq.hold.Abandon()
	ctx, cancel := context.WithTimeout(r.Context(), rt.timeout)
	defer cancel()
	s.setDeadlines(ctx, rc, rt, r.ContentLength != 0)
	// The pipeline may end after its time is up and this request has stopped waiting: a file it opened then has nobody to take it,
	// and whichever of the two comes second closes it.
	var resp *response
	var handed sync.Mutex
	abandoned := false
	task := spawn.Go(ctx, "api-request", func(ctx context.Context) error {
		made := s.pipeline(ctx, r, rq, values)
		handed.Lock()
		defer handed.Unlock()
		if abandoned {
			s.discard(ctx, made)
			return nil
		}
		resp = made
		return nil
	})
	err := task.Wait(ctx)
	if err != nil {
		handed.Lock()
		abandoned = true
		s.discard(ctx, resp)
		resp = nil
		handed.Unlock()
	}
	var panicked *spawn.PanicError
	switch {
	case err == nil && resp.accepted != nil:
		return s.stream(w, r, rq, resp.accepted)
	case err == nil && resp.file != nil:
		closeEnded(w, r)
		return s.sendFile(w, rq, resp.file)
	case err == nil:
		return resp
	case errors.As(err, &panicked):
		s.cfg.Logger.LogAttrs(ctx, slog.LevelError, "handler panicked", slog.String("request_id", rq.id), slog.String("operation", rt.op.ID), slog.String("stack", string(panicked.Stack)))
		return s.problem(rq, internal())
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return s.problem(rq, NewError("timeout", timeoutOfAChange))
	}
	// The connection ended before the request did (the client left, or the read deadline of a slow one passed): nobody is
	// left to read the answer, and the log says what happened.
	return s.problem(rq, NewError("request_timeout", "The request was not completed."))
}

// discard closes the file of an answer that nobody will write.
func (s *Server) discard(ctx context.Context, resp *response) {
	if resp == nil || resp.file == nil {
		return
	}
	if err := resp.file.Close(); err != nil {
		s.cfg.Logger.LogAttrs(ctx, slog.LevelWarn, "close a file nobody takes", slog.Any("error", err))
	}
}

// admit does what is done before a request has its time: it names the client's address, counts it against the limit of that
// address (nobody is known yet), finds the route, checks the size the client announced and counts the request against the cap on
// requests being served. A refusal is the answer.
func (s *Server) admit(rc *http.ResponseController, r *http.Request, rq *reqState) (*route, map[string]string, *response) {
	rq.from(s.network.Client(r), forwarded.Peer(r))
	rq.reading = s.network.Read(r)
	s.warnProxies(r)
	if f, inner := innerFactOf(r.Context()); inner {
		// A request the endpoint made for a tool is counted against the address of the call that made it.
		rq.addr = f.address
	}
	if dl, ok := deadlineIn(r.Context(), writeTimeout); ok {
		if err := rc.SetWriteDeadline(dl); err != nil && !errors.Is(err, http.ErrNotSupported) {
			s.cfg.Logger.LogAttrs(r.Context(), slog.LevelDebug, "write deadline", slog.Any("error", err))
		}
	}
	rt, values, merr := s.match(r)
	if merr != nil {
		if refused := s.addressRefusal(r.Context(), rq); refused != nil {
			return nil, nil, refused
		}
		return nil, nil, s.matchProblem(rq, merr)
	}
	rq.route = rt
	// Nobody is known yet, so what a route that needs no credential gets is counted against the address. A route that needs
	// one is counted against its caller once the credential is accepted, and against the address only when it is not.
	if rt.op.Auth == "none" {
		if refused := s.addressRefusal(r.Context(), rq); refused != nil {
			return nil, nil, refused
		}
	}
	if r.ContentLength > rt.class.MaxBodyBytes {
		return nil, nil, s.problem(rq, NewError("payload_too_large", "The body is larger than this route allows."))
	}
	if rt.op.Auth != "none" {
		release, ok := s.flight.enter("")
		if !ok {
			return nil, nil, s.problem(rq, NewError("unavailable", "The server is busy. Try again.").WithRetryAfter(1))
		}
		rq.flight.add(release)
	}
	return rt, values, nil
}

// enterAnonymous counts a request that needs no credential against the cap of all of them and the share of its address.
func (s *Server) enterAnonymous(rq *reqState) bool {
	mine, ok := s.anonymous.enter(rq.addr)
	if !ok {
		return false
	}
	all, ok := s.anonymous.enter("")
	if !ok {
		mine()
		return false
	}
	rq.flight.add(mine)
	rq.flight.add(all)
	return true
}

// The longest a request that needs no credential waits for a place to run in.
const anonymousWait = 100 * time.Millisecond

// takesAnonymousSlot says whether a request of the route runs in the places of those that need no credential: all of them but
// health, readiness and the contract. Health and the contract are answered from memory; readiness from the answer kept of the
// last check, or by one check at a time, which the others wait for only as long as their requests live (readyCache).
func takesAnonymousSlot(rt *route) bool {
	switch rt.op.ID {
	case "getHealth", "getReadiness", "getContract":
		return false
	}
	return rt.op.Auth == "none"
}

// waitAnonymous is enterAnonymous that waits a moment for a place.
func (s *Server) waitAnonymous(ctx context.Context, rq *reqState) bool {
	ctx, cancel := context.WithTimeout(ctx, anonymousWait)
	defer cancel()
	for {
		room := s.anonymous.room()
		if s.enterAnonymous(rq) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-room:
		}
	}
}

// holdBody takes in a body about to be read of a request that needs no credential: it gets a short time to arrive, and is
// dropped when the pool is full and its sender holds most. done gives its place back, and no time: of a body that came whole
// net/http has taken the time away, and one that did not keeps the short time, so the answer does not wait for the rest of it.
// The place is given back also when the request ends.
func (s *Server) holdBody(ctx context.Context, rq *reqState) (done func()) {
	if rq.readBy == nil {
		return func() {}
	}
	readBy := func(at time.Time) {
		if err := rq.readBy(at); err != nil && !errors.Is(err, http.ErrNotSupported) {
			s.cfg.Logger.LogAttrs(ctx, slog.LevelDebug, "read deadline", slog.Any("error", err))
		}
	}
	if dl, ok := deadlineIn(ctx, anonymousBodyTime); ok {
		readBy(dl)
	}
	release := s.bodies.enter(rq.addr, func() { readBy(time.Unix(1, 0)) })
	rq.flight.add(release)
	return release
}

// from notes where a request came from: the address it is counted against, and for the log the client's own and, when a proxy
// stood between, the proxy's.
func (rq *reqState) from(client, peer netip.Addr) {
	rq.addr = addressOfPeer(client)
	if client.IsValid() {
		rq.client = client.String()
	}
	if peer.IsValid() && peer != client {
		rq.peer = peer.String()
	}
}

// addresses are the log attributes of where the request came from.
func (rq *reqState) addresses() []slog.Attr {
	attrs := []slog.Attr{slog.String("client", rq.client)}
	if rq.peer != "" {
		attrs = append(attrs, slog.String("peer", rq.peer))
	}
	return attrs
}

// countNobody counts a request of nobody known against its address and then its site. The site is asked only of an address
// within its own limit, so one network cannot use up its neighbours'. The decision noted for the answer's headers is the
// address's.
func (s *Server) countNobody(ctx context.Context, rq *reqState) RateDecision {
	d := s.cfg.Limiter.Allow(ctx, RateKey{Address: rq.addr})
	rq.noteRate(d)
	if site := siteOf(rq.addr); d.Allowed && site != rq.addr {
		d = s.cfg.Limiter.Allow(ctx, RateKey{Site: site})
	}
	return d
}

// addressRefusal counts a request that is from nobody known against its network address and answers 429 when the address has
// made too many.
func (s *Server) addressRefusal(ctx context.Context, rq *reqState) *response {
	d := s.countNobody(ctx, rq)
	if d.Allowed {
		return nil
	}
	return s.problem(rq, NewError("rate_limited", "Too many requests from this address. Try again later.").WithRetryAfter(int(d.RetryAfter.Seconds())+1))
}

// setDeadlines gives the connection the times of the route: the body must arrive before the answer is due, so a slow client is
// told it was too slow (408) and not that the server was; an ordinary answer must be written within its class's time and a margin.
//
// A request with no body is given no time to read. net/http is by then reading the connection to hear whether the client leaves,
// and a time that passes there ends the context of the connection, not of the request: every later request on it, which may be
// another person's when a proxy sends them, begins ended. Once a body has been read, net/http takes the time away itself and
// nothing here gives it back.
func (s *Server) setDeadlines(ctx context.Context, rc *http.ResponseController, rt *route, body bool) {
	dl, ok := ctx.Deadline()
	if !ok {
		return
	}
	if body {
		if err := rc.SetReadDeadline(dl.Add(-rt.timeout / 4)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			s.cfg.Logger.LogAttrs(ctx, slog.LevelDebug, "read deadline", slog.Any("error", err))
		}
	}
	if rt.stream != nil {
		return
	}
	if err := rc.SetWriteDeadline(dl.Add(writeMargin)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		s.cfg.Logger.LogAttrs(ctx, slog.LevelDebug, "write deadline", slog.Any("error", err))
	}
}

// matchError is why a request matched no route.
type matchError struct {
	status  int
	allowed []string
}

func (s *Server) matchProblem(rq *reqState, m *matchError) *response {
	switch m.status {
	case http.StatusBadRequest:
		return s.problem(rq, badRequest("The path is not valid.", nil))
	case http.StatusMethodNotAllowed:
		resp := s.problem(rq, NewError("method_not_allowed", "This route does not take this method."))
		resp.allow = joinMethods(m.allowed)
		return resp
	}
	return s.problem(rq, notFound())
}

// match finds the route of a request from the escaped path: segment by segment, so an encoded slash is part of a value and
// never a separator, and nothing is cleaned, redirected or decoded twice. A segment that decodes to a slash, a backslash or a
// control character is refused.
func (s *Server) match(r *http.Request) (*route, map[string]string, *matchError) {
	raw := r.URL.EscapedPath()
	if len(raw) > maxPath || !strings.HasPrefix(raw, "/") {
		return nil, nil, &matchError{status: http.StatusBadRequest}
	}
	parts := strings.Split(raw[1:], "/")
	decoded := make([]string, len(parts))
	for i, p := range parts {
		d, err := url.PathUnescape(p)
		if err != nil || strings.ContainsAny(d, "/\\") || hasControl(d) {
			return nil, nil, &matchError{status: http.StatusBadRequest}
		}
		decoded[i] = d
	}
	var allowed []string
	for _, rt := range s.routes[len(decoded)] {
		values, ok := fit(rt, decoded)
		if !ok {
			continue
		}
		if rt.op.Method == r.Method {
			return rt, values, nil
		}
		allowed = append(allowed, rt.op.Method)
	}
	if len(allowed) > 0 {
		sort.Strings(allowed)
		return nil, nil, &matchError{status: http.StatusMethodNotAllowed, allowed: allowed}
	}
	return nil, nil, &matchError{status: http.StatusNotFound}
}

func hasControl(s string) bool {
	for _, c := range s {
		if c < 0x20 || c == 0x7f {
			return true
		}
	}
	return false
}

func fit(rt *route, parts []string) (map[string]string, bool) {
	values := map[string]string{}
	for i, seg := range rt.segs {
		switch {
		case seg.Param && parts[i] != "":
			values[seg.Text] = parts[i]
		case !seg.Param && seg.Text == parts[i]:
		default:
			return nil, false
		}
	}
	return values, true
}

// noteAttrs are the log attributes of what happened to the request besides its answer, each only when it did.
func (rq *reqState) noteAttrs() []slog.Attr {
	var attrs []slog.Attr
	if rq.correlation != "" {
		attrs = append(attrs, slog.String("correlation_id", rq.correlation))
	}
	if rq.undeclared != "" {
		attrs = append(attrs, slog.String("undeclared_code", rq.undeclared))
	}
	if rq.streamReason != "" {
		attrs = append(attrs, slog.String("stream_reason", rq.streamReason))
	}
	if rq.writeFailed {
		attrs = append(attrs, slog.Bool("write_failed", true))
	}
	return attrs
}

// mcpAttrs is what the endpoint of the tools says of a call it made. The name of the client is what it called itself, which nobody
// checked.
func mcpAttrs(ctx context.Context) []slog.Attr {
	f, inner := innerFactOf(ctx)
	if !inner {
		return nil
	}
	return []slog.Attr{slog.String("mcp_tool", f.tool), slog.String("mcp_client_hint", f.client)}
}

// after logs, counts and audits a request that has been answered.
func (s *Server) after(r *http.Request, rq *reqState, resp *response) {
	elapsed := s.cfg.Clock.Since(rq.start)
	opID := ""
	if rq.route != nil {
		opID = rq.route.op.ID
	}
	level := slog.LevelInfo
	switch {
	case resp.status >= 500:
		level = slog.LevelError
	case opID == "getHealth" || opID == "getReadiness":
		level = slog.LevelDebug
	}
	who, org := rq.who()
	attrs := []slog.Attr{
		slog.String("request_id", rq.id), slog.String("method", rq.method), slog.String("operation", opID),
		slog.Int("status", resp.status), slog.Duration("duration", elapsed), slog.Int64("bytes", max(int64(len(resp.body)), resp.sent)),
		slog.String("principal", who), slog.String("organization", org),
	}
	attrs = append(attrs, rq.addresses()...)
	attrs = append(attrs, rq.noteAttrs()...)
	attrs = append(attrs, mcpAttrs(r.Context())...)
	if resp.problem != nil {
		attrs = append(attrs, slog.String("code", resp.problem.code), slog.Any("error", resp.problem))
	}
	s.cfg.Logger.LogAttrs(r.Context(), level, "request", attrs...)
	s.cfg.Metrics.ObserveRequest(RequestObservation{OperationID: opID, Method: rq.method, Status: resp.status, Duration: elapsed, ResponseBytes: int(max(int64(len(resp.body)), resp.sent))})
	if safeMethod(rq.method) || resp.streamed {
		return
	}
	outcome := "succeeded"
	switch {
	case resp.status >= 500:
		outcome = "failed"
	case resp.status >= 400:
		outcome = "rejected"
	}
	rec := AuditRecord{RequestID: rq.id, OperationID: opID, Method: rq.method, Principal: who, Organization: org, Outcome: outcome, Status: resp.status, At: s.cfg.Clock.Now()}
	if err := s.cfg.Auditor.Record(r.Context(), rec); err != nil {
		s.cfg.Logger.LogAttrs(r.Context(), slog.LevelError, "audit failed", slog.String("request_id", rq.id), slog.Any("error", err))
	}
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}
