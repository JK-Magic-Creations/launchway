package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/observe"
)

// stepUpPath is a path that serves the operation, with every parameter of its path filled in.
func stepUpPath(op contract.Operation) string {
	path := op.Path
	for _, p := range op.Params {
		if p.In == "path" {
			value := uuid.NewString()
			if p.Name == "organization" {
				value = "acme"
			}
			path = strings.Replace(path, "{"+p.Name+"}", value, 1)
		}
	}
	return path
}

// Every operation of the contract that asks for a recent passkey refuses every caller that came in by a token, whatever it holds: a
// token carries no passkey assertion, so the door answers step_up_required before anything is read or changed. The operations are
// found in the contract the server serves, so a new one is held to it without a line here.
func TestEveryStepUpRouteRefusesEveryToken(t *testing.T) {
	doc, err := contract.Parse(repoFile(t, "api/openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	r := start(t, wiring{authenticator: bearer{}, authorizer: allowAll{}})
	asked := 0
	for _, op := range doc.Operations() {
		if op.StepUp == 0 || op.Auth != "required" {
			continue
		}
		asked++
		payload := ""
		if op.Body != nil {
			payload = "{}"
		}
		status, body, _ := r.call(op.Method, stepUpPath(op), uuid.NewString(), payload)
		var problem struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal([]byte(body), &problem); err != nil || problem.Code != "step_up_required" {
			t.Errorf("%s %s with a token: %d %s", op.Method, op.Path, status, body)
		}
	}
	if asked < 5 {
		t.Fatalf("only %d operations of the contract ask for a recent passkey: the test would see nothing", asked)
	}
	r.stop()
	<-r.done
}

// quoting is an authenticator with a fault no test of the real one would show: it fails with an error that quotes what the client
// sent, as a careless message would, and the server logs the error of an authentication that failed.
type quoting struct{}

func (quoting) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	return api.Principal{}, fmt.Errorf("could not check %q %q %q", r.Header.Get("Authorization"), r.Header.Get("Cookie"), r.URL.String())
}

// No line of the log of the real server holds a token, whichever way a client puts one where the server reads it (in the header that
// carries it, in a cookie, in the address, in a parameter's name or value) and an error quotes it: the log hides it.
func TestTheLogNeverShowsAToken(t *testing.T) {
	logs := &lockedBuffer{}
	ctx, stop := context.WithCancel(t.Context())
	s := prepared(t)
	r := launchLogging(ctx, t, s, wiring{authenticator: quoting{}}, stop, logs)
	token := "lwp_" + strings.Repeat("Ab3", 31) + "Zz"
	for _, c := range []struct {
		method, path string
		headers      []string
	}{
		{"GET", "/v1/organizations/acme/members", []string{"Authorization", "Bearer " + token}},
		{"GET", "/v1/organizations/acme/members", []string{"Authorization", "Bearer " + token, "Cookie", "__Host-lw_session=" + token}},
		{"GET", "/v1/organizations/" + token + "/members", []string{"Authorization", "Bearer " + token}},
		{"GET", "/v1/organizations/acme/members?" + url.QueryEscape(token) + "=" + url.QueryEscape(token), []string{"Authorization", "Bearer " + token}},
		{"GET", "/v1/organizations/acme/members?limit=" + token, []string{"Authorization", "Bearer " + token, "X-Request-Id", token, "X-Correlation-Id", token}},
		{"POST", "/v1/organizations/acme/station-pools", []string{"Authorization", "Bearer " + token, "Idempotency-Key", token, "Content-Type", "application/json"}},
		{"GET", "/v1/access/me", []string{"Authorization", "Bearer " + token}},
	} {
		body := ""
		if c.method == "POST" {
			body = `{"name":"` + token + `"}`
		}
		r.call(c.method, c.path, "", body, c.headers...)
	}
	r.stop()
	<-r.done
	if logged := logs.String(); logged == "" || strings.Contains(logged, token) || strings.Contains(logged, token[4:]) {
		t.Errorf("the log of %d bytes holds a token or none of the server's lines", len(logged))
	}
}

// A failure the command line reports, and a complaint of an http.Server, are written through the handler that hides credentials: an
// error that quotes a token shows none, in the line of fail and in a line of the error log of the servers the program starts.
func TestTheCommandsOwnFailureAndTheServersComplaintsHideATokenToo(t *testing.T) {
	const token = "lwp" + "_0123456789abcdefABCDEF"
	var errOut strings.Builder
	if code := fail(&errOut, "the server did not start", fmt.Errorf("refused %s", token)); code != 1 || strings.Contains(errOut.String(), "0123456789") || errOut.Len() == 0 {
		t.Errorf("fail wrote %q (%d)", errOut.String(), code)
	}
	var logged strings.Builder
	serverErrorLog(slog.New(observe.Scrub(slog.NewTextHandler(&logged, nil)))).Printf("http: %s", token)
	if logged.Len() == 0 || strings.Contains(logged.String(), "0123456789") {
		t.Errorf("a server's complaint was written as %q", logged.String())
	}
}
