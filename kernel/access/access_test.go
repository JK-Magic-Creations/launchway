package access_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// With no operator, the API lets nobody in; after the setup the first operator can ask who they are and read the installation's
// state, signs out, and signs in again with the passkey.
func TestTheFirstOperatorSignsUpWithAHostCodeAndSignsIn(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	b := newBrowser("192.0.2.10")
	if status, _ := s.me(b); status != 401 {
		t.Fatalf("before the setup, who-am-I answered %d", status)
	}
	if got := s.do(b, "GET", "/v1/access/installation", nil); got.status != 401 {
		t.Fatalf("before the setup, the installation answered %d", got.status)
	}
	a := webauthntest.New(origin, "launchway.test")
	p := s.setup(b, a)
	status, me := s.me(b)
	if status != 200 || me.Operator == uuid.Nil || me.Session == uuid.Nil || !me.AuthenticatedAt.Equal(w.clk.Now()) {
		t.Fatalf("after the setup: %d %+v", status, me)
	}
	s.expectInstallation(b, 1)
	if got := s.do(b, "POST", "/v1/access/sign-out", map[string]any{}); got.status != 204 {
		t.Fatalf("sign out: %d %s", got.status, got.body)
	}
	if status, _ = s.me(b); status != 401 {
		t.Fatalf("after signing out: %d", status)
	}
	if got := s.signIn(b, a, p); got.status != 204 {
		t.Fatalf("sign in: %d %s", got.status, got.body)
	}
	status, again := s.me(b)
	if status != 200 || again.Operator != me.Operator || again.Session == me.Session {
		t.Fatalf("after signing in: %d %+v (before %+v)", status, again, me)
	}
	w.expectKinds(map[string]int{
		access.KindKeyMade: 1, access.KindCodeIssued: 1, access.KindCodeAccepted: 1, access.KindCodeUsed: 1, access.KindOperatorCreated: 1,
		access.KindPasskeyAdded: 1, access.KindSignedIn: 1, access.KindSessionEnded: 1, access.KindSessionStarted: 2,
	})
}

// The session cookie is held by the browser to this origin, a secure connection and the whole path, out of the page's scripts and
// off every request another site starts; it lives as long as the session can.
func TestTheSessionCookieIsHostOnlySecureHTTPOnlyAndStrict(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	b := newBrowser("192.0.2.11")
	a := webauthntest.New(origin, "launchway.test")
	code, err := s.svc.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	start := s.do(b, "POST", "/v1/access/setup/start", map[string]string{"code": code})
	challenge, handle := creation(t, start)
	_, reg, err := a.Register(challenge, handle)
	if err != nil {
		t.Fatal(err)
	}
	finish := s.do(b, "POST", "/v1/access/setup/finish", map[string]any{"credential": reg})
	if finish.status != 204 {
		t.Fatalf("%d %s", finish.status, finish.body)
	}
	lines := append(start.header.Values("Set-Cookie"), finish.header.Values("Set-Cookie")...)
	seen := map[string]bool{}
	for _, line := range lines {
		name, _, _ := strings.Cut(line, "=")
		seen[name] = true
		attrs := strings.Split(line, "; ")[1:]
		slices.Sort(attrs)
		var maxAge string
		var rest []string
		for _, a := range attrs {
			if v, ok := strings.CutPrefix(a, "Max-Age="); ok {
				maxAge = v
				continue
			}
			rest = append(rest, a)
		}
		if !strings.HasPrefix(name, "__Host-") || strings.Join(rest, "; ") != "HttpOnly; Path=/; SameSite=Strict; Secure" || maxAge == "" {
			t.Errorf("a cookie is not held to the host, the connection and the browser: %s", line)
		}
	}
	for _, c := range finish.cookies {
		if c.Name == access.SessionCookie && c.MaxAge != int(access.SessionLife/time.Second) {
			t.Errorf("the session cookie lives %d s", c.MaxAge)
		}
	}
	if !seen[access.SessionCookie] || !seen[access.CeremonyCookie] {
		t.Errorf("cookies set: %v", seen)
	}
}

