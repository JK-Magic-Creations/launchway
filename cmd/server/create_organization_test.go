package main

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// applicationParts are the parts of a host command built on the application's login, which reaches the database where the owner
// login's pool would have been refused first: the test of what the database itself refuses to a server that could be made to run
// the command's code.
func applicationParts(t *testing.T, s setup) hostParts {
	t.Helper()
	pool, err := data.Open(t.Context(), data.Config{URL: s.url, Name: "host-command-on-the-application-login"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	a := serveArgs{cell: "main", keyringFile: s.keyring, keyRef: keyRef, origin: publicOrigin}
	h, err := hostPartsOn(t.Context(), pool, a, wiring{}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// createOrganizationOf runs create-organization as the host would, on the owner login.
func createOrganizationOf(t *testing.T, s setup, extra ...string) (int, string, string) {
	t.Helper()
	return hostCommandAs(t, "create-organization", ownerArgs(t, s, testlib.OwnerURL(t, s.url), testlib.OwnerLogin), extra...)
}

// On a fresh installation, with no browser at all and no operator, the host makes an Organization and its Owner and gets the Owner's
// token in one command; the token, as a bearer credential on the real server, reads what the Owner reads; owner-token afterwards is refused
// without break-glass while that token lives (the Owner has a way in), and with it makes another; a second create of the slug is
// refused, and so are a reserved slug and a missing name.
func TestTheHostMakesTheFirstOrganizationAndItsOwnerWithNoBrowser(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	code, out, errOut := createOrganizationOf(t, s, "-slug", "acme", "-name", "Acme", "-reason", "first run")
	token := strings.TrimSuffix(out, "\n")
	if code != 0 || strings.Contains(token, "\n") || !strings.HasPrefix(token, "lwp_") || len(token) != 98 || strings.Contains(errOut, token) {
		t.Fatalf("create-organization: exit %d, printed %d bytes, error output %q", code, len(out), errOut)
	}
	if status, body, _ := r.call("GET", "/v1/organizations/acme/members", token, ""); status != 200 || !strings.Contains(body, `"owner"`) {
		t.Errorf("the members with the Owner's token: %d %s", status, body)
	}
	if status, body, _ := r.call("GET", "/v1/organizations/acme/station-pools", token, ""); status != 200 {
		t.Errorf("the pools of Stations with the Owner's token: %d %s", status, body)
	}
	if status, _, _ := r.call("GET", "/v1/organizations/acme/members", "", ""); status != 401 {
		t.Errorf("the members with no credential: %d", status)
	}
	if code, out, _ = ownerTokenOf(t, s, "-organization", "acme", "-reason", "again"); code == 0 || out != "" {
		t.Errorf("owner-token while the Owner's token lives, no word: exit %d, printed %q", code, out)
	}
	if code, out, _ = ownerTokenOf(t, s, "-organization", "acme", "-reason", "again", "-break-glass"); code != 0 || !strings.HasPrefix(out, "lwp_") {
		t.Errorf("owner-token with the word: exit %d", code)
	}
	wantCreateOrganizationRefusals(t, s)
	r.stop()
	<-r.done
}

// wantCreateOrganizationRefusals sees the command refuse what it must, and print nothing.
func wantCreateOrganizationRefusals(t *testing.T, s setup) {
	t.Helper()
	for name, extra := range map[string][]string{
		"the slug again":    {"-slug", "acme", "-name", "Acme", "-reason", "again"},
		"a reserved slug":   {"-slug", "admin", "-name", "Admin", "-reason", "reserved"},
		"no name":           {"-slug", "beta", "-reason", "no name"},
		"no reason":         {"-slug", "beta", "-name", "Beta"},
		"a bad slug":        {"-slug", "Not A Slug", "-name", "Beta", "-reason", "bad"},
		"a reason too long": {"-slug", "beta", "-name", "Beta", "-reason", strings.Repeat("x", 201)},
	} {
		if code, out, _ := createOrganizationOf(t, s, extra...); code == 0 || out != "" {
			t.Errorf("%s: exit %d, printed %q", name, code, out)
		}
	}
}

// -no-token makes the Organization and its Owner and prints nothing a person could use: the Owner has no way in until owner-token, which
// then needs no word.
func TestTheHostMakesAnOrganizationWithNoTokenAndAskForTheTokenAfterwards(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	if code, out, errOut := createOrganizationOf(t, s, "-slug", "acme", "-name", "Acme", "-reason", "first run", "-no-token"); code != 0 || out != "" {
		t.Fatalf("create-organization -no-token: exit %d, printed %q, %q", code, out, errOut)
	}
	if code, out, errOut := ownerTokenOf(t, s, "-organization", "acme", "-reason", "the token after"); code != 0 || !strings.HasPrefix(out, "lwp_") {
		t.Fatalf("owner-token for the Owner the host made: exit %d, printed %d bytes, %q", code, len(out), errOut)
	}
	r.stop()
	<-r.done
}

// The command runs only as the owner login, and the database refuses a member or a token made by the host from any other: the
// application login, the read login and the erase login are each refused, as is the application's address named as the owner. Nothing
// is printed and no Organization is made.
func TestTheHostsOrganizationCarriesHostProvenanceSoOnlyTheOwnerLoginMakesIt(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	for name, c := range map[string]struct{ url, login string }{
		"the application login":                        {s.url, testlib.AppLogin},
		"the read login":                               {testlib.ReadURL(t, s.url), testlib.ReadLogin},
		"the erase login":                              {testlib.EraseURL(t, s.url), testlib.EraseLogin},
		"the application's address named as the owner": {s.url, testlib.OwnerLogin},
	} {
		code, out, errOut := hostCommandAs(t, "create-organization", ownerArgs(t, s, c.url, c.login), "-slug", "acme", "-name", "Acme", "-reason", "from the server")
		if code == 0 || out != "" {
			t.Errorf("%s: exit %d, printed %q, complained %q", name, code, out, errOut)
		}
	}
	if code, out, errOut := createOrganizationOf(t, s, "-slug", "acme", "-name", "Acme", "-reason", "the owner login after the refusals"); code != 0 || out == "" {
		t.Errorf("the owner login after the refusals: exit %d, %q", code, errOut)
	}
	r.stop()
	<-r.done
}

// The command that made the Organization and stopped before its Owner (here: the application's login, which the database refuses the
// Owner, made the Organization and no more) is run again with the same slug, as the owner login: it goes on from where it stopped
// and makes the Owner and the token, so a crash leaves no slug stuck. Once the Owner exists a third run is refused. The application's
// login, which reaches the database here, is refused there for the Owner and for the token alike.
func TestAHostCreationThatStoppedBeforeItsOwnerGoesOnWhenRunAgain(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	app := applicationParts(t, s)
	text, err := makeHostOrganization(t.Context(), app, "acme", "Acme", "from the server", 24*time.Hour, false)
	if text != "" || err == nil || !tenancy.IsViolation(err) {
		t.Fatalf("the application login made %d characters of a token: %v", len(text), err)
	}
	code, out, errOut := createOrganizationOf(t, s, "-slug", "acme", "-name", "Acme", "-reason", "run again")
	token := strings.TrimSuffix(out, "\n")
	if code != 0 || !strings.HasPrefix(token, "lwp_") {
		t.Fatalf("the command run again: exit %d, %q", code, errOut)
	}
	if status, body, _ := r.call("GET", "/v1/organizations/acme/members", token, ""); status != 200 || !strings.Contains(body, `"owner"`) {
		t.Errorf("the members with the Owner's token: %d %s", status, body)
	}
	if code, out, _ = createOrganizationOf(t, s, "-slug", "acme", "-name", "Acme", "-reason", "a third time"); code == 0 || out != "" {
		t.Errorf("a run after the Owner was made: exit %d, printed %q", code, out)
	}
	o, err := app.cell.GetBySlug(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if text, err = app.ids.IssueOwnerToken(t.Context(), o.ID(), "from the server", 0, true); text != "" || !tenancy.IsViolation(err) {
		t.Errorf("the application login made a token of the host: %v", err)
	}
	if _, err = app.ids.CreateHostOwner(t.Context(), o.ID(), "again"); !errors.Is(err, access.ErrHasMembers) {
		t.Errorf("a second Owner for the Organization: %v", err)
	}
	r.stop()
	<-r.done
}
