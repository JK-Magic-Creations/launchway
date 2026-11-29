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
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/deploy/inspect"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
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
	forwardOpenPrefix  = "/access/f/open/"
	forwardStartPrefix = "/access/f/start/"
	forwardPathPrefix  = "/access/f/s/"
	forwardCookie      = "lw_fwd"
	forwardWait        = 60 * time.Second
	forwardStartFor    = 2 * time.Minute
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

// forwardBase is the separate origin pods are served from ("" when there is none).
func (s *Server) forwardBase() string { return s.cur().Workload.LimitsOrDefault().ForwardOrigin }

// hostLabel is a session's own name as a host label (ids have an underscore, which a host name may not).
func hostLabel(sid string) string { return strings.Replace(sid, "_", "-", 1) }

// forwardHostOf is the address a session is served from: its own host under
// the forward origin (wildcard DNS and certificate), so that no two sessions
// share an origin or a cookie.
func (s *Server) forwardHostOf(sid string) string {
	u, err := url.Parse(s.forwardBase())
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + hostLabel(sid) + "." + u.Host
}

// forwardURL is the address the person's click goes to, on Launchway's own origin.
func (s *Server) forwardURL(ctx context.Context, sid string, now time.Time) (string, error) {
	key, err := s.forwardKey(ctx)
	if err != nil {
		return "", err
	}
	return forwardOpenPrefix + signForward(key, "open", sid, now.Add(forwardStartFor).Unix()), nil
}

// onForwardHost says whether a request came to the forward origin or one of its session hosts.
func (s *Server) onForwardHost(r *http.Request) bool {
	o := s.forwardBase()
	if o == "" {
		return false
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	h := strings.ToLower(r.Host)
	return h == strings.ToLower(u.Host) || strings.HasSuffix(h, "."+strings.ToLower(u.Host))
}

// hostIsSessions says whether a request came to this session's own host (or, with no separate origin, anywhere).
func (s *Server) hostIsSession(r *http.Request, sid string) bool {
	if s.forwardBase() == "" {
		return true
	}
	u, err := url.Parse(s.forwardHostOf(sid))
	return err == nil && strings.EqualFold(u.Host, r.Host)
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

// setForwardCookie gives the browser the permission for one session: HttpOnly,
// limited to the session's path, host-only. Strict when the pod has its own
// host; Lax on Launchway's own origin, where the sandboxed page's requests
// are cross-site and would carry nothing at all otherwise.
func (s *Server) setForwardCookie(w http.ResponseWriter, r *http.Request, key []byte, info *engine.SessionInfo) {
	end := sessionWindowEnd(info)
	same := http.SameSiteLaxMode
	if s.forwardBase() != "" {
		same = http.SameSiteStrictMode
	}
	http.SetCookie(w, &http.Cookie{Name: forwardCookie, Value: signForward(key, "cookie", info.ID, end.Unix()), Path: forwardPathPrefix + info.ID + "/",
		Expires: end, HttpOnly: true, Secure: s.isHTTPS(r) || strings.HasPrefix(s.forwardBase(), "https:"), SameSite: same})
}

// forwardOpenH is the person's click-through on Launchway's own origin. It
// takes the sign-in of the person who opened the port, so the address is
// worth nothing to anyone else, and it is used once. With no separate origin
// it gives the cookie here; with one it hands over to the session's own host.
func (s *Server) forwardOpenH(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if s.onForwardHost(r) {
		writeErr(w, http.StatusNotFound, "this address opens from Launchway")
		return
	}
	if d := r.Header.Get("Sec-Fetch-Dest"); d != "" && d != "document" {
		writeErr(w, http.StatusForbidden, "open a pod's port by following the link, not from a page")
		return
	}
	key, err := s.forwardKey(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "something went wrong on the server")
		return
	}
	sid, ok := checkForward(key, "open", r.PathValue("token"), s.Now())
	if !ok {
		writeErr(w, http.StatusNotFound, "this address has expired or is not valid: open the port again")
		return
	}
	info, err := s.Engine.SessionOf(sid)
	if !liveForward(info, err) {
		writeErr(w, http.StatusGone, "the session this address belongs to has ended: open the port again")
		return
	}
	if me, err := s.identify(r, false); err != nil || me == nil || me.User != info.Actor {
		writeErr(w, http.StatusForbidden, "open this address in the browser you opened the port in, signed in as the same person")
		return
	}
	if !s.Engine.ClaimSessionStart(sid, 1) {
		writeErr(w, http.StatusGone, "this address was already used: open the port again")
		return
	}
	if base := s.forwardHostOf(sid); base != "" {
		tok := signForward(key, "start", sid, s.Now().Add(forwardStartFor).Unix())
		http.Redirect(w, r, base+forwardStartPrefix+tok, http.StatusSeeOther)
		return
	}
	s.setForwardCookie(w, r, key, info)
	http.Redirect(w, r, forwardPathPrefix+sid+"/", http.StatusSeeOther)
}

// forwardStartH is the exchange, on the session's own host, of the one-time
// start the click-through handed over for the cookie of that host.
func (s *Server) forwardStartH(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if s.forwardBase() == "" {
		writeErr(w, http.StatusNotFound, "no pod is served here")
		return
	}
	key, err := s.forwardKey(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "something went wrong on the server")
		return
	}
	sid, ok := checkForward(key, "start", r.PathValue("token"), s.Now())
	if !ok || !s.hostIsSession(r, sid) {
		writeErr(w, http.StatusNotFound, "this address has expired or is not valid: open the port again from Launchway")
		return
	}
	info, err := s.Engine.SessionOf(sid)
	if !liveForward(info, err) {
		writeErr(w, http.StatusGone, "the session this address belongs to has ended: open the port again")
		return
	}
	if !s.Engine.ClaimSessionStart(sid, 2) {
		writeErr(w, http.StatusGone, "this address was already used: open the port again")
		return
	}
	s.setForwardCookie(w, r, key, info)
	http.Redirect(w, r, forwardPathPrefix+sid+"/", http.StatusSeeOther)
}

