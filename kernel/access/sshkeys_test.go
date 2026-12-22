package access_test

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func authorizedLine(t *testing.T, pub any) string {
	t.Helper()
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

func newEd25519Line(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return authorizedLine(t, pub)
}

// A key is accepted when it is a public key of a sound type and refused, with a reason a person can act on, in every other case.
func TestAnSSHKeyIsAcceptedOnlyWhenItIsSound(t *testing.T) {
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	short, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	long, err := rsa.GenerateKey(rand.Reader, access.MinRSABits)
	if err != nil {
		t.Fatal(err)
	}
	good := newEd25519Line(t)
	for name, c := range map[string]struct {
		line string
		want string // part of the reason; empty is accepted
	}{
		"ed25519":            {good, ""},
		"with a comment":     {good + " me@laptop", ""},
		"ecdsa":              {authorizedLine(t, &ec.PublicKey), ""},
		"rsa of 3072 bits":   {authorizedLine(t, &long.PublicKey), ""},
		"rsa of 2048 bits":   {authorizedLine(t, &short.PublicKey), "2048 bits"},
		"dsa":                {"ssh-dss AAAAB3NzaC1kc3MAAACBAP", "DSA"},
		"nothing":            {"  ", "paste a public key"},
		"text":               {"hello", "not a public key"},
		"a private key":      {"-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----", "private key"},
		"two lines":          {good + "\n" + good, "one key at a time"},
		"with options":       {`command="ls" ` + good, "options"},
		"an enormous line":   {good + " " + strings.Repeat("x", 5000), "longer"},
		"a certificate type": {"ssh-ed25519-cert-v01@openssh.com AAAA", "not a public key"},
	} {
		_, _, err := access.ParseSSHKey(c.line)
		var refusal *access.SSHKeyError
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: refused: %v", name, err)
		case c.want != "" && (!errors.As(err, &refusal) || !strings.Contains(refusal.Reason, c.want)):
			t.Errorf("%s: want a refusal that says %q, got %v", name, c.want, err)
		}
	}
}

// keyWorld is two Organizations, each with an Owner, who are two people.
type keyWorld struct {
	t           *testing.T
	w           *world
	s           *server
	scope       tenancy.Scope
	peerScope   tenancy.Scope
	owner, peer *browser
	a, a2       *webauthntest.Authenticator
	p, p2       *webauthntest.Passkey
	line        string
	found       access.SSHKeyOwner
}

func newKeyWorld(t *testing.T) *keyWorld {
	t.Helper()
	k := &keyWorld{t: t, w: newWorld(t), a: webauthntest.New(origin, "launchway.test"), a2: webauthntest.New(origin, "launchway.test"), line: newEd25519Line(t)}
	k.s = k.w.server()
	k.scope, k.owner, k.p = k.s.owner("acme", k.a)
	k.peerScope, k.peer, k.p2 = k.s.owner("beta", k.a2)
	return k
}

// stepUp proves both people's passkeys again.
func (k *keyWorld) stepUp() {
	k.t.Helper()
	k.s.memberStepUp(k.owner, k.a, k.p)
	k.s.memberStepUp(k.peer, k.a2, k.p2)
}

// add registers the key as the first person's, which needs a step-up: the proof of the sign-in is older than the five minutes it takes.
func (k *keyWorld) add() access.SSHKeyJSON {
	k.t.Helper()
	k.w.clk.Advance(10 * time.Minute)
	if r := k.s.do(k.owner, "POST", "/v1/access/member/ssh-keys", map[string]string{"name": "laptop", "public_key": k.line}); r.status == 201 {
		k.t.Fatalf("a key was added with no recent step-up: %s", r.body)
	}
	k.stepUp()
	r := k.s.do(k.owner, "POST", "/v1/access/member/ssh-keys", map[string]string{"name": "laptop", "public_key": k.line})
	var added access.SSHKeyJSON
	if err := json.Unmarshal(r.body, &added); r.status != 201 || err != nil || !strings.HasPrefix(added.Fingerprint, "SHA256:") || added.Type != "ssh-ed25519" || added.Name != "laptop" {
		k.t.Fatalf("add a key: %d %s", r.status, r.body)
	}
	if strings.Contains(string(r.body), strings.Fields(k.line)[1]) {
		k.t.Errorf("the answer carries the key: %s", r.body)
	}
	return added
}

