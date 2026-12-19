package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
)

// anOrganizationWithItsOwner makes the Organization acme and has its Owner accept the invitation, as a browser would.
func anOrganizationWithItsOwner(t *testing.T, r *running, operator map[string]string) {
	t.Helper()
	status, body := r.browse(operator, "POST", "/v1/operator/organizations", map[string]string{"slug": "acme", "name": "Acme", "key": "create-acme-1"})
	var created struct {
		Invitation struct {
			Link string `json:"link"`
		} `json:"invitation"`
	}
	if err := json.Unmarshal(body, &created); status != 201 || err != nil {
		t.Fatalf("create: %d %s", status, body)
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
}

// ownerArgs is the command line of owner-token as the host runs it: the files of the server's (its keyring and origin) and a file
// that holds the address as the login given, which the host keeps only for the owner login.
func ownerArgs(t *testing.T, s setup, url, login string) []string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "owner-url")
	if err := os.WriteFile(file, []byte(url+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-owner-database-url-file", file, "-owner-login", login}
	for i := 0; i+1 < len(s.args); i += 2 {
		switch s.args[i] {
		case "-cell", "-keyring-file", "-key-ref", "-public-origin":
			args = append(args, s.args[i], s.args[i+1])
		}
	}
	return args
}

// ownerTokenOf runs owner-token as the host would, on the owner login, and returns the exit code, what it printed and what it
// complained of.
func ownerTokenOf(t *testing.T, s setup, extra ...string) (int, string, string) {
	t.Helper()
	return ownerTokenAs(t, ownerArgs(t, s, testlib.OwnerURL(t, s.url), testlib.OwnerLogin), extra...)
}

func ownerTokenAs(t *testing.T, base []string, extra ...string) (int, string, string) {
	t.Helper()
	return hostCommandAs(t, "owner-token", base, extra...)
}

// hostCommandAs runs a host command with the flags of base and extra and returns the exit code, what it printed and what it complained of.
func hostCommandAs(t *testing.T, command string, base []string, extra ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(t.Context(), t.Context(), append(append([]string{command}, base...), extra...), &out, &errOut, wiring{})
	return code, out.String(), errOut.String()
}

// With no browser, the host's owner-token makes the one token of the Owner's grant the Organization has: it is printed once as one
// line and opens a route of the Organization as its Owner. The Owner who accepted the invitation has a passkey, so the command is
// refused without -break-glass, and again while the token it made lives; a command that leaves out what it needs, or asks a life
// outside its bounds, prints nothing.
func TestTheHostsOwnerTokenOpensTheOrganizationAndIsMadeOnlyOnce(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	operator := map[string]string{}
	r.registerWith(operator, hostCodeOf(t, s))
	anOrganizationWithItsOwner(t, r, operator)
	wantBadOwnerTokenCallsRefused(t, s)
	code, out, errOut := ownerTokenOf(t, s, "-break-glass", "-organization", "acme", "-reason", "first run of automation")
	text := strings.TrimSuffix(out, "\n")
	if code != 0 || strings.Contains(text, "\n") || !strings.HasPrefix(text, "lwp_") || len(text) != 98 || strings.Contains(errOut, text) {
		t.Fatalf("an owner token: exit %d, printed %d bytes, error output %q", code, len(out), errOut)
	}
	wantHostTokenInTheTrail(t, s, text)
	if status, body, _ := r.call("GET", "/v1/organizations/acme/members", "", ""); status != 401 {
		t.Errorf("the members with no credential: %d %s", status, body)
	}
	if status, body, _ := r.call("GET", "/v1/organizations/acme/members", text, ""); status != 200 {
		t.Errorf("the members with the owner token: %d %s", status, body)
	}
	if code, out, _ = ownerTokenOf(t, s, "-organization", "acme", "-reason", "again"); code == 0 || out != "" {
		t.Errorf("a second owner token while the first lives, no word: exit %d, printed %q", code, out)
	}
	r.stop()
	<-r.done
}

// wantBadOwnerTokenCallsRefused wants every call that leaves out what it needs, or asks outside the bounds, to print nothing.
func wantBadOwnerTokenCallsRefused(t *testing.T, s setup) {
	t.Helper()
	for name, extra := range map[string][]string{
		"no organization":    {"-reason", "first run"},
		"no reason":          {"-organization", "acme"},
		"no such slug":       {"-organization", "nowhere", "-reason", "first run", "-break-glass"},
		"a life too short":   {"-organization", "acme", "-reason", "first run", "-life", "1h", "-break-glass"},
		"a life too long":    {"-organization", "acme", "-reason", "first run", "-life", "200h", "-break-glass"},
		"a break-glass week": {"-organization", "acme", "-reason", "first run", "-life", "168h", "-break-glass"},
		"a reason too long":  {"-organization", "acme", "-reason", strings.Repeat("x", 201), "-break-glass"},
		"no word, a passkey": {"-organization", "acme", "-reason", "first run"},
	} {
		if code, out, _ := ownerTokenOf(t, s, extra...); code == 0 || out != "" {
			t.Errorf("%s: exit %d, printed %q", name, code, out)
		}
	}
}

// The command runs only as the owner login, the one login the server never holds: the address of the application login, of the read
// login and of the erase login are all refused, each named as itself (it owns no schema of the kernel) and the application's named as
// the owner (it is not the owner), and nothing is printed or made.
func TestTheHostsOwnerTokenCarriesHostProvenanceSoOnlyTheOwnerLoginMakesIt(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	operator := map[string]string{}
	r.registerWith(operator, hostCodeOf(t, s))
	anOrganizationWithItsOwner(t, r, operator)
	for name, c := range map[string]struct{ url, login, complaint string }{
		"the application login":                        {s.url, testlib.AppLogin, "owns the kernel's schema"},
		"the read login":                               {testlib.ReadURL(t, s.url), testlib.ReadLogin, "owns the kernel's schema"},
		"the erase login":                              {testlib.EraseURL(t, s.url), testlib.EraseLogin, "owns the kernel's schema"},
		"the application's address named as the owner": {s.url, testlib.OwnerLogin, "only as the owner login"},
	} {
		code, out, errOut := ownerTokenAs(t, ownerArgs(t, s, c.url, c.login), "-organization", "acme", "-reason", "from the server", "-break-glass")
		if code == 0 || out != "" || !strings.Contains(errOut, c.complaint) {
			t.Errorf("%s: exit %d, printed %q, complained %q", name, code, out, errOut)
		}
	}
	if code, out, _ := ownerTokenOf(t, s, "-organization", "acme", "-reason", "from the host", "-break-glass"); code != 0 || out == "" {
		t.Errorf("the owner login after the refusals: exit %d", code)
	}
	r.stop()
	<-r.done
}

// wantHostTokenInTheTrail wants the installation's trail to hold one entry of the host's token that names the break-glass purpose and the
// reason, and never the token. The trail is read as the installation's directory reads it, on the application login.
func wantHostTokenInTheTrail(t *testing.T, s setup, token string) {
	t.Helper()
	pool, err := data.Open(t.Context(), data.Config{URL: s.url, Name: "owner-token-trail"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ring, err := crypt.LoadKeyring(s.keyring)
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC))
	keys, err := crypt.New(crypt.Config{Provider: ring, Store: keystore.New(), Refs: crypt.FixedRef(keyRef), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	cell, err := admin.New(admin.Config{Name: "main", Pool: pool, Clock: clk, Participants: participants(keys, &lateBlob{})})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := directory.New(cell).Trail(t.Context(), uuid.Nil, 500)
	if err != nil {
		t.Fatal(err)
	}
	var mine []directory.TrailEntry
	for _, e := range entries {
		if e.Kind == access.KindHostTokenIssued {
			mine = append(mine, e)
		}
	}
	if len(mine) != 1 {
		t.Fatalf("%d entries of the host's token in the installation's trail", len(mine))
	}
	facts := mine[0].Facts
	for _, want := range []string{access.PurposeOwnerBreakGlass, "first run of automation"} {
		if !strings.Contains(string(facts), want) {
			t.Errorf("the entry does not name %q: %s", want, facts)
		}
	}
	if strings.Contains(string(facts), token) {
		t.Error("the trail holds the token")
	}
}

// Two owner-token commands at once, for an Organization whose Owner has no way in, make one token between them and refuse the other
// (the Owner is locked, then the tokens are counted): never two tokens, whatever the order the two reach the database in. Several
// Organizations are tried at once, so the order varies.
func TestTwoOwnerTokenCommandsAtOnceMakeOneTokenAndRefuseTheOther(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	const organizations = 6
	for i := range organizations {
		slug := fmt.Sprintf("race-%d", i)
		if code, _, errOut := createOrganizationOf(t, s, "-slug", slug, "-name", slug, "-reason", "race", "-no-token"); code != 0 {
			t.Fatalf("%s: %s", slug, errOut)
		}
	}
	var wg sync.WaitGroup
	made := make([]atomic.Int32, organizations)
	refused := make([]atomic.Int32, organizations)
	for i := range organizations {
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				code, out, _ := ownerTokenOf(t, s, "-organization", fmt.Sprintf("race-%d", i), "-reason", "at once")
				switch {
				case code == 0 && strings.HasPrefix(out, "lwp_"):
					made[i].Add(1)
				case code != 0 && out == "":
					refused[i].Add(1)
				}
			}()
		}
	}
	wg.Wait()
	for i := range organizations {
		if made[i].Load() != 1 || refused[i].Load() != 1 {
			t.Errorf("race-%d: %d tokens made and %d commands refused, want one and one", i, made[i].Load(), refused[i].Load())
		}
	}
	r.stop()
	<-r.done
}
