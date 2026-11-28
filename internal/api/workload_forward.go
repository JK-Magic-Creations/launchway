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
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/deploy/inspect"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

// A pod's port in the browser. The page asks for a forward and gets a
// short-lived signed address, /access/f/{token}/. The address is the
// permission, as for a hosted report: it names one session, stops working
// when the session ends or its window closes, and carries the session's
// byte limit. Each request the browser makes there is passed to the pod
// through the deploy runner (see engine/access_sessions.go) and the answer
// comes back the same way. The pod's page is never served from the
// server's own origin as itself: it is sandboxed, cookies in either
// direction are dropped, and it cannot reach the server's sign-in.

const (
	forwardPrefix = "/access/f/"
	forwardWait   = 60 * time.Second
)

func (s *Server) forwardKey(ctx context.Context) ([]byte, error) {
	v, err := s.sharedSecret(ctx, "access_forward_key")
	if err != nil {
		return nil, err
	}
	return []byte(v), nil
}

func signForward(key []byte, sid string, exp int64) string {
	payload := sid + "." + strconv.FormatInt(exp, 36)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("launchway pod port v1\x00" + payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:24])
}

func checkForward(key []byte, token string, now time.Time) (string, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || len(token) > 200 {
		return "", false
	}
	exp, err := strconv.ParseInt(parts[1], 36, 64)
	if err != nil || now.Unix() > exp {
		return "", false
	}
	if !hmac.Equal([]byte(signForward(key, parts[0], exp)), []byte(token)) {
		return "", false
	}
	return parts[0], true
}

func (s *Server) forwardURL(ctx context.Context, sid string, until time.Time) (string, error) {
	key, err := s.forwardKey(ctx)
	if err != nil {
		return "", err
	}
	return forwardPrefix + signForward(key, sid, until.Unix()) + "/", nil
}

var forwardDropRequest = map[string]bool{"cookie": true, "authorization": true, "host": true, "connection": true, "upgrade": true, "content-length": true,
	"accept-encoding": true, "te": true, "transfer-encoding": true, "x-forwarded-for": true, "x-forwarded-host": true, "forwarded": true}

// forwardH passes one browser request to the pod and returns its answer.
func (s *Server) forwardH(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	key, err := s.forwardKey(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "something went wrong on the server")
		return
	}
	sid, ok := checkForward(key, token, s.Now())
	if !ok {
		writeErr(w, http.StatusNotFound, "this address has expired or is not valid: open the port again")
		return
	}
	info, err := s.Engine.SessionOf(sid)
	if err != nil || info.Kind != engine.InspectForward || info.State != engine.InspectTaken && info.State != engine.InspectPending {
		writeErr(w, http.StatusGone, "the session this address belongs to has ended: open the port again")
		return
	}
	var seed [8]byte
	_, _ = rand.Read(seed[:])
	rid := int64(binary.BigEndian.Uint64(seed[:]) >> 1)
	req, ok := s.forwardRequest(w, r, rid)
	if !ok {
		return
	}
	after, err := s.Engine.SessionOutputSeq(sid)
	if err != nil {
		s.fail(w, err)
		return
	}
	body, _ := json.Marshal(inspect.InFrame{Q: req})
	if err := s.Engine.PushSessionInput(sid, info.Actor, string(body)); err != nil {
		s.fail(w, err)
		return
	}
	s.forwardAnswer(w, r, sid, rid, after, forwardPrefix+token)
}

func (s *Server) forwardRequest(w http.ResponseWriter, r *http.Request, rid int64) (*inspect.HTTPReq, bool) {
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
	if r.Body != nil && r.ContentLength != 0 {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, inspect.MaxHTTPRequest))
		if err != nil {
			writeErr(w, http.StatusRequestEntityTooLarge, "the request is larger than a forward carries")
			return nil, false
		}
		req.Body = base64.StdEncoding.EncodeToString(b)
	}
	return req, true
}

// forwardAnswer waits for the runner's frames for one request and writes
// them as the response.
func (s *Server) forwardAnswer(w http.ResponseWriter, r *http.Request, sid string, rid, after int64, base string) {
	rc := http.NewResponseController(w)
	deadline := time.After(forwardWait)
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	started := false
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
				writeForwardHead(w, f.H, base)
			case f.B != nil && f.B.ID == rid && started:
				if d, err := base64.StdEncoding.DecodeString(f.B.D); err == nil && len(d) > 0 {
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

// writeForwardHead writes the pod's status and headers, with the ones that
// would let the pod's page reach the server's own removed or added.
func writeForwardHead(w http.ResponseWriter, h *inspect.HTTPHead, base string) {
	for k, vs := range h.Headers {
		lk := strings.ToLower(k)
		if lk == "set-cookie" || lk == "set-cookie2" || strings.HasPrefix(lk, "access-control-") || lk == "content-length" || lk == "strict-transport-security" {
			continue
		}
		for _, v := range vs {
			if lk == "location" && strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//") {
				v = base + v
			}
			w.Header().Add(k, v)
		}
	}
	hd := w.Header()
	// A sandbox without allow-same-origin gives the page an empty origin:
	// it can run its scripts and submit its forms, and cannot read the
	// server's cookies, storage or API.
	hd.Add("Content-Security-Policy", "sandbox allow-scripts allow-forms allow-popups allow-downloads; frame-ancestors 'self'")
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Referrer-Policy", "no-referrer")
	hd.Set("Cache-Control", "no-store")
	status := h.Status
	if status < 100 || status > 599 {
		status = http.StatusBadGateway
	}
	w.WriteHeader(status)
}

// forwardPaths are the patterns of the browser address, one per method.
func (s *Server) forwardRoutes() []route {
	var out []route
	for _, m := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		out = append(out, route{m + " /access/f/{token}/{path...}", public, "", s.forwardH})
	}
	return out
}