// forwardRecheck is how often a session's grant is checked again (a variable for tests).
var forwardRecheck = 60 * time.Second

var forwardChecked sync.Map // session id -> Unix seconds of the last check

// forwardStillAllowed checks, at most once a minute, that the person who
// opened the port still may: the sign-in it was opened with is alive and the
// grant holds. When not, the session ends.
func (s *Server) forwardStillAllowed(info *engine.SessionInfo) bool {
	now := s.Now().Unix()
	if last, ok := forwardChecked.Load(info.ID); ok && now-last.(int64) < int64(forwardRecheck/time.Second) {
		return true
	}
	ok := s.sessionGrantHolds(info)
	if !ok {
		forwardChecked.Delete(info.ID)
		s.finishSession(info, "the person's access ended")
		return false
	}
	forwardChecked.Store(info.ID, now)
	return true
}

// tokenAuth marks, in place of a browser sign-in's hash, the id of the API token a session was opened with.
const tokenAuth = "token:"

func (s *Server) sessionGrantHolds(info *engine.SessionInfo) bool {
	if s.Auth == nil {
		return false
	}
	hash := s.Engine.SessionAuth(info.ID)
	if hash == "" {
		return false
	}
	if tokID, ok := strings.CutPrefix(hash, tokenAuth); ok {
		// Opened with an API token: it holds while the token is there and its owner's account is on and still has the grant.
		id, live := s.tokenStands(s.Engine.LiveScope(), info.Actor, tokID)
		if !live {
			return false
		}
		t, err := s.Engine.InspectTargetOf(info.RunID, info.Deployment)
		if err != nil {
			return false
		}
		return s.workloadCan(id, t, sessionPerm[info.Kind]).Allowed
	}
	sess, err := s.Engine.SessionByHash(hash)
	if err != nil || s.Now().UnixMilli() >= sess.ExpiresAt || sess.User != info.Actor {
		return false
	}
	t, err := s.Engine.InspectTargetOf(info.RunID, info.Deployment)
	if err != nil {
		return false
	}
	return s.workloadCan(&identity{User: sess.User, Groups: sess.Groups, Via: viaSession, session: hash}, t, sessionPerm[info.Kind]).Allowed
}

