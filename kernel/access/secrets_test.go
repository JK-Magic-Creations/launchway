package access_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
)

// The facts an entry of the identity part may carry: ids, purposes, reasons, counts and algorithms. A fact of any other name
// fails this test, so a new one is a decision made here, in the open.
func allowedFacts() map[string]bool {
	return map[string]bool{
		"code": true, "purpose": true, "voided_live_code": true, "operator": true, "reason": true, "attempts": true,
		"sessions_ended": true, "origin": true, "passkey": true, "algorithm": true, "backup_eligible": true, "session": true,
		"previous_session": true, "step": true, "count": true, "window_seconds": true, "network": true,
	}
}

// secrets is what a test looks for in the trail and the log.
type secrets []string

func (x *secrets) keep(values ...string) {
	for _, v := range values {
		if len(v) >= 8 {
			*x = append(*x, v)
		}
	}
}

// setupKeeping registers the first operator, with a wrong code tried first, keeping every secret that crosses the wire.
func (s *server) setupKeeping(b *browser, auth *webauthntest.Authenticator, x *secrets) *webauthntest.Passkey {
	s.t.Helper()
	code, err := s.svc.IssueSetupCode(s.t.Context())
	if err != nil {
		s.t.Fatal(err)
	}
	wrong := "lwc_aaaa-bbbb-cccc-dddd-eeee-ffff-gggg-hhhh-ii"
	x.keep(code, strings.ReplaceAll(strings.TrimPrefix(code, "lwc_"), "-", ""), wrong)
	s.do(newBrowser("192.0.2.131"), "POST", "/v1/access/setup/start", map[string]string{"code": wrong})
	start := s.do(b, "POST", "/v1/access/setup/start", map[string]string{"code": code})
	challenge, handle := creation(s.t, start)
	x.keep(challenge, b64(handle), b.cookies[access.CeremonyCookie])
	p, reg, err := auth.Register(challenge, handle)
	if err != nil {
		s.t.Fatal(err)
	}
	x.keep(b64(p.ID), reg.Response.AttestationObject, reg.Response.ClientDataJSON)
	if got := s.do(b, "POST", "/v1/access/setup/finish", map[string]any{"credential": reg}); got.status != 204 {
		s.t.Fatal(got.status)
	}
	x.keep(b.cookies[access.SessionCookie])
	return p
}

// signInKeeping signs in and steps up, keeping every secret that crosses the wire.
func (s *server) signInKeeping(b *browser, auth *webauthntest.Authenticator, p *webauthntest.Passkey, x *secrets) {
	s.t.Helper()
	start := s.do(b, "POST", "/v1/access/sign-in/start", map[string]any{})
	x.keep(request(s.t, start), b.cookies[access.CeremonyCookie])
	as, err := auth.Assert(request(s.t, start), p)
	if err != nil {
		s.t.Fatal(err)
	}
	x.keep(as.Response.Signature, as.Response.AuthenticatorData)
	s.do(b, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": as})
	x.keep(b.cookies[access.SessionCookie])
	up := s.do(b, "POST", "/v1/access/step-up/start", map[string]any{})
	var st access.StartedRequest
	if err = json.Unmarshal(up.body, &st); err != nil {
		s.t.Fatal(err)
	}
	x.keep(st.Options.Challenge)
	if as, err = auth.Assert(st.Options.Challenge, p); err != nil {
		s.t.Fatal(err)
	}
	if got := s.do(b, "POST", "/v1/access/step-up/finish", map[string]any{"ceremony": st.Ceremony, "credential": as}); got.status != 204 {
		s.t.Fatal(got.status)
	}
	x.keep(b.cookies[access.SessionCookie])
}

// No secret reaches the trail or the log: not a host code (right or wrong), a cookie, a challenge, a credential id or a user
// handle, through a setup, a refused code, sign-ins, a step-up and a sign-out; and every fact of every entry is one of the
// operational facts allowed.
func TestNoSecretReachesTheTrailOrTheLog(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	var x secrets
	auth := webauthntest.New(origin, "launchway.test")
	b := newBrowser("192.0.2.130")
	p := s.setupKeeping(b, auth, &x)
	s.signInKeeping(b, auth, p, &x)
	s.do(b, "POST", "/v1/access/sign-out", map[string]any{})
	allowed := allowedFacts()
	var texts []string
	for _, e := range w.trail() {
		texts = append(texts, string(e.Facts))
		var facts map[string]any
		if err := json.Unmarshal(e.Facts, &facts); err != nil {
			t.Fatal(err)
		}
		for name := range facts {
			if !allowed[name] {
				t.Errorf("%s carries the fact %q, which is not one of the allowed", e.Kind, name)
			}
		}
	}
	texts = append(texts, w.logs.String())
	for _, secret := range x {
		if contains(secret, texts...) {
			t.Errorf("a secret of %d characters reached the trail or the log", len(secret))
		}
	}
	if len(x) < 12 {
		t.Fatalf("only %d secrets were looked for", len(x))
	}
}

// A change to the operators that is not recorded in the installation's trail is refused by the database.
func TestTheDatabaseRefusesAnUnrecordedChangeToTheOperators(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	if err := s.svc.AddOperatorUnrecorded(t.Context()); err == nil {
		t.Fatal("an operator was added with no entry in the trail")
	}
	if st, err := s.svc.State(t.Context()); err != nil || st.Operators != 0 {
		t.Fatalf("%+v %v", st, err)
	}
}