// refuseDuplicates: a key that is registered is refused to everyone, the same person or another, and the other person's list is empty.
func (k *keyWorld) refuseDuplicates() {
	k.t.Helper()
	if r := k.s.do(k.owner, "POST", "/v1/access/member/ssh-keys", map[string]string{"name": "again", "public_key": k.line}); r.status != 409 {
		k.t.Errorf("the same key again: %d %s", r.status, r.body)
	}
	if r := k.s.do(k.peer, "POST", "/v1/access/member/ssh-keys", map[string]string{"name": "mine", "public_key": k.line}); r.status != 409 {
		k.t.Errorf("another person registered a key that is registered: %d %s", r.status, r.body)
	}
	if r := k.s.do(k.peer, "GET", "/v1/access/member/ssh-keys", nil); !strings.Contains(string(r.body), `"keys":[]`) {
		k.t.Errorf("another person's list: %d %s", r.status, r.body)
	}
}

// signIn is what a sign-in over SSH asks: the person by the fingerprint, and who they are in an Organization.
func (k *keyWorld) signIn(added access.SSHKeyJSON) access.SSHKeyOwner {
	k.t.Helper()
	var listed access.SSHKeyList
	if r := k.s.do(k.owner, "GET", "/v1/access/member/ssh-keys", nil); json.Unmarshal(r.body, &listed) != nil || len(listed.Keys) != 1 || listed.Keys[0].Fingerprint != added.Fingerprint {
		k.t.Fatalf("the list: %d %s", r.status, r.body)
	}
	found, err := k.s.svc.SSHKeyOwnerOf(k.t.Context(), added.Fingerprint)
	if err != nil || found.Key != added.ID {
		k.t.Fatalf("the key's owner: %+v %v", found, err)
	}
	if _, err = k.s.svc.SSHKeyOwnerOf(k.t.Context(), "SHA256:"+strings.Repeat("A", 43)); err == nil {
		k.t.Error("an unknown key has an owner")
	}
	org := k.scope.Organization().ID()
	principal, err := k.s.svc.SSHPrincipal(k.t.Context(), found, org)
	if err != nil || principal.IsZero() || principal.Kind != entry.ActorPerson || principal.TokenRef != found.Key || principal.Organization != org.String() {
		k.t.Fatalf("the principal in the Organization: %+v %v", principal, err)
	}
	third := k.s.org("gamma")
	if principal, err = k.s.svc.SSHPrincipal(k.t.Context(), found, third.Organization().ID()); err != nil || !principal.IsZero() {
		k.t.Errorf("a person who is no member of an Organization stands for someone there: %+v %v", principal, err)
	}
	k.found = found
	return found
}

// usedOnceAnHour: the use of a key is noted at most once an hour.
func (k *keyWorld) usedOnceAnHour(found access.SSHKeyOwner) {
	k.t.Helper()
	if err := k.s.svc.UsedSSHKey(k.t.Context(), found); err != nil {
		k.t.Fatal(err)
	}
	first := lastUsed(k.t, k.s, k.owner)
	k.w.clk.Advance(10 * time.Minute)
	if err := k.s.svc.UsedSSHKey(k.t.Context(), found); err != nil || !lastUsed(k.t, k.s, k.owner).Equal(first) {
		k.t.Errorf("a use within the hour moved the time: %v", err)
	}
	for range 3 { // an hour in steps the session's idle time allows, each person asking at each
		k.w.clk.Advance(21 * time.Minute)
		k.s.do(k.owner, "GET", "/v1/access/member/ssh-keys", nil)
		k.s.do(k.peer, "GET", "/v1/access/member/ssh-keys", nil)
	}
	if err := k.s.svc.UsedSSHKey(k.t.Context(), found); err != nil || !lastUsed(k.t, k.s, k.owner).After(first) {
		k.t.Errorf("a use after the hour did not move the time: %v", err)
	}
}