// tokenStands says whether an API token that opened a session is still there and unexpired and its owner's account is
// on, and returns the identity it acts with now: the owner's groups as they are now, under the token's own role cap,
// projects, Repository limits and source.
func (s *Server) tokenStands(sc store.Scope, user, tokID string) (*identity, bool) {
	toks, err := s.Engine.TokenList(user)
	if err != nil {
		return nil, false
	}
	i := slices.IndexFunc(toks, func(x engine.APIToken) bool { return x.ID == tokID })
	if i < 0 || s.Now().UnixMilli() >= toks[i].ExpiresAt {
		return nil, false
	}
	t := toks[i]
	groups, err := s.Engine.LiveGroupsIn(sc, user, nil, t.Source)
	if err != nil {
		return nil, false
	}
	id := &identity{User: user, Groups: groups, Via: viaToken, tokenID: t.ID, source: t.Source, scope: t.Projects, tokenTag: t.Name, repos: t.Repositories, repoAccess: t.RepoAccess, base: sc}
	if strings.HasPrefix(user, engine.ServicePrincipalPrefix) {
		// A service account's token holds while the account exists and is on, at the role the account has now. (Its source
		// ranges were checked on the request that opened the session; a stream that is already open has no new address.)
		acct, err := s.Engine.ServiceAccountIn(sc, strings.TrimPrefix(user, engine.ServicePrincipalPrefix))
		if err != nil || acct.Disabled {
			return nil, false
		}
		if id.floor, err = auth.ParseRole(acct.Role); err != nil {
			return nil, false
		}
	}
	if t.Role != "" {
		if id.capRole, err = auth.ParseRole(t.Role); err != nil {
			return nil, false
		}
	}
	return id, true
}

var forwardDropRequest = map[string]bool{"cookie": true, "authorization": true, "host": true, "connection": true, "upgrade": true, "content-length": true,
	"accept-encoding": true, "te": true, "transfer-encoding": true, "x-forwarded-for": true, "x-forwarded-host": true, "forwarded": true}

// forwardH passes one browser request to the pod and returns its answer.
func (s *Server) forwardH(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	sid := r.PathValue("sid")
	if !s.hostIsSession(r, sid) {
		writeErr(w, http.StatusNotFound, "this port is served from "+s.forwardHostOf(sid))
		return
	}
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
	"service-worker-allowed": true, "content-length": true, "strict-transport-security": true, "public-key-pins": true, "alt-svc": true, "x-sendfile": true}

// scriptType says whether a content type runs as code or as a worker.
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
		if forwardDropResponse[lk] || strings.HasPrefix(lk, "access-control-") || strings.HasPrefix(lk, "x-accel-") {
			continue
		}
		for _, v := range vs {
			if lk == "location" {
				// Only a path on the pod itself, kept under the session's address: an address elsewhere is not followed.
				if !strings.HasPrefix(v, "/") || strings.HasPrefix(v, "//") || strings.HasPrefix(v, "/\\") {
					continue
				}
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
		// The session has a host of its own: the page keeps that identity (so its requests carry this
		// port's cookie) and nothing else, and nothing may frame it.
		hd.Add("Content-Security-Policy", "sandbox allow-same-origin allow-scripts allow-forms allow-popups allow-downloads; frame-ancestors 'none'")
	} else {
		// A sandbox without allow-same-origin gives the page an empty origin (no cookies, storage or API
		// of the server), and without allow-scripts it runs none.
		hd.Add("Content-Security-Policy", "sandbox allow-forms allow-popups allow-downloads; frame-ancestors 'self'")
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
	out := []route{{"GET " + forwardOpenPrefix + "{token}", public, "", s.forwardOpenH}, {"GET " + forwardStartPrefix + "{token}", public, "", s.forwardStartH}}
	for _, m := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		out = append(out, route{m + " " + forwardPathPrefix + "{sid}/{path...}", public, "", s.forwardH})
	}
	return out
}
