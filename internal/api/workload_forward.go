package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/deploy/inspect"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

// A pod's port in the browser. Opening the port gives the person a one-time
// start address, /access/f/start/TOKEN. Using it (once, within two minutes)
// sets a cookie that is HttpOnly, SameSite=Strict and scoped to the path of
// that one session, /access/f/s/SESSION/, and redirects there. The cookie,
// not the address, is the permission from then on, so a copy of the address
// is worthless after its first use. Each request the browser makes under the
// path is passed to the pod through the deploy runner and the answer comes
// back the same way; the grant is checked again at least every minute, and
// a person whose access ends, or whose sign-in ends, loses the port.
//
// A pod's page must not share an origin with Launchway. With
// workload_access.forward_origin set, the pages are served from that
// origin alone (and Launchway's own origin refuses them). Without it they
// are served on Launchway's origin sandboxed (an empty origin: no cookies,
// storage or API of the server), scripts are refused unless the request is a
// top-level navigation, and headers that would let the page act beyond
// itself are dropped. That mode is for a quick look at a self-contained
// page, not for production.

const (
	forwardStartPrefix = "/access/f/start/"
	forwardPathPrefix  = "/access/f/s/"
	forwardCookie      = "lw_fwd"
	forwardWait        = 60 * time.Second
	forwardStartFor    = 2 * time.Minute
	forwardRecheck     = 60 * time.Second
	forwardPiece       = 32 << 10 // raw bytes of a request body in one frame
)

func (s *Server) forwardKey(ctx context.Context) ([]byte, error) {
	v, err := s.sharedSecret(ctx, "access_forward_key")
	if err != nil {
		return nil, err
	}
	return []byte(v), nil
}

// signForward makes a token for a purpose ("start" or "cookie").
func signForward(key []byte, purpose, sid string, exp int64) string {
	payload := sid + "." + strconv.FormatInt(exp, 36)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("launchway pod port v2 " + purpose + "\x00" + payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:24])
}

func checkForward(key []byte, purpose, token string, now time.Time) (string, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || len(token) > 200 {
		return "", false
	}
	exp, err := strconv.ParseInt(parts[1], 36, 64)
	if err != nil || now.Unix() > exp {
		return "", false
	}
	if !hmac.Equal([]byte(signForward(key, purpose, parts[0], exp)), []byte(token)) {
		return "", false
	}
	return parts[0], true
}

// forwardBase is the address a forward is served from: the separate origin
// when one is set, else Launchway's own (a path).
func (s *Server) forwardBase() string { return s.cur().Workload.LimitsOrDefault().ForwardOrigin }

func (s *Server) forwardURL(ctx context.Context, sid string, now time.Time) (string, error) {
	key, err := s.forwardKey(ctx)
	if err != nil {
		return "", err
	}
	return s.forwardBase() + forwardStartPrefix + signForward(key, "start", sid, now.Add(forwardStartFor).Unix()), nil
}

// onForwardOrigin says whether a request belongs on this server's forward
// origin, and whether that origin is set.
func (s *Server) forwardOriginOK(r *http.Request) bool {
	o := s.forwardBase()
	return o == "" || sameHost(o, r.Host)
}

// sessionWindowEnd is when a forward session's window closes.
func sessionWindowEnd(info *engine.SessionInfo) time.Time {
	var p inspect.SessionRequest
	_ = json.Unmarshal(info.Params, &p)
	return time.UnixMilli(info.StartedAt).Add(time.Duration(max(p.MaxSeconds, 1)) * time.Second)
}

func liveForward(info *engine.SessionInfo, err error) bool {
	return err == nil && info.Kind == engine.InspectForward && (info.State == engine.InspectTaken || info.State == engine.InspectPending)
}

// forwardStartH is the one-time exchange of the start address for a cookie.
func (s *Server) forwardStartH(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !s.forwardOriginOK(r) {
		writeErr(w, http.StatusNotFound, "a pod's port is served from "+s.forwardBase())
		return
	}
	key, err := s.forwardKey(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "something went wrong on the server")
		return
	}
	sid, ok := checkForward(key, "start", r.PathValue("token"), s.Now())
	if !ok {
		writeErr(w, http.StatusNotFound, "this address has expired or is not valid: open the port again")
		return
	}
	info, err := s.Engine.SessionOf(sid)
	if !liveForward(info, err) {
		writeErr(w, http.StatusGone, "the session this address belongs to has ended: open the port again")
		return
	}
	if s.forwardBase() == "" {
		// On Launchway's own origin the person's sign-in is there to be checked.
		if me, err := s.identify(r, false); err != nil || me == nil || me.User != info.Actor {
			writeErr(w, http.StatusForbidden, "open this address in the browser you opened the port in, signed in as the same person")
			return
		}
	}
	if !s.Engine.ClaimSessionStart(sid) {
		writeErr(w, http.StatusGone, "this address was already used: open the port again")
		return
	}
	end := sessionWindowEnd(info)
	http.SetCookie(w, &http.Cookie{Name: forwardCookie, Value: signForward(key, "cookie", sid, end.Unix()), Path: forwardPathPrefix + sid + "/",
		Expires: end, HttpOnly: true, Secure: s.isHTTPS(r), SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, forwardPathPrefix+sid+"/", http.StatusSeeOther)
}