// remove: another person cannot remove the key, its own person can, and it is then unknown and nowhere in the ledger.
// transfer is the question a transfer that runs with the key asks again and again, which it may go on by now.
func (k *keyWorld) transfer() func() error {
	k.t.Helper()
	who, err := k.s.svc.SSHPrincipal(k.t.Context(), k.found, k.scope.Organization().ID())
	if err != nil {
		k.t.Fatal(err)
	}
	ask := func() error {
		return k.s.svc.Authorize(k.t.Context(), api.AuthzRequest{Principal: who, OperationID: "gitTransport", Permission: "member.read", Organization: k.scope.Organization()})
	}
	if err = ask(); err != nil {
		k.t.Errorf("a transfer with the key: %v", err)
	}
	return ask
}

func (k *keyWorld) remove(added access.SSHKeyJSON) {
	k.t.Helper()
	k.stepUp()
	path := "/v1/access/member/ssh-keys/" + added.ID.String()
	if r := k.s.do(k.peer, http.MethodDelete, path, nil); r.status != 404 {
		k.t.Errorf("another person removing the key: %d", r.status)
	}
	running := k.transfer()
	if r := k.s.do(k.owner, http.MethodDelete, path, nil); r.status != 204 {
		k.t.Fatalf("remove the key: %d %s", r.status, r.body)
	}
	if err := running(); !errors.Is(err, api.ErrDenied) {
		k.t.Errorf("a transfer whose key was removed: %v", err)
	}
	k.s.memberStepUp(k.owner, k.a, k.p)
	if r := k.s.do(k.owner, http.MethodDelete, path, nil); r.status != 404 {
		k.t.Errorf("remove it again: %d", r.status)
	}
	if _, err := k.s.svc.SSHKeyOwnerOf(k.t.Context(), added.Fingerprint); err == nil {
		k.t.Error("a removed key still has an owner")
	}
	kinds := k.w.ledgerKinds(k.scope)
	if kinds[access.KindMemberSSHKeyAdded] != 1 || kinds[access.KindMemberSSHKeyGone] != 1 {
		k.t.Errorf("the ledger: %v", kinds)
	}
	// A connection that was signed in with the key is refused at its next command: the key is looked up again every time.
	if p, err := k.s.svc.SSHPrincipal(k.t.Context(), k.found, k.scope.Organization().ID()); !errors.Is(err, access.ErrSSHKeyUnknown) || !p.IsZero() {
		k.t.Errorf("a removed key still stands for someone: %+v %v", p, err)
	}
	// The ledger names the key by its id and its fingerprint, which are no secret, and never by the key itself.
	var facts strings.Builder
	for _, row := range k.w.ledger(k.scope) {
		facts.Write(row.Facts)
	}
	text := facts.String()
	if !strings.Contains(text, added.Fingerprint) || !strings.Contains(text, added.ID.String()) || strings.Contains(text, strings.Fields(k.line)[1]) {
		k.t.Errorf("the ledger does not name the key by its id and fingerprint, or carries the key: %s", text)
	}
}

// A person adds a key after a step-up, sees it by its fingerprint, and the key is found by it for a sign-in over SSH; a key that is
// registered is refused to everyone, a key is removed by its own person only, and the Organization's ledger names the member and the type
// of the key, its id and its fingerprint, never the key.
func TestAMemberAddsListsAndRemovesAnSSHKey(t *testing.T) {
	k := newKeyWorld(t)
	added := k.add()
	k.refuseDuplicates()
	found := k.signIn(added)
	k.usedOnceAnHour(found)
	k.remove(added)
}

func lastUsed(t *testing.T, s *server, b *browser) time.Time {
	t.Helper()
	var listed access.SSHKeyList
	r := s.do(b, "GET", "/v1/access/member/ssh-keys", nil)
	if err := json.Unmarshal(r.body, &listed); err != nil || len(listed.Keys) != 1 || listed.Keys[0].LastUsedAt == nil {
		t.Fatalf("the list: %d %s", r.status, r.body)
	}
	return *listed.Keys[0].LastUsedAt
}
