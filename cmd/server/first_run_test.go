package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/trail"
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
func (r *running) browse(cookies map[string]string, method, path string, body any, headers ...string) (int, []byte) {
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
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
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
func (r *running) registerWith(cookies map[string]string, code string) (*webauthntest.Authenticator, *webauthntest.Passkey) {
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
	auth := webauthntest.New(publicOrigin, "launchway.test")
	passkey, reg, err := auth.Register(o.Challenge, handle)
	if err != nil {
		r.t.Fatal(err)
	}
	if status, body = r.browse(cookies, "POST", "/v1/access/setup/finish", map[string]any{"credential": reg}); status != 204 {
		r.t.Fatalf("finish: %d %s", status, body)
	}
	return auth, passkey
}

// operatorSignsIn signs the operator in to the browser of the cookies.
func (r *running) operatorSignsIn(cookies map[string]string, auth *webauthntest.Authenticator, passkey *webauthntest.Passkey) {
	r.t.Helper()
	status, body := r.browse(cookies, "POST", "/v1/access/sign-in/start", map[string]any{})
	var o access.RequestOptions
	if err := json.Unmarshal(body, &o); status != 200 || err != nil {
		r.t.Fatalf("start the sign-in: %d %s", status, body)
	}
	as, err := auth.Assert(o.Challenge, passkey)
	if err != nil {
		r.t.Fatal(err)
	}
	if status, body = r.browse(cookies, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": as}); status != 204 {
		r.t.Fatalf("finish the sign-in: %d %s", status, body)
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
	t.Run("recovery", func(t *testing.T) { recoveryCodes(t, s, r, cookies) })
	r.stop()
	<-r.done
}

// recoveryCodes runs recovery-code as the host would: refused without an operator and a reason, and for an operator who does not
// exist; for one who does, it prints one code and nothing else.
func recoveryCodes(t *testing.T, s setup, r *running, cookies map[string]string) {
	var me access.Me
	status, body := r.browse(cookies, "GET", "/v1/access/me", nil)
	if err := json.Unmarshal(body, &me); status != 200 || err != nil {
		t.Fatalf("who am I: %d %s", status, body)
	}
	recovery := func(extra ...string) (int, string) {
		var out bytes.Buffer
		code := run(t.Context(), t.Context(), append(append([]string{"recovery-code"}, s.hostArgs()...), extra...), &out, io.Discard, wiring{})
		return code, out.String()
	}
	for name, extra := range map[string][]string{
		"no operator":      {"-reason", "lost"},
		"no reason":        {"-operator", me.Operator.String()},
		"no such operator": {"-operator", "00000000-0000-7000-8000-000000000001", "-reason", "lost"},
	} {
		if code, out := recovery(extra...); code == 0 || out != "" {
			t.Errorf("%s: exit %d, printed %q", name, code, out)
		}
	}
	code, out := recovery("-operator", me.Operator.String(), "-reason", "lost every passkey")
	if lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n"); code != 0 || len(lines) != 1 || !strings.HasPrefix(lines[0], "lwc_") {
		t.Errorf("a recovery code: exit %d, printed %d lines", code, len(lines))
	}
}

// A person's recovery code starts with lwc_, as every code the host prints does, and is told from the code that makes the first
// operator by its length alone: it carries the code's id, so its text is twice as long.
func TestAPersonRecoveryCodeStartsWithLwc(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	cookies := map[string]string{}
	setupCode := hostCodeOf(t, s)
	r.registerWith(cookies, setupCode)
	recovery := func(extra ...string) (int, string) {
		var out bytes.Buffer
		code := run(t.Context(), t.Context(), append(append([]string{"recovery-code"}, s.hostArgs()...), extra...), &out, io.Discard, wiring{})
		return code, out.String()
	}
	ownerCodes(t, r, cookies, recovery, setupCode)
	r.stop()
	<-r.done
}

// ownerCodes runs recovery-code for the Owner of an Organization named by its slug alone: refused while it has no Owner, and
// with a member named too; once the first Owner has accepted, it prints one code.
func ownerCodes(t *testing.T, r *running, cookies map[string]string, recovery func(...string) (int, string), setupCode string) {
	status, body := r.browse(cookies, "POST", "/v1/operator/organizations", map[string]string{"slug": "acme", "name": "Acme", "key": "create-acme-1"})
	var created struct {
		Invitation struct {
			Link string `json:"link"`
		} `json:"invitation"`
	}
	if err := json.Unmarshal(body, &created); status != 201 || err != nil {
		t.Fatalf("create: %d %s", status, body)
	}
	owner := []string{"-organization", "acme", "-owner", "-reason", access.RecoveryLostPasskeys}
	if code, out := recovery(owner...); code == 0 || out != "" {
		t.Errorf("with no Owner: exit %d, printed %q", code, out)
	}
	_, text, _ := strings.Cut(created.Invitation.Link, "#")
	joined := map[string]string{}
	status, body = r.browse(joined, "POST", "/v1/access/invitations/start", map[string]string{"invitation": text})
	var o access.CreationOptions
	if err := json.Unmarshal(body, &o); status != 200 || err != nil {
		t.Fatalf("start: %d %s", status, body)
	}
	handle, err := base64.RawURLEncoding.DecodeString(o.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, reg, err := webauthntest.New(publicOrigin, "launchway.test").Register(o.Challenge, handle)
	if err != nil {
		t.Fatal(err)
	}
	if status, body = r.browse(joined, "POST", "/v1/access/invitations/finish", map[string]any{"credential": reg}); status != 204 {
		t.Fatalf("finish: %d %s", status, body)
	}
	if code, out := recovery(append(owner, "-member", "00000000-0000-7000-8000-000000000001")...); code == 0 || out != "" {
		t.Errorf("-owner with -member: exit %d, printed %q", code, out)
	}
	code, out := recovery(owner...)
	wantPersonCode(t, code, out, setupCode)
}

// wantPersonCode wants the output of recovery-code to be one line that starts with lwc_ and carries twice the characters of a
// first-operator code, since it carries its own id.
func wantPersonCode(t *testing.T, code int, out, setupCode string) {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if code != 0 || len(lines) != 1 || !strings.HasPrefix(lines[0], "lwc_") || strings.HasPrefix(lines[0], "lwp_") {
		t.Fatalf("the Owner's recovery code: exit %d, printed %d lines", code, len(lines))
	}
	if body, first := strings.ReplaceAll(strings.TrimPrefix(lines[0], "lwc_"), "-", ""), strings.ReplaceAll(strings.TrimPrefix(setupCode, "lwc_"), "-", ""); len(body) != 2*len(first) {
		t.Errorf("a person's recovery code has %d characters after its prefix and a first-operator code %d", len(body), len(first))
	}
}

// A host command refuses to run without the database, the keyring or the origin, or with a flag it does not know, and prints
// nothing.
func TestTheHostsCommandsRefuseAnIncompleteConfiguration(t *testing.T) {
	s := newSetup(t)
	full := s.hostArgs()
	without := func(flag string) []string {
		var out []string
		for i := 0; i+1 < len(full); i += 2 {
			if full[i] != flag {
				out = append(out, full[i], full[i+1])
			}
		}
		return out
	}
	cases := map[string][]string{
		"no database":  without("-database-url-file"),
		"no keyring":   without("-keyring-file"),
		"no origin":    without("-public-origin"),
		"unknown flag": append(append([]string{}, full...), "-unknown", "x"),
		"stray word":   append(append([]string{}, full...), "extra"),
		"missing file": append(without("-database-url-file"), "-database-url-file", t.TempDir()+"/missing"),
		"bad key ref":  append(without("-key-ref"), "-key-ref", "unknown"),
	}
	for name, args := range cases {
		var out bytes.Buffer
		if code := run(t.Context(), t.Context(), append([]string{"setup-code"}, args...), &out, io.Discard, wiring{}); code == 0 || out.Len() != 0 {
			t.Errorf("%s: exit %d, printed %d bytes", name, code, out.Len())
		}
	}
}

// An operator signed in with a passkey reads the installation's trail on the real server, and the read is in it, in the
// operator's name; without a session nobody reads it.
func TestASignedInOperatorReadsTheInstallationsTrailAndTheReadIsInIt(t *testing.T) {
	s := newSetup(t)
	// The database stamps each entry with its own time and a window ends a day after the server's, so the server's fake clock
	// starts at the machine's time.
	r := startOn(t, s, wiring{clock: clock.NewFake(time.Now().UTC())})
	cookies := map[string]string{}
	if status, body := r.browse(cookies, "GET", "/v1/installation/trail", nil); status != 401 {
		t.Fatalf("the trail without a session: %d %s", status, body)
	}
	r.registerWith(cookies, hostCodeOf(t, s))
	var me access.Me
	if status, body := r.browse(cookies, "GET", "/v1/access/me", nil); status != 200 || json.Unmarshal(body, &me) != nil {
		t.Fatalf("who am I: %d %s", status, body)
	}
	if status, body := r.browse(cookies, "GET", "/v1/installation/trail", nil); status != 200 {
		t.Fatalf("the first read: %d %s", status, body)
	}
	status, body := r.browse(cookies, "GET", "/v1/installation/trail?kind=trail.read", nil)
	var page trail.InstallationPage
	if err := json.Unmarshal(body, &page); status != 200 || err != nil || len(page.Items) == 0 {
		t.Fatalf("the second read: %d %s", status, body)
	}
	first := page.Items[len(page.Items)-1]
	if first.Kind != "trail.read" || first.Actor.Kind != "operator" || first.Actor.Ref == nil || *first.Actor.Ref != me.Operator {
		t.Errorf("the first read is in the trail as %+v", first)
	}
	r.stop()
	<-r.done
}