var forwardChecked sync.Map // session id -> Unix seconds of the last check

// forwardStillAllowed checks, at most once a minute, that the person who
// opened the port still may: the sign-in it was opened with is alive and the
// grant holds. When not, the session ends.
func (s *Server) forwardStillAllowed(info *engine.SessionInfo) bool {
	now := s.Now().Unix()
	if last, ok := forwardChecked.Load(info.ID); ok && now-last.(int64) < int64(forwardRecheck/time.Second) {
		return true
	}
	ok := s.forwardGrantHolds(info)
	if !ok {
		forwardChecked.Delete(info.ID)
		s.finishSession(info, "the person's access ended")
		return false
	}
	forwardChecked.Store(info.ID, now)
	return true
}

func (s *Server) forwardGrantHolds(info *engine.SessionInfo) bool {
	if s.Auth == nil {
		return false
	}
	hash := s.Engine.SessionAuth(info.ID)
	if hash == "" {
		return false
	}
	sess, err := s.Engine.SessionByHash(hash)
	if err != nil || s.Now().UnixMilli() >= sess.ExpiresAt || sess.User != info.Actor {
		return false
	}
	t, err := s.Engine.InspectTargetOf(info.RunID, info.Deployment)
	if err != nil {
		return false
	}
	return s.workloadCan(&identity{User: sess.User, Groups: sess.Groups, Via: viaSession, session: hash}, t, auth.AccessForward).Allowed
}

var forwardDropRequest = map[string]bool{"cookie": true, "authorization": true, "host": true, "connection": true, "upgrade": true, "content-length": true,
	"accept-encoding": true, "te": true, "transfer-encoding": true, "x-forwarded-for": true, "x-forwarded-host": true, "forwarded": true}

// forwardH passes one browser request to the pod and returns its answer.
func (s *Server) forwardH(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.forwardOriginOK(r) {
		writeErr(w, http.StatusNotFound, "a pod's port is served from "+s.forwardBase())
		return
	}
	sid := r.PathValue("sid")
	key, err := s.forwardKey(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "something went wrong on the server")
		return
	}
	c, err := r.Cookie(forwardCookie)
	if got, ok := checkForward(key, "cookie", cookieValue(c, err), s.Now()); !ok || got != sid {
		writeErr(w, http.StatusForbidden, "this port is not open for this browser: open it again from Launchway")
		return
	}
	info, err := s.Engine.SessionOf(sid)
	if !liveForward(info, err) {
		writeErr(w, http.StatusGone, "the session this address belongs to has ended: open the port again")
		return
	}
	if !s.forwardStillAllowed(info) {
		writeErr(w, http.StatusForbidden, "your access to this pod ended")
		return
	}
	var seed [8]byte
	_, _ = rand.Read(seed[:])
	rid := int64(binary.BigEndian.Uint64(seed[:]) >> 1)
	frames, ok := s.forwardRequest(w, r, rid)
	if !ok {
		return
	}
	after, err := s.Engine.SessionOutputSeq(sid)
	if err != nil {
		s.fail(w, err)
		return
	}
	for _, f := range frames {
		body, _ := json.Marshal(inspect.InFrame{Q: f})
		if err := s.Engine.PushSessionInput(sid, info.Actor, string(body)); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.forwardAnswer(w, r, sid, rid, after, forwardPathPrefix+sid)
}

func cookieValue(c *http.Cookie, err error) string {
	if err != nil || c == nil {
		return ""
	}
	return c.Value
}

// forwardRequest turns the browser's request into frames: a large body
// comes in several.
func (s *Server) forwardRequest(w http.ResponseWriter, r *http.Request, rid int64) ([]*inspect.HTTPReq, bool) {
	path := "/" + r.PathValue("path")
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	req := &inspect.HTTPReq{ID: rid, Method: r.Method, Path: path, Headers: map[string][]string{}}
	for k, vs := range r.Header {
		if !forwardDropRequest[strings.ToLower(k)] && !strings.HasPrefix(strings.ToLower(k), "sec-") {
			req.Headers[k] = vs
		}
	}
	var body []byte
	if r.Body != nil && r.ContentLength != 0 {
		var err error
		if body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, inspect.MaxHTTPRequest)); err != nil {
			writeErr(w, http.StatusRequestEntityTooLarge, "the request is larger than a forward carries")
			return nil, false
		}
	}
	if len(body) <= forwardPiece {
		req.Body = base64.StdEncoding.EncodeToString(body)
		return []*inspect.HTTPReq{req}, true
	}
	var out []*inspect.HTTPReq
	for off, part := 0, 0; off < len(body); off, part = off+forwardPiece, part+1 {
		piece := body[off:min(off+forwardPiece, len(body))]
		q := &inspect.HTTPReq{ID: rid, Part: part, More: off+forwardPiece < len(body), Body: base64.StdEncoding.EncodeToString(piece)}
		if part == 0 {
			q.Method, q.Path, q.Headers = req.Method, req.Path, req.Headers
		}
		out = append(out, q)
	}
	return out, true
}