// A host code is used once: the setup it started cannot be started again with it, a new code voids the old one, and a code is
// refused once it expires. Wrong tries slow it and never void it (the two tests that follow).
func TestAHostCodeIsUsedOnceReplacedByANewCodeEndedByTimeAndSlowedByWrongTries(t *testing.T) {
	t.Run("used once", func(t *testing.T) {
		w := newWorld(t)
		s := w.server()
		code, err := s.svc.IssueSetupCode(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		s.register(newBrowser("192.0.2.20"), webauthntest.New(origin, "launchway.test"), code)
		if got := s.do(newBrowser("192.0.2.21"), "POST", "/v1/access/setup/start", map[string]string{"code": code}); got.status != 401 {
			t.Errorf("a used code: %d %s", got.status, got.body)
		}
		if _, err = s.svc.IssueSetupCode(t.Context()); !errors.Is(err, access.ErrOperatorExists) {
			t.Errorf("a first-operator code once an operator exists: %v", err)
		}
	})
	t.Run("a new code voids the old", func(t *testing.T) {
		w := newWorld(t)
		s := w.server()
		old, err := s.svc.IssueSetupCode(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.svc.IssueSetupCode(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := s.do(newBrowser("192.0.2.22"), "POST", "/v1/access/setup/start", map[string]string{"code": old}); got.status != 401 {
			t.Errorf("a voided code: %d %s", got.status, got.body)
		}
	})
	t.Run("expired", func(t *testing.T) {
		w := newWorld(t)
		s := w.server()
		code, err := s.svc.IssueSetupCode(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		w.clk.Advance(access.CodeLife)
		if got := s.do(newBrowser("192.0.2.23"), "POST", "/v1/access/setup/start", map[string]string{"code": code}); got.status != 401 {
			t.Errorf("an expired code: %d %s", got.status, got.body)
		}
	})
}

// An address that floods a host code with wrong tries slows only itself: the operator at another address uses the code, the
// flooding address is not compared even with the right code, and only the compared tries are each in the trail.
func TestAnAddressThatFloodsAHostCodeSlowsOnlyItself(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	code, err := s.svc.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	wrong := wrongCode(code)
	attacker := newBrowser("203.0.113.9")
	// Three wrong tries a second from one address for a minute: more than the address may make, and more than the old
	// allowance of every address together.
	// Each try claims another client in X-Forwarded-For: from a peer that is not a trusted proxy the claim is ignored.
	for i := range 60 {
		w.clk.Advance(time.Second)
		for j := range 3 {
			claim := fmt.Sprintf("198.18.%d.%d", i, j)
			if got := s.do(attacker, "POST", "/v1/access/setup/start", map[string]string{"code": wrong}, "X-Forwarded-For", claim); got.status != 401 {
				t.Fatalf("a wrong try: %d %s", got.status, got.body)
			}
		}
	}
	// The operator, at another address, is not held up by the flood.
	if got := s.do(newBrowser("192.0.2.25"), "POST", "/v1/access/setup/start", map[string]string{"code": code}); got.status != 200 {
		t.Errorf("the right code from another address during the flood: %d %s", got.status, got.body)
	}
	// The flooding address is slowed: even the right code is not compared from it now.
	if got := s.do(attacker, "POST", "/v1/access/setup/start", map[string]string{"code": code}); got.status != 401 {
		t.Errorf("the right code from the flooding address: %d %s", got.status, got.body)
	}
	// Only the compared tries are each in the trail: the free ones, then one for each interval of the address in the 59
	// seconds from the first try to the last.
	compared := access.CodeTriesFree + int(59*time.Second/access.CodeAddressEvery)
	if n := w.kinds()[access.KindCodeRefused]; n != compared {
		t.Errorf("refused tries in the trail: %d, want %d", n, compared)
	}
}

// All addresses together are held to a cap on compared tries, which slows a host code and never voids it.
func TestAllAddressesTogetherAreHeldToACapThatNeverVoidsAHostCode(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	code, err := s.svc.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	wrong := wrongCode(code)
	for i := range access.CodeTriesBurst {
		b := newBrowser(fmt.Sprintf("198.51.%d.%d", 100+i/250, 1+i%250))
		if got := s.do(b, "POST", "/v1/access/setup/start", map[string]string{"code": wrong}); got.status != 401 {
			t.Fatalf("wrong try %d: %d %s", i, got.status, got.body)
		}
	}
	if got := s.do(newBrowser("192.0.2.26"), "POST", "/v1/access/setup/start", map[string]string{"code": code}); got.status != 401 {
		t.Errorf("the right code with every try of the moment taken: %d %s", got.status, got.body)
	}
	w.clk.Advance(access.CodeTryEvery)
	if got := s.do(newBrowser("192.0.2.26"), "POST", "/v1/access/setup/start", map[string]string{"code": code}); got.status != 200 {
		t.Errorf("the right code a moment later: %d %s", got.status, got.body)
	}
	if n := w.kinds()[access.KindCodeRefused]; n != access.CodeTriesBurst {
		t.Errorf("refused tries in the trail: %d", n)
	}
}

// wrongCode is another code of the same shape: the first character of the body carries 5 bits of the secret.
func wrongCode(code string) string {
	first := len("lwc_")
	return code[:first] + map[bool]string{true: "b", false: "a"}[code[first] == 'a'] + code[first+1:]
}

// A host code has one spelling: a text with the unused bits of its last character set reads as no code.
func TestAHostCodeHasOneSpelling(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	code, err := s.svc.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// The last character's 2 unused bits are 0 in the printed code; setting the lowest names the same secret in another
	// spelling.
	const alphabet = "abcdefghijklmnopqrstuvwxyz234567"
	last := strings.IndexByte(alphabet, code[len(code)-1])
	other := code[:len(code)-1] + string(alphabet[last|1])
	if got := s.do(newBrowser("192.0.2.26"), "POST", "/v1/access/setup/start", map[string]string{"code": other}); got.status != 401 {
		t.Errorf("the code with its unused bits set: %d", got.status)
	}
	if got := s.do(newBrowser("192.0.2.27"), "POST", "/v1/access/setup/start", map[string]string{"code": code}); got.status != 200 {
		t.Errorf("the code as printed: %d %s", got.status, got.body)
	}
}

// A host code is read in its own alphabet only: ASCII letters in either case, the digits 2 to 7, dashes and spaces. A character
// that only folds to one of them, such as the Kelvin sign for k, and space that is not ASCII are refused.
func TestAHostCodeIsReadInItsOwnAlphabetOnly(t *testing.T) {
	const text = "lwc_kkkk-aaaa-bbbb-cccc-dddd-eeee-ee"
	secret, ok := access.ParseCode(text)
	if !ok {
		t.Fatal("the code as printed is not read")
	}
	for name, typed := range map[string]string{
		"in upper case":          strings.ToUpper(text),
		"with no dashes":         strings.ReplaceAll(text, "-", ""),
		"with spaces":            " " + strings.ReplaceAll(text, "-", " ") + "\t",
		"with spaces and dashes": strings.ReplaceAll(text, "-", " - "),
	} {
		if got, ok := access.ParseCode(typed); !ok || !bytes.Equal(got, secret) {
			t.Errorf("%s: not read as the code", name)
		}
	}
	for name, typed := range map[string]string{
		"a Kelvin sign for k":          strings.Replace(text, "k", "\u212a", 1),
		"a no-break space at the end":  text + "\u00a0",
		"a no-break space in the code": strings.Replace(text, "-", "\u00a0", 1),
		"a full-width letter":          strings.Replace(text, "a", "\uff41", 1),
		"a Kelvin sign in upper case":  strings.Replace(strings.ToUpper(text), "K", "\u212a", 1),
	} {
		if _, ok := access.ParseCode(typed); ok {
			t.Errorf("%s: read as a code", name)
		}
	}
}

// The recovery code is the only way to a new passkey once an operator exists: it is issued for an operator with a reason, which
// the trail keeps; its use registers a passkey, ends every session of the operator and removes the passkeys it replaces.
func TestARecoveryCodeRegistersAPasskeyAndEndsTheOperatorsSessions(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	old := newBrowser("192.0.2.30")
	lost := s.setup(old, a)
	_, me := s.me(old)
	if _, err := s.svc.IssueRecoveryCode(t.Context(), uuid.New(), "lost"); !errors.Is(err, access.ErrNoOperator) {
		t.Errorf("a recovery code for nobody: %v", err)
	}
	if _, err := s.svc.IssueRecoveryCode(t.Context(), me.Operator, ""); !errors.Is(err, access.ErrReason) {
		t.Errorf("a recovery code with no reason: %v", err)
	}
	code, err := s.svc.IssueRecoveryCode(t.Context(), me.Operator, "the laptop with the passkey was lost")
	if err != nil {
		t.Fatal(err)
	}
	fresh := newBrowser("192.0.2.31")
	p := s.register(fresh, webauthntest.New(origin, "launchway.test"), code)
	if status, _ := s.me(old); status != 401 {
		t.Errorf("the old session after a recovery: %d", status)
	}
	status, now := s.me(fresh)
	if status != 200 || now.Operator != me.Operator {
		t.Errorf("after a recovery: %d %+v", status, now)
	}
	if p == nil {
		t.Fatal("no passkey")
	}
	// The passkey the recovery replaced, lost or stolen, signs in no more.
	if got := s.signIn(newBrowser("192.0.2.32"), a, lost); got.status != 401 {
		t.Errorf("the replaced passkey after a recovery: %d", got.status)
	}
	if n := w.kinds()[access.KindPasskeyRemoved]; n != 1 {
		t.Errorf("passkeys removed by the recovery in the trail: %d", n)
	}
	var reason bool
	for _, e := range w.trail() {
		if e.Kind == access.KindCodeIssued && strings.Contains(string(e.Facts), "the laptop with the passkey was lost") && e.ActorKind == "system" {
			reason = true
		}
	}
	if !reason {
		t.Error("the trail does not keep the recovery's reason, as the system's")
	}
}

// A ceremony is bound to the browser that started it and is used once: its cookie in another browser, a replay of a finished
// one, a step of another ceremony and an expired one are refused.
func TestACeremonyIsBoundToItsBrowserUsedOnceOfOneKindAndShortLived(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	p := s.setup(newBrowser("192.0.2.40"), a)

	// Another browser with no cookie, or with its own, cannot finish this one's sign-in.
	b := newBrowser("192.0.2.41")
	start := s.do(b, "POST", "/v1/access/sign-in/start", map[string]any{})
	as, err := a.Assert(request(t, start), p)
	if err != nil {
		t.Fatal(err)
	}
	other := newBrowser("192.0.2.42")
	s.do(other, "POST", "/v1/access/sign-in/start", map[string]any{})
	if got := s.do(other, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": as}); got.status != 401 {
		t.Errorf("another browser's ceremony: %d", got.status)
	}
	if got := s.do(newBrowser("192.0.2.43"), "POST", "/v1/access/sign-in/finish", map[string]any{"credential": as}); got.status != 401 {
		t.Errorf("no ceremony: %d", got.status)
	}
	ceremony := b.cookies[access.CeremonyCookie]
	forged := newBrowser("192.0.2.47")
	forged.cookies[access.CeremonyCookie] = ceremony[:40] + strings.Repeat(map[bool]string{true: "B", false: "A"}[ceremony[40] == 'A'], 24)
	if got := s.do(forged, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": as}); got.status != 401 {
		t.Errorf("the ceremony's id with another secret: %d", got.status)
	}
	if got := s.do(b, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": as}); got.status != 204 {
		t.Fatalf("the browser's own: %d %s", got.status, got.body)
	}
	replay := newBrowser("192.0.2.44")
	replay.cookies[access.CeremonyCookie] = ceremony
	if got := s.do(replay, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": as}); got.status != 401 {
		t.Errorf("a replay: %d", got.status)
	}

	// A sign-in's ceremony does not finish a setup.
	c := newBrowser("192.0.2.45")
	start = s.do(c, "POST", "/v1/access/sign-in/start", map[string]any{})
	_, reg, err := a.Register(request(t, start), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.do(c, "POST", "/v1/access/setup/finish", map[string]any{"credential": reg}); got.status != 401 {
		t.Errorf("a sign-in's ceremony finishing a setup: %d", got.status)
	}

	// A ceremony past its time is refused.
	d := newBrowser("192.0.2.46")
	start = s.do(d, "POST", "/v1/access/sign-in/start", map[string]any{})
	as, err = a.Assert(request(t, start), p)
	if err != nil {
		t.Fatal(err)
	}
	w.clk.Advance(access.CeremonyLife)
	if got := s.do(d, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": as}); got.status != 401 {
		t.Errorf("an expired ceremony: %d", got.status)
	}
}

// A sign-in is refused unless the authenticator verified the user, the answer is for this origin, and the counter of a passkey
// that counts went up; a credential id is registered once.
func TestASignInNeedsUserVerificationTheOriginAndAGrowingCounter(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	a.Counter = true
	p := s.setup(newBrowser("192.0.2.50"), a)

	noUV := webauthntest.New(origin, "launchway.test")
	noUV.UserVerified, noUV.Counter = false, true
	if got := s.signIn(newBrowser("192.0.2.51"), noUV, p); got.status != 401 {
		t.Errorf("no user verification: %d", got.status)
	}
	elsewhere := webauthntest.New("https://evil.test", "launchway.test")
	elsewhere.Counter = true
	if got := s.signIn(newBrowser("192.0.2.52"), elsewhere, p); got.status != 401 {
		t.Errorf("another origin: %d", got.status)
	}
	if got := s.signIn(newBrowser("192.0.2.53"), a, p); got.status != 204 {
		t.Fatalf("a good sign-in: %d %s", got.status, got.body)
	}
	p.SetCount(1)
	a.Counter = false
	if got := s.signIn(newBrowser("192.0.2.54"), a, p); got.status != 401 {
		t.Errorf("a counter that went back: %d", got.status)
	}

	// The same credential id again is a conflict.
	signedIn := newBrowser("192.0.2.55")
	p.SetCount(1000)
	if got := s.signIn(signedIn, a, p); got.status != 204 {
		t.Fatalf("a sign-in with a counter that grew: %d %s", got.status, got.body)
	}
	start := s.do(signedIn, "POST", "/v1/access/passkeys/start", map[string]any{})
	var sc access.StartedCreation
	if err := json.Unmarshal(start.body, &sc); err != nil || start.status != 200 {
		t.Fatalf("%d %s", start.status, start.body)
	}
	again := s.do(signedIn, "POST", "/v1/access/passkeys/finish", map[string]any{"ceremony": sc.Ceremony, "credential": a.Reregister(sc.Options.Challenge, p)})
	if again.status != 409 || again.code(t) != "conflict" {
		t.Errorf("a credential id registered twice: %d %s", again.status, again.body)
	}
}

// A credential id shorter than 16 bytes is refused as any bad registration is, and the code stays unused.
func TestAShortCredentialIDIsRefused(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	code, err := s.svc.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	a := webauthntest.New(origin, "launchway.test")
	a.IDBytes = 15
	b := newBrowser("192.0.2.57")
	start := s.do(b, "POST", "/v1/access/setup/start", map[string]string{"code": code})
	challenge, handle := creation(t, start)
	_, reg, err := a.Register(challenge, handle)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.do(b, "POST", "/v1/access/setup/finish", map[string]any{"credential": reg}); got.status != 401 {
		t.Errorf("a credential id of 15 bytes: %d %s", got.status, got.body)
	}
	has, err := s.svc.HasOperator(t.Context())
	if err != nil || has {
		t.Errorf("an operator after a refused registration: %v %v", has, err)
	}
	if got := s.do(newBrowser("192.0.2.58"), "POST", "/v1/access/setup/start", map[string]string{"code": code}); got.status != 200 {
		t.Errorf("the code after a refused registration: %d", got.status)
	}
}

// A sign-in says nothing of whether an operator or a passkey exists: its start is the same with or without an operator, and a
// passkey nobody registered is refused the same way as a known one with a bad signature.
func TestASignInIsNoOracle(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	b := newBrowser("192.0.2.60")
	empty := s.do(b, "POST", "/v1/access/sign-in/start", map[string]any{})
	a := webauthntest.New(origin, "launchway.test")
	p := s.setup(newBrowser("192.0.2.61"), a)
	full := s.do(b, "POST", "/v1/access/sign-in/start", map[string]any{})
	var e, f access.RequestOptions
	if json.Unmarshal(empty.body, &e) != nil || json.Unmarshal(full.body, &f) != nil || empty.status != full.status || len(e.AllowCredentials) != 0 || len(f.AllowCredentials) != 0 || e.RPID != f.RPID {
		t.Errorf("the start differs: %s / %s", empty.body, full.body)
	}
	stranger := webauthntest.New(origin, "launchway.test")
	unknown, _, err := stranger.Register("AAAA", make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	r1 := s.signIn(newBrowser("192.0.2.62"), stranger, unknown)
	wrong := webauthntest.New(origin, "launchway.test")
	wrong.Present = false
	r2 := s.signIn(newBrowser("192.0.2.63"), wrong, p)
	if r1.status != 401 || r2.status != r1.status || r1.code(t) != r2.code(t) || string(r1.body) != strings.Replace(string(r2.body), requestID(t, r2), requestID(t, r1), 1) {
		t.Errorf("an unknown passkey and a bad answer differ: %s / %s", r1.body, r2.body)
	}
}

func requestID(t *testing.T, r reply) string {
	t.Helper()
	var p struct {
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(r.body, &p); err != nil {
		t.Fatal(err)
	}
	return p.RequestID
}

// A session ends an hour after its last request, and twelve hours after it started whatever happens.
func TestASessionEndsWhenIdleForAnHourAndAfterTwelveHours(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	b := newBrowser("192.0.2.70")
	p := s.setup(b, a)
	w.clk.Advance(access.SessionIdle - time.Second)
	if status, _ := s.me(b); status != 200 {
		t.Fatalf("just under an hour idle: %d", status)
	}
	w.clk.Advance(access.SessionIdle)
	if status, _ := s.me(b); status != 401 {
		t.Errorf("an hour idle: %d", status)
	}
	c := newBrowser("192.0.2.71")
	if got := s.signIn(c, a, p); got.status != 204 {
		t.Fatal(got.status)
	}
	for elapsed := time.Duration(0); elapsed < access.SessionLife-50*time.Minute; elapsed += 50 * time.Minute {
		w.clk.Advance(50 * time.Minute)
		if status, _ := s.me(c); status != 200 {
			t.Fatalf("a session used every 50 minutes, at %s: %d", elapsed+50*time.Minute, status)
		}
	}
	w.clk.Advance(50 * time.Minute)
	if status, _ := s.me(c); status != 401 {
		t.Errorf("a session past twelve hours: %d", status)
	}
}

// Signing in rotates the session: one the browser held before ends.
func TestSigningInEndsTheSessionTheBrowserHeld(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	b := newBrowser("192.0.2.75")
	p := s.setup(b, a)
	before := b.cookies[access.SessionCookie]
	if got := s.signIn(b, a, p); got.status != 204 {
		t.Fatal(got.status)
	}
	if b.cookies[access.SessionCookie] == before {
		t.Fatal("the cookie did not change")
	}
	held := newBrowser("192.0.2.76")
	held.cookies[access.SessionCookie] = before
	if status, _ := s.me(held); status != 401 {
		t.Errorf("the session held before the sign-in: %d", status)
	}
}

// A request that changes something with the session cookie must come from the installation's pages: the Origin is the
// installation's, the CSRF header is sent, and the browser does not say it came from another site.
func TestAChangeWithTheCookieNeedsTheOriginAndTheCSRFHeader(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	b := newBrowser("192.0.2.80")
	s.setup(b, webauthntest.New(origin, "launchway.test"))
	for name, headers := range map[string][]string{
		"no Origin":          {"Origin", ""},
		"another Origin":     {"Origin", "https://evil.test"},
		"a null Origin":      {"Origin", "null"},
		"no CSRF header":     {access.CSRFHeader, ""},
		"a cross-site fetch": {"Sec-Fetch-Site", "cross-site"},
	} {
		if got := s.do(b, "POST", "/v1/access/sign-out", map[string]any{}, headers...); got.status != 401 {
			t.Errorf("%s: %d", name, got.status)
		}
	}
	if status, _ := s.me(b); status != 200 {
		t.Fatalf("a refused sign-out ended the session: %d", status)
	}
	if got := s.do(b, "POST", "/v1/access/sign-out", map[string]any{}, "Sec-Fetch-Site", "same-origin"); got.status != 204 {
		t.Errorf("from the installation's page: %d %s", got.status, got.body)
	}
}

// The sessions an operator lists are theirs, without secrets; revoking one ends it, and one of another operator, or one that
// does not exist, is not found.
func TestAnOperatorListsAndRevokesTheirSessions(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	b := newBrowser("192.0.2.85")
	p := s.setup(b, a)
	c := newBrowser("192.0.2.86")
	s.signIn(c, a, p)
	got := s.do(b, "GET", "/v1/access/sessions", nil)
	var list access.SessionList
	if err := json.Unmarshal(got.body, &list); err != nil || len(list.Sessions) != 2 {
		t.Fatalf("%d %s", got.status, got.body)
	}
	if contains(b.cookies[access.SessionCookie], string(got.body)) || contains(c.cookies[access.SessionCookie], string(got.body)) {
		t.Error("the list holds a cookie")
	}
	_, mine := s.me(c)
	if got = s.do(b, "DELETE", "/v1/access/sessions/"+uuid.NewString(), nil); got.status != 404 {
		t.Errorf("no such session: %d", got.status)
	}
	if got = s.do(b, "DELETE", "/v1/access/sessions/"+mine.Session.String(), nil); got.status != 204 {
		t.Fatalf("revoke: %d %s", got.status, got.body)
	}
	if status, _ := s.me(c); status != 401 {
		t.Errorf("a revoked session: %d", status)
	}
	if status, _ := s.me(b); status != 200 {
		t.Errorf("the session that revoked: %d", status)
	}
	if w.kinds()[access.KindSessionRevoked] != 1 {
		t.Error("the revoke is not in the trail")
	}
}

// stepUp proves who the browser's operator is again with the passkey, and checks the step-up rotated the session.
func (s *server) stepUp(b *browser, a *webauthntest.Authenticator, p *webauthntest.Passkey) {
	s.t.Helper()
	old := b.cookies[access.SessionCookie]
	start := s.do(b, "POST", "/v1/access/step-up/start", map[string]any{})
	var st access.StartedRequest
	if err := json.Unmarshal(start.body, &st); err != nil || start.status != 200 {
		s.t.Fatalf("%d %s", start.status, start.body)
	}
	as, err := a.Assert(st.Options.Challenge, p)
	if err != nil {
		s.t.Fatal(err)
	}
	if got := s.do(b, "POST", "/v1/access/step-up/finish", map[string]any{"ceremony": st.Ceremony, "credential": as}); got.status != 204 {
		s.t.Fatalf("step up: %d %s", got.status, got.body)
	}
	if b.cookies[access.SessionCookie] == old {
		s.t.Fatal("the step-up did not rotate the session")
	}
	stale := newBrowser("192.0.2.91")
	stale.cookies[access.SessionCookie] = old
	if status, _ := s.me(stale); status != 401 {
		s.t.Errorf("the session before the step-up: %d", status)
	}
}

// addPasskey registers another passkey for the browser's operator and returns its id.
func (s *server) addPasskey(b *browser) uuid.UUID {
	s.t.Helper()
	start := s.do(b, "POST", "/v1/access/passkeys/start", map[string]any{})
	var sc access.StartedCreation
	if err := json.Unmarshal(start.body, &sc); err != nil || start.status != 200 {
		s.t.Fatalf("%d %s", start.status, start.body)
	}
	handle, err := decode(sc.Options.User.ID)
	if err != nil {
		s.t.Fatal(err)
	}
	_, reg, err := webauthntest.New(origin, "launchway.test").Register(sc.Options.Challenge, handle)
	if err != nil {
		s.t.Fatal(err)
	}
	added := s.do(b, "POST", "/v1/access/passkeys/finish", map[string]any{"ceremony": sc.Ceremony, "credential": reg})
	var ref access.PasskeyRef
	if err = json.Unmarshal(added.body, &ref); err != nil || added.status != 201 {
		s.t.Fatalf("%d %s", added.status, added.body)
	}
	return ref.ID
}

// Adding or removing a passkey needs a passkey assertion of the last five minutes; a step-up gives one and renews the session
// under a new id. The last passkey is never removed.
func TestPasskeyChangesNeedARecentStepUpWhichRotatesTheSession(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	b := newBrowser("192.0.2.90")
	p := s.setup(b, a)
	w.clk.Advance(6 * time.Minute)
	if got := s.do(b, "POST", "/v1/access/passkeys/start", map[string]any{}); got.status != 401 || got.code(t) != "step_up_required" {
		t.Fatalf("a stale proof: %d %s", got.status, got.body)
	}
	s.stepUp(b, a, p)
	second := s.addPasskey(b)
	if got := s.do(b, "DELETE", "/v1/access/passkeys/"+second.String(), nil); got.status != 204 {
		t.Fatalf("remove the second: %d %s", got.status, got.body)
	}
	list := s.do(b, "GET", "/v1/access/passkeys", nil)
	var keys access.PasskeyList
	if err := json.Unmarshal(list.body, &keys); err != nil || len(keys.Passkeys) != 1 {
		t.Fatalf("%d %s", list.status, list.body)
	}
	if got := s.do(b, "DELETE", "/v1/access/passkeys/"+keys.Passkeys[0].ID.String(), nil); got.status != 409 {
		t.Errorf("the last passkey: %d %s", got.status, got.body)
	}
	w.expectKinds(map[string]int{access.KindSteppedUp: 1, access.KindPasskeyAdded: 2, access.KindPasskeyRemoved: 1})
}

// Two removals of an operator's passkeys run one after the other: with two passkeys and both removed at once, one removal waits
// for the other and then finds the passkey it would remove is the last.
func TestTwoRemovalsAtOnceLeaveAPasskey(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	b := newBrowser("192.0.2.92")
	s.setup(b, a)
	second := s.addPasskey(b)
	_, me := s.me(b)
	list := s.do(b, "GET", "/v1/access/passkeys", nil)
	var keys access.PasskeyList
	if err := json.Unmarshal(list.body, &keys); err != nil || len(keys.Passkeys) != 2 {
		t.Fatalf("%d %s", list.status, list.body)
	}
	commit := s.svc.RemovePasskeyHeld(t.Context(), me.Operator, second)
	t.Cleanup(func() {
		if cerr := commit(); cerr != nil {
			t.Error(cerr)
		}
	})
	first := keys.Passkeys[0].ID
	blocked, answer := w.whileWaiting(func() reply { return s.do(b, "DELETE", "/v1/access/passkeys/"+first.String(), nil) })
	if !blocked {
		t.Errorf("the second removal did not wait for the first: %d", answer().status)
	}
	if err := commit(); err != nil {
		t.Fatal(err)
	}
	if got := answer(); got.status != 409 || got.code(t) != "conflict" {
		t.Errorf("the removal of what became the last passkey: %d %s", got.status, got.body)
	}
}

// A credential registered by two transactions at once is a conflict for the one that commits second, not a failure.
func TestACredentialRegisteredTwiceAtOnceIsAConflict(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	b := newBrowser("192.0.2.93")
	s.setup(b, a)
	_, me := s.me(b)
	start := s.do(b, "POST", "/v1/access/passkeys/start", map[string]any{})
	var sc access.StartedCreation
	if err := json.Unmarshal(start.body, &sc); err != nil || start.status != 200 {
		t.Fatalf("%d %s", start.status, start.body)
	}
	handle, err := decode(sc.Options.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	other := webauthntest.New(origin, "launchway.test")
	p, reg, err := other.Register(sc.Options.Challenge, handle)
	if err != nil {
		t.Fatal(err)
	}
	challenge := []byte("the challenge of the other registration")
	held := other.Reregister(base64.RawURLEncoding.EncodeToString(challenge), p)
	commit := s.svc.AddPasskeyHeld(t.Context(), me.Operator, challenge, toJSON(t, held))
	t.Cleanup(func() {
		if cerr := commit(); cerr != nil {
			t.Error(cerr)
		}
	})
	blocked, answer := w.whileWaiting(func() reply {
		return s.do(b, "POST", "/v1/access/passkeys/finish", map[string]any{"ceremony": sc.Ceremony, "credential": reg})
	})
	if !blocked {
		t.Fatalf("the second registration did not wait for the first: %d", answer().status)
	}
	if err = commit(); err != nil {
		t.Fatal(err)
	}
	if got := answer(); got.status != 409 || got.code(t) != "conflict" {
		t.Errorf("the second registration of one credential: %d %s", got.status, got.body)
	}
}

// A recovery code is used once: two setups started with it before either finished cannot both register a passkey.
func TestARecoveryCodeRegistersOnePasskeyHoweverManySetupsItStarts(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	b := newBrowser("192.0.2.94")
	s.setup(b, webauthntest.New(origin, "launchway.test"))
	_, me := s.me(b)
	code, err := s.svc.IssueRecoveryCode(t.Context(), me.Operator, "lost")
	if err != nil {
		t.Fatal(err)
	}
	one, two := newBrowser("192.0.2.95"), newBrowser("192.0.2.96")
	var regs []webauthntest.Registration
	for _, br := range []*browser{one, two} {
		challenge, handle := creation(t, s.do(br, "POST", "/v1/access/setup/start", map[string]string{"code": code}))
		_, reg, rerr := webauthntest.New(origin, "launchway.test").Register(challenge, handle)
		if rerr != nil {
			t.Fatal(rerr)
		}
		regs = append(regs, reg)
	}
	if got := s.do(one, "POST", "/v1/access/setup/finish", map[string]any{"credential": regs[0]}); got.status != 204 {
		t.Fatalf("the first setup: %d %s", got.status, got.body)
	}
	if got := s.do(two, "POST", "/v1/access/setup/finish", map[string]any{"credential": regs[1]}); got.status != 401 {
		t.Errorf("the second setup with a used code: %d %s", got.status, got.body)
	}
}

// A recovery ends a sign-in that was in flight with the lost passkey: the recovery waits for it, and its session ends with the
// others, so a thief who signed in at the same moment is not left a session.
func TestARecoveryEndsASignInInFlightWithTheLostPasskey(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	owner := newBrowser("192.0.2.60")
	lost := s.setup(owner, a)
	_, me := s.me(owner)
	code, err := s.svc.IssueRecoveryCode(t.Context(), me.Operator, "the passkey was stolen")
	if err != nil {
		t.Fatal(err)
	}
	fresh := newBrowser("192.0.2.61")
	challenge, handle := creation(t, s.do(fresh, "POST", "/v1/access/setup/start", map[string]string{"code": code}))
	_, reg, err := webauthntest.New(origin, "launchway.test").Register(challenge, handle)
	if err != nil {
		t.Fatal(err)
	}
	// The thief's sign-in with the lost passkey has used the passkey and started a session, and has not committed.
	signInChallenge := []byte("the challenge of the thief's sign-in")
	as, err := a.Assert(base64.RawURLEncoding.EncodeToString(signInChallenge), lost)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(as)
	if err != nil {
		t.Fatal(err)
	}
	var assertion access.AssertionJSON
	if err = json.Unmarshal(raw, &assertion); err != nil {
		t.Fatal(err)
	}
	commit, token := s.svc.SignInHeld(t.Context(), signInChallenge, assertion)
	t.Cleanup(func() {
		if cerr := commit(); cerr != nil {
			t.Error(cerr)
		}
	})
	blocked, answer := w.whileWaiting(func() reply {
		return s.do(fresh, "POST", "/v1/access/setup/finish", map[string]any{"credential": reg})
	})
	if !blocked {
		t.Errorf("the recovery did not wait for the sign-in in flight: %d", answer().status)
	}
	if err = commit(); err != nil {
		t.Fatal(err)
	}
	if got := answer(); got.status != 204 {
		t.Fatalf("the recovery: %d %s", got.status, got.body)
	}
	thief := newBrowser("192.0.2.62")
	thief.cookies[access.SessionCookie] = token()
	if status, _ := s.me(thief); status != 401 {
		t.Errorf("the session of the sign-in that was in flight, after the recovery: %d", status)
	}
}

// A sign-in whose user handle is not the operator's is refused, though the passkey and its signature are good.
func TestASignInNeedsTheOperatorsUserHandle(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	p := s.setup(newBrowser("192.0.2.97"), a)
	handle := p.UserHandle
	p.UserHandle = bytes.Repeat([]byte{7}, len(handle))
	if got := s.signIn(newBrowser("192.0.2.98"), a, p); got.status != 401 {
		t.Errorf("another user handle: %d", got.status)
	}
	p.UserHandle = handle
	if got := s.signIn(newBrowser("192.0.2.99"), a, p); got.status != 204 {
		t.Errorf("the operator's user handle: %d %s", got.status, got.body)
	}
}

// A step-up is bound to the operator whose session asks for it: an assertion of a passkey that is not that operator's is refused.
func TestAStepUpTakesOnlyThatOperatorsPasskey(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	b := newBrowser("192.0.2.89")
	p := s.setup(b, a)
	_, me := s.me(b)
	challenge := []byte("a challenge of a step-up ceremony")
	assertion := func() access.AssertionJSON {
		as, err := a.Assert(base64.RawURLEncoding.EncodeToString(challenge), p)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(as)
		if err != nil {
			t.Fatal(err)
		}
		var out access.AssertionJSON
		if err = json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if err := s.svc.AssertFor(t.Context(), challenge, assertion(), uuid.New()); !errors.Is(err, access.ErrRefused) {
		t.Errorf("a passkey of another operator: %v", err)
	}
	if err := s.svc.AssertFor(t.Context(), challenge, assertion(), me.Operator); err != nil {
		t.Errorf("the operator's own passkey: %v", err)
	}
}

// toJSON is a registration as the identity part reads it from a request.
func toJSON(t *testing.T, reg webauthntest.Registration) access.RegistrationJSON {
	t.Helper()
	raw, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	var out access.RegistrationJSON
	if err = json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func decode(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }

// Refused steps of ceremonies are recorded one by one up to twenty a minute; the rest are counted, and the count is one entry.
func TestRefusedSignInsAreRecordedWithinABound(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	for i := range 25 {
		b := newBrowser("192.0.2." + string(rune('0'+i%10)) + "0")
		if got := s.do(b, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": map[string]any{"id": "AA", "rawId": "AA", "type": "public-key", "response": map[string]string{"clientDataJSON": "AA", "authenticatorData": "AA", "signature": "AA", "userHandle": "AA"}}}); got.status != 401 && got.status != 429 {
			t.Fatalf("%d %s", got.status, got.body)
		}
	}
	w.clk.Advance(time.Minute)
	s.svc.FlushRefusals(t.Context())
	kinds := w.kinds()
	if kinds[access.KindSignInRefused] != 20 || kinds[access.KindRefusalsCounted] != 1 {
		t.Errorf("refusals recorded: %v", kinds)
	}
	for _, e := range w.trail() {
		if e.Kind == access.KindRefusalsCounted && !strings.Contains(string(e.Facts), `"count":5`) {
			t.Errorf("the count: %s", e.Facts)
		}
	}
}

// A request is refused when it carries the cookie twice, or one that is no token.
func TestTheCookieIsReadOnceAndStrictly(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	b := newBrowser("192.0.2.95")
	s.setup(b, webauthntest.New(origin, "launchway.test"))
	r, err := http.NewRequestWithContext(t.Context(), "GET", "/v1/access/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.AddCookie(cookie(access.SessionCookie, b.cookies[access.SessionCookie]))
	r.AddCookie(cookie(access.SessionCookie, b.cookies[access.SessionCookie]))
	if _, err = s.svc.Authenticate(t.Context(), r); err == nil {
		t.Error("a cookie sent twice was accepted")
	}
	tampered := []byte(b.cookies[access.SessionCookie])
	tampered[len(tampered)-2] ^= 1
	bad := newBrowser("192.0.2.96")
	bad.cookies[access.SessionCookie] = string(tampered)
	if status, _ := s.me(bad); status != 401 {
		t.Errorf("a changed secret: %d", status)
	}
}

// The Authorizer lets in an operator signed in with a session, on the routes outside any Organization, and nobody else.
func TestTheAuthorizerAllowsOnlyAnOperatorsSessionOutsideOrganizations(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	op := api.Principal{ID: uuid.New(), Kind: entry.ActorOperator, Via: entry.ViaSession, TokenRef: uuid.New()}
	if err := s.svc.Authorize(t.Context(), api.AuthzRequest{Principal: op}); err != nil {
		t.Errorf("an operator's session: %v", err)
	}
	person, token, unbound := op, op, op
	person.Kind = entry.ActorPerson
	token.Via = entry.ViaToken
	unbound.TokenRef = uuid.Nil
	for name, p := range map[string]api.Principal{"a person": person, "a token": token, "no session": unbound} {
		if err := s.svc.Authorize(t.Context(), api.AuthzRequest{Principal: p}); !errors.Is(err, api.ErrDenied) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
