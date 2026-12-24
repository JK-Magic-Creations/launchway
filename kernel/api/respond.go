package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// response is an answer before it is written: the handler and the framework make one, and only the server writes it, once.
type response struct {
	status   int
	body     []byte
	media    string
	etag     string
	location string
	// cookies are the Set-Cookie values of the answer, each made by Call.SetCookie.
	cookies    []string
	allow      string
	retryAfter int
	replayed   bool
	problem    *Error
	// accepted is set when the request is a stream that passed every check: the server then runs the stream and writes the
	// answer itself, as events, and streamed is set when it has.
	accepted *pipe
	streamed bool
	// later makes the answer after the unit of the call has ended (Later).
	later func(ctx context.Context) (*response, error)
	// file is a file that was opened and is written by the server itself, and sent is how many bytes of it went out.
	file *opened
	sent int64
	// contentRange is the Content-Range of a 416, which says how long the file is.
	contentRange string
}

type problemBody struct {
	Type       string               `json:"type"`
	Title      string               `json:"title"`
	Status     int                  `json:"status"`
	Detail     string               `json:"detail,omitempty"`
	Code       string               `json:"code"`
	RequestID  string               `json:"request_id"`
	Violations []contract.Violation `json:"violations,omitempty"`
}

// problem makes the answer for an error. An error whose code is not in the catalogue, or is not one the operation may answer
// (declared or universal), is answered as internal_error: the contract is the list of what the server says. A timeout of a read
// (a safe method) says it changed nothing.
func (s *Server) problem(rq *reqState, e *Error) *response {
	if e.code == "timeout" && safeMethod(rq.method) {
		e = &Error{code: e.code, detail: timeoutOfARead, retryAfter: e.retryAfter, cause: e.cause}
	}
	spec, ok := s.doc.ErrorCode(e.code)
	if ok && rq.route != nil && !spec.Universal && !containsString(rq.route.op.ErrorCodes, e.code) {
		ok = false
	}
	if !ok {
		rq.undeclared = e.code
		e = internal().WithCause(e)
		spec, _ = s.doc.ErrorCode("internal_error")
	}
	body, err := json.Marshal(problemBody{
		Type: "urn:launchway:problem:" + spec.Code, Title: spec.Title, Status: spec.Status, Detail: e.detail,
		Code: spec.Code, RequestID: rq.id, Violations: e.violations,
	})
	if err != nil {
		body = []byte(`{"type":"urn:launchway:problem:internal_error","title":"Something went wrong","status":500,"code":"internal_error"}`)
	}
	resp := &response{status: spec.Status, body: body, media: "application/problem+json", retryAfter: e.retryAfter, problem: e}
	if e.rangeTotal > 0 {
		resp.contentRange = "bytes */" + strconv.FormatInt(e.rangeTotal-1, 10)
	}
	return resp
}

func containsString(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

// safeHeader says whether a value can be put in a header as it is: visible ASCII and spaces only, so nothing can add a header
// or split the answer.
func safeHeader(v string) bool {
	for i := 0; i < len(v); i++ {
		if v[i] < 0x20 || v[i] > 0x7e {
			return false
		}
	}
	return true
}

// setNotes sets the headers an answer carries only when it has cause: the challenge of a refused token, how long to wait, and that an
// answer is the first one again.
func (resp *response) setNotes(h http.Header, rq *reqState) {
	if resp.status == http.StatusUnauthorized && rq.route != nil && rq.route.op.Bearer {
		h.Set("WWW-Authenticate", `Bearer realm="launchway"`)
	}
	if resp.retryAfter > 0 {
		h.Set("Retry-After", strconv.Itoa(resp.retryAfter))
	}
	if resp.replayed {
		h.Set("Idempotency-Replayed", "true")
	}
}

func (resp *response) write(w http.ResponseWriter, rq *reqState, fixed []contract.Header) {
	if resp.streamed {
		return
	}
	h := w.Header()
	h.Set("X-Request-Id", rq.id)
	setFixedHeaders(h, rq, fixed)
	for name, value := range map[string]string{"ETag": resp.etag, "Location": resp.location, "Allow": resp.allow} {
		if value != "" {
			h.Set(name, value)
		}
	}
	// An answer that names a version also asks the proxies on the way not to transform it, which would weaken its tag.
	if resp.etag != "" {
		h.Set("Cache-Control", h.Get("Cache-Control")+", no-transform")
	}
	for _, c := range resp.cookies {
		h.Add("Set-Cookie", c)
	}
	resp.setNotes(h, rq)
	if resp.contentRange != "" {
		h.Set("Content-Range", resp.contentRange)
	}
	hasBody := resp.status != http.StatusNoContent && resp.status != http.StatusNotModified && len(resp.body) > 0
	if hasBody {
		h.Set("Content-Type", resp.media)
		h.Set("Content-Length", strconv.Itoa(len(resp.body)))
	}
	w.WriteHeader(resp.status)
	if hasBody && rq.method != http.MethodHead {
		if _, err := io.Copy(w, bytes.NewReader(resp.body)); err != nil {
			rq.writeFailed = true
		}
	}
}

// setFixedHeaders sets what every answer carries: the headers the contract declares (x-launchway-headers: nosniff, no-store,
// frame denial, a content policy, the referrer policy and transport security) and, when the limiter said, the RateLimit headers
// of the limit that was nearest to being used up.
func setFixedHeaders(h http.Header, rq *reqState, fixed []contract.Header) {
	for _, f := range fixed {
		h.Set(f.Name, f.Value)
	}
	if d := rq.rateNow(); d.Limit > 0 {
		h.Set("RateLimit-Limit", strconv.Itoa(d.Limit))
		h.Set("RateLimit-Remaining", strconv.Itoa(max(d.Remaining, 0)))
		h.Set("RateLimit-Reset", strconv.Itoa(int((d.Reset+time.Second-1)/time.Second)))
	}
}

func joinMethods(m []string) string { return strings.Join(m, ", ") }
