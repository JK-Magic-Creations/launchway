package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
)

// hostArgs are the flags of the host's code commands on a setup: the database, the keyring and the origin.
func (s setup) hostArgs() []string {
	var out []string
	for i := 0; i+1 < len(s.args); i += 2 {
		switch s.args[i] {
		case "-cell", "-database-url-file", "-keyring-file", "-key-ref", "-public-origin":
			out = append(out, s.args[i], s.args[i+1])
		}
	}
	return out
}

// browse sends a request as a browser of the installation's origin with the cookies given, and keeps the cookies it is sent.
func (r *running) browse(cookies map[string]string, method, path string, body any) (int, []byte) {
	r.t.Helper()
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			r.t.Fatal(err)
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(r.t.Context(), method, r.base+path, rd)
	if err != nil {
		r.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", publicOrigin)
		req.Header.Set(access.CSRFHeader, "1")
	}
	for name, value := range cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	}
	res, err := r.client.Do(r.t.Context(), req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			r.t.Error(cerr)
		}
	}()
	text, err := io.ReadAll(res.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, c := range res.Cookies() {
		if c.MaxAge < 0 || c.Value == "" {
			delete(cookies, c.Name)
		} else {
			cookies[c.Name] = c.Value
		}
	}
	return res.StatusCode, text
}

// hostCodeOf runs setup-code and returns the one line it prints.
func hostCodeOf(t *testing.T, s setup) string {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := run(t.Context(), t.Context(), append([]string{"setup-code"}, s.hostArgs()...), &out, &errOut, wiring{}); code != 0 {
		t.Fatalf("setup-code exited %d: %s", code, errOut.String())
	}
	code := strings.TrimSpace(out.String())
	if !strings.HasPrefix(code, "lwc_") || strings.Count(out.String(), "\n") != 1 || strings.Contains(errOut.String(), code) {
		t.Fatalf("setup-code printed %d lines", strings.Count(out.String(), "\n"))
	}
	return code
}

// registerWith registers the first operator's passkey with a host code, in the browser whose cookies are given.
func (r *running) registerWith(cookies map[string]string, code string) {
	r.t.Helper()
	status, body := r.browse(cookies, "POST", "/v1/access/setup/start", map[string]string{"code": code})
	var o access.CreationOptions
	if err := json.Unmarshal(body, &o); status != 200 || err != nil {
		r.t.Fatalf("start: %d %s", status, body)
	}
	handle, err := base64.RawURLEncoding.DecodeString(o.User.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	_, reg, err := webauthntest.New(publicOrigin, "launchway.test").Register(o.Challenge, handle)
	if err != nil {
		r.t.Fatal(err)
	}
	if status, body = r.browse(cookies, "POST", "/v1/access/setup/finish", map[string]any{"credential": reg}); status != 204 {
		r.t.Fatalf("finish: %d %s", status, body)
	}
}

// The first run: with no operator the API lets nobody in; the host prints a one-time code, which registers the first operator's
// passkey, after which the operator asks who they are and reads the installation's state. A second first-operator code is
// refused, and nothing but the code is printed.
func TestTheFirstOperatorSignsUpWithTheHostsCodeOnTheRealServer(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	cookies := map[string]string{}
	for _, path := range []string{"/v1/access/me", "/v1/access/installation"} {
		if status, body := r.browse(cookies, "GET", path, nil); status != 401 {
			t.Fatalf("%s before the first operator: %d %s", path, status, body)
		}
	}
	r.registerWith(cookies, hostCodeOf(t, s))
	if status, body := r.browse(cookies, "GET", "/v1/access/me", nil); status != 200 {
		t.Fatalf("who am I: %d %s", status, body)
	}
	var st access.InstallationState
	status, body := r.browse(cookies, "GET", "/v1/access/installation", nil)
	if err := json.Unmarshal(body, &st); status != 200 || err != nil || st.Operators != 1 || st.Cell != "main" {
		t.Fatalf("the installation: %d %s", status, body)
	}
	var out bytes.Buffer
	if code := run(t.Context(), t.Context(), append([]string{"setup-code"}, s.hostArgs()...), &out, io.Discard, wiring{}); code != 1 || out.Len() != 0 {
		t.Errorf("a second first-operator code: exit %d, printed %d bytes", code, out.Len())
	}
	r.stop()
	<-r.done
}
