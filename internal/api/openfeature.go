package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/configstore"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/openfeature"
	"github.com/jk-magic-creations/launchway/internal/toggles"
	"github.com/jk-magic-creations/launchway/internal/togglestore"
)

// OpenFeature, from the server's side. Any OpenFeature SDK points at these
// with a key and nothing else (no session, no API token):
//
//	GET  /ofrep/v1/configuration        what the server supports
//	POST /ofrep/v1/evaluate/flags/{key} OFREP: one flag for a context
//	POST /ofrep/v1/evaluate/flags       OFREP: every flag for a context; ETag and 304
//	GET  /flagd/v1/flags                the flag definitions in flagd's format, for
//	                                    flagd's HTTP sync (ETag and 304) or any
//	                                    provider that reads a flagd file
//
// Keys. An application key (lwc_..., per application and environment, kept as
// a hash, rotatable) reads the Repository's toggles and the application's live
// settings. A toggle SDK key (lwt_srv_ or lwt_cli_) of the Repository's
// environment works too: a client key sees only toggles marked client-visible.
// A key reads; nothing it holds can change a value. The context of an
// evaluation is never logged or stored.
//
// flagd's gRPC sync stream is not served (it would bring a gRPC server and its
// dependencies for a protocol the HTTP sync covers); flagd and the in-process
// providers use the HTTP source.

func (s *Server) openFeatureRoutes() []route {
	return []route{
		{"GET /ofrep/v1/configuration", public, "", s.ofrepConfiguration},
		{"POST /ofrep/v1/evaluate/flags/{key}", public, "", s.ofrepEvaluate},
		{"POST /ofrep/v1/evaluate/flags", public, "", s.ofrepBulk},
		{"OPTIONS /ofrep/v1/evaluate/flags/{key}", public, "", s.sdkPreflight},
		{"OPTIONS /ofrep/v1/evaluate/flags", public, "", s.sdkPreflight},
		{"GET /flagd/v1/flags", public, "", s.flagdFlags},
		{"POST /api/runner/v1/deploy/config-jobs", runnerOnly, "", s.deployConfigJobs},
		{"POST /api/runner/v1/deploy/config-done", runnerOnly, "", s.once(s.deployConfigDone)},
	}
}

// ofLimits are the rate limits of the OpenFeature routes: the failures of a client address and the requests of a key.
var ofLimits togglestore.Limits

// reader is what an authenticated key may read.
type reader struct {
	rs      *toggles.Ruleset
	visible func(toggles.Flag) bool
	id      string
	// origin says whether a request from a browser page (an Origin header) may be answered, and sets the CORS
	// headers when it may. A server key is a secret and never goes to a page: it is refused one, with no CORS
	// headers, so a browser cannot be made to read with it. A client key is public by nature.
	origin func(w http.ResponseWriter, r *http.Request) bool
}

func serverOrigin(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Origin") != "" {
		writeErr(w, http.StatusForbidden, "this is a server key: it is a secret and is not for a web page; make a client key for a browser")
		return false
	}
	return true
}

func clientOrigin(w http.ResponseWriter, r *http.Request) bool {
	if o := r.Header.Get("Origin"); o != "" {
		w.Header().Set("Access-Control-Allow-Origin", o)
		w.Header().Add("Vary", "Origin")
	}
	return true
}

// ofKey checks the key of a request and returns what it may read, or writes
// the refusal. zone narrows a live setting's layer. The 401 says nothing about
// why.
func (s *Server) ofKey(w http.ResponseWriter, r *http.Request, zone string) (*reader, bool) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" {
		token = r.Header.Get("X-Launchway-Client-Id")
	}
	addr := s.clientAddr(r)
	if ofLimits.TooManyFailures(addr) {
		w.Header().Set("Retry-After", "60")
		writeErr(w, http.StatusTooManyRequests, "too many keys that were not valid: wait a minute")
		return nil, false
	}
	deny := func() (*reader, bool) {
		ofLimits.Failed(addr)
		w.Header().Set("WWW-Authenticate", `Bearer realm="launchway-openfeature"`)
		writeErr(w, http.StatusUnauthorized, "the key is missing or not valid")
		return nil, false
	}
	var rd *reader
	switch {
	case strings.HasPrefix(token, "lwc_"), strings.HasPrefix(token, "lwp_"):
		if s.Config == nil || !s.Engine.HasAppConfig() {
			return deny()
		}
		cs := s.configFor(r)
		info, err := cs.Authenticate(r.Context(), token)
		if errors.Is(err, configstore.ErrBadKey) {
			return deny()
		}
		if err != nil {
			s.fail(w, err)
			return nil, false
		}
		if info.Kind == configstore.KindClient {
			rs, err := cs.ClientRuleset(r.Context(), info.Project, info.Environment)
			if err != nil {
				s.fail(w, err)
				return nil, false
			}
			rd = &reader{rs: rs, id: info.ID, origin: clientOrigin, visible: func(f toggles.Flag) bool { return f.ClientVisible }}
			break
		}
		rs, err := cs.Ruleset(r.Context(), info.Project, info.Service, info.Environment, zone)
		if err != nil {
			s.fail(w, err)
			return nil, false
		}
		rd = &reader{rs: rs, id: info.ID, origin: serverOrigin}
	case s.Toggles != nil && s.baseScope(r) == s.Engine.LiveScope():
		info, err := s.Toggles.Authenticate(r.Context(), token)
		if errors.Is(err, togglestore.ErrBadKey) {
			return deny()
		}
		if err != nil {
			s.fail(w, err)
			return nil, false
		}
		sn, err := s.Toggles.Current(r.Context(), info.Project, info.Environment)
		if err != nil {
			s.fail(w, err)
			return nil, false
		}
		rd = &reader{rs: sn.Ruleset, id: info.ID, origin: serverOrigin}
		if info.Kind == togglestore.KindClient {
			rd.visible = func(f toggles.Flag) bool { return f.ClientVisible }
			rd.origin = func(w http.ResponseWriter, r *http.Request) bool { return allowOrigin(w, r, info) }
		}
	default:
		return deny()
	}
	if !rd.origin(w, r) {
		return nil, false
	}
	if !ofLimits.Allow(rd.id, "ofrep", 600, 200) {
		w.Header().Set("Retry-After", "5")
		writeErr(w, http.StatusTooManyRequests, "too many requests: evaluate in the application with flagd, or ask for every flag at once")
		return nil, false
	}
	return rd, true
}