// forwardAnswer waits for the runner's frames for one request and writes
// them as the response.
func (s *Server) forwardAnswer(w http.ResponseWriter, r *http.Request, sid string, rid, after int64, base string) {
	rc := http.NewResponseController(w)
	deadline := time.After(forwardWait)
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	started, refused := false, false
	for {
		chunks, state, why, _, err := s.Engine.InspectChunks(sid, after)
		if err != nil {
			if !started {
				s.fail(w, err)
			}
			return
		}
		for _, c := range chunks {
			after = c.Seq
			var f inspect.OutFrame
			if json.Unmarshal([]byte(c.Body), &f) != nil {
				continue
			}
			switch {
			case f.H != nil && f.H.ID == rid && !started:
				started = true
				if msg := s.writeForwardHead(w, r, f.H, base); msg != "" {
					refused = true
					writeErr(w, http.StatusForbidden, msg)
				}
			case f.B != nil && f.B.ID == rid && started:
				if d, err := base64.StdEncoding.DecodeString(f.B.D); err == nil && len(d) > 0 && !refused {
					_, _ = w.Write(d)
					_ = rc.Flush()
				}
				if f.B.End {
					return
				}
			}
		}
		if state == engine.InspectDone || state == engine.InspectFailed || state == engine.InspectCanceled {
			if !started {
				writeErr(w, http.StatusBadGateway, "the session ended: "+nonEmptyStr(why, state))
			}
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-deadline:
			if !started {
				writeErr(w, http.StatusGatewayTimeout, "the pod did not answer in time")
			}
			return
		case <-tick.C:
		}
	}
}

// Headers of a pod's response that would let its page act beyond itself.
var forwardDropResponse = map[string]bool{"set-cookie": true, "set-cookie2": true, "clear-site-data": true, "link": true, "refresh": true,
	"service-worker-allowed": true, "content-length": true, "strict-transport-security": true, "public-key-pins": true, "alt-svc": true}

// scriptTypes are content types that run as code or as a worker.
func scriptType(ct string) bool {
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return false
	}
	switch strings.ToLower(mt) {
	case "text/javascript", "application/javascript", "application/x-javascript", "text/ecmascript", "application/ecmascript", "application/wasm":
		return true
	}
	return false
}

// writeForwardHead writes the pod's status and headers with those that
// would let its page reach the server's own removed or added. It returns
// words when the response is refused instead.
func (s *Server) writeForwardHead(w http.ResponseWriter, r *http.Request, h *inspect.HTTPHead, base string) string {
	separate := s.forwardBase() != ""
	for k, vs := range h.Headers {
		lk := strings.ToLower(k)
		if forwardDropResponse[lk] || strings.HasPrefix(lk, "access-control-") {
			continue
		}
		for _, v := range vs {
			if lk == "location" && strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//") {
				v = base + v
			}
			if lk == "content-type" && !separate && scriptType(v) && r.Header.Get("Sec-Fetch-Mode") != "navigate" {
				return "script is not served here: set workload_access.forward_origin to run a pod's page with its scripts"
			}
			w.Header().Add(k, v)
		}
	}
	hd := w.Header()
	if separate {
		// The origin is the pod page's own: it keeps its identity (so its own
		// requests carry this port's cookie) and nothing else.
		hd.Add("Content-Security-Policy", "sandbox allow-same-origin allow-scripts allow-forms allow-popups allow-downloads")
	} else {
		// A sandbox without allow-same-origin gives the page an empty origin:
		// it cannot read the server's cookies, storage or API.
		hd.Add("Content-Security-Policy", "sandbox allow-scripts allow-forms allow-popups allow-downloads; frame-ancestors 'self'")
	}
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Referrer-Policy", "no-referrer")
	hd.Set("Cache-Control", "no-store")
	status := h.Status
	if status < 100 || status > 599 {
		status = http.StatusBadGateway
	}
	w.WriteHeader(status)
	return ""
}

// forwardRoutes are the routes of the browser address.
func (s *Server) forwardRoutes() []route {
	out := []route{{"GET " + forwardStartPrefix + "{token}", public, "", s.forwardStartH}}
	for _, m := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		out = append(out, route{m + " " + forwardPathPrefix + "{sid}/{path...}", public, "", s.forwardH})
	}
	return out
}