func (s *Server) ofrepConfiguration(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, http.StatusOK, openfeature.ServerConfiguration())
}

type ofrepBody struct {
	Context map[string]any `json:"context"`
}

// readContext reads the request's evaluation context. A body that is not JSON
// is a PARSE_ERROR and a targetingKey that is not text an INVALID_CONTEXT.
func (s *Server) readContext(w http.ResponseWriter, r *http.Request, key string) (toggles.Context, bool) {
	var in ofrepBody
	if err := json.NewDecoder(io.LimitReader(r.Body, maxEvalBody)).Decode(&in); err != nil && err != io.EOF {
		writeJSON(w, http.StatusBadRequest, openfeature.Evaluation{Key: key, ErrorCode: openfeature.ErrParse, ErrorDetails: "the body is not valid JSON, or is over 64 KiB"})
		return nil, false
	}
	if len(in.Context) > maxContextAttrs {
		writeJSON(w, http.StatusBadRequest, openfeature.Evaluation{Key: key, ErrorCode: openfeature.ErrInvalidContext, ErrorDetails: "a context has at most 100 attributes"})
		return nil, false
	}
	ctx, err := openfeature.Context(in.Context)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, openfeature.Evaluation{Key: key, ErrorCode: openfeature.ErrInvalidContext, ErrorDetails: err.Error()})
		return nil, false
	}
	return ctx, true
}

// zoneOf is the zone a request is for: the evaluation context's "zone" or the
// X-Launchway-Zone header.
func zoneOf(r *http.Request, body []byte) string {
	if z := r.Header.Get("X-Launchway-Zone"); z != "" {
		return z
	}
	var in struct {
		Context map[string]any `json:"context"`
	}
	if json.Unmarshal(body, &in) == nil {
		if z, ok := in.Context["zone"].(string); ok {
			return z
		}
	}
	return ""
}

func (s *Server) ofrepEvaluate(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, maxEvalBody))
	r.Body = io.NopCloser(strings.NewReader(string(body)))
	key := r.PathValue("key")
	rd, ok := s.ofKey(w, r, zoneOf(r, body))
	if !ok {
		return
	}
	ctx, ok := s.readContext(w, r, key)
	if !ok {
		return
	}
	ev := openfeature.Evaluate(rd.rs, key, ctx, rd.visible)
	w.Header().Set("Cache-Control", "no-store")
	switch ev.ErrorCode {
	case "":
		writeJSON(w, http.StatusOK, ev)
	case openfeature.ErrFlagNotFound:
		writeJSON(w, http.StatusNotFound, ev)
	case openfeature.ErrTargetingKeyNeeded, openfeature.ErrInvalidContext, openfeature.ErrParse:
		writeJSON(w, http.StatusBadRequest, ev)
	default:
		writeJSON(w, http.StatusInternalServerError, ev)
	}
}

func (s *Server) ofrepBulk(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, maxEvalBody))
	r.Body = io.NopCloser(strings.NewReader(string(body)))
	rd, ok := s.ofKey(w, r, zoneOf(r, body))
	if !ok {
		return
	}
	ctx, ok := s.readContext(w, r, "")
	if !ok {
		return
	}
	resp, etag := openfeature.EvaluateAll(rd.rs, ctx, rd.visible)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if m := r.Header.Get("If-None-Match"); m != "" && etagMatches(m, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) flagdFlags(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.ofKey(w, r, r.URL.Query().Get("zone"))
	if !ok {
		return
	}
	b, etag := openfeature.Compile(rd.rs, rd.visible).Bytes()
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if m := r.Header.Get("If-None-Match"); m != "" && etagMatches(m, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

// ---- for deploy runners ----

func (s *Server) deployConfigJobs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Runner engine.RunnerInfo `json:"runner"`
	}
	if !decode(w, r, &in) {
		return
	}
	targets, ok := s.deployRunner(w, r, &in.Runner)
	if !ok {
		return
	}
	if s.Config == nil || !s.Engine.HasAppConfig() {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	job, err := s.Config.In(s.Engine.LiveScope()).Take(r.Context(), targets)
	switch {
	case err != nil:
		s.fail(w, err)
	case job == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, http.StatusOK, job)
	}
}

func (s *Server) deployConfigDone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Runner engine.RunnerInfo  `json:"runner"`
		Report configstore.Report `json:"report"`
	}
	if !decode(w, r, &in) {
		return
	}
	targets, ok := s.deployRunner(w, r, &in.Runner)
	if !ok {
		return
	}
	if s.Config == nil {
		writeErr(w, http.StatusServiceUnavailable, "application configuration is off")
		return
	}
	if err := s.Config.In(s.Engine.LiveScope()).Finish(r.Context(), in.Report, targets); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
