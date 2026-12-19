package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// The callers of the tests of role enrollment: an Owner and a maintainer of the Organization acme, an operator, and a caller who
// holds nothing. Each carries a passkey assertion made at the moment the test clock starts, so the step-up of a route is not what these tests are about.
const (
	roleOwner      = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a71"
	roleMaintainer = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a72"
	roleOperator   = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a73"
	roleOutsider   = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a74"
)

// roleCallers authenticates a bearer that names one of the callers above, as the operator it is or as a person.
type roleCallers struct{}

func (roleCallers) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	text, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	id, err := uuid.Parse(text)
	if !ok || err != nil {
		return api.Principal{}, api.ErrUnauthenticated
	}
	kind := entry.ActorPerson
	if text == roleOperator {
		kind = entry.ActorOperator
	}
	return api.Principal{ID: id, Kind: kind, Via: entry.ViaToken, AuthTime: time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC)}, nil
}

const roleServers = "/v1/organizations/acme/role-servers"

func startRoleCallers(t *testing.T) (gitRoles, *[]string) {
	t.Helper()
	asked := new([]string)
	r := start(t, wiring{authenticator: roleCallers{}, authorizer: holds{asked: asked, byCaller: map[string][]string{
		roleOwner:      {"roles.read", "roles.manage"},
		roleMaintainer: {"roles.read"},
		roleOperator:   {"roles.operate"},
	}}})
	return gitRoles{running: r, asked: asked}, asked
}

// A maintainer reads the role servers of the Organization and changes none: registering, issuing a code and confirming are the
// Owner's (roles.manage), and a refused caller is told what a caller of an Organization that does not exist is told. An operator's
// permission is not an Organization's, and an Owner's is not an operator's.
func TestAMaintainerCannotIssueAJoinCode(t *testing.T) {
	g, asked := startRoleCallers(t)
	status, body, _ := g.call("POST", roleServers, roleOwner, `{"role":"devices","name":"east"}`)
	if status != 201 {
		t.Fatalf("an Owner registers a server: %d %s", status, body)
	}
	id := body[strings.Index(body, `"id":"`)+6:][:36]
	for who, want := range map[string]int{roleOwner: 200, roleMaintainer: 200, roleOutsider: 404, roleOperator: 404} {
		if got, text, _ := g.call("GET", roleServers, who, ""); got != want {
			t.Errorf("the list of servers for %s: %d %s, want %d", who, got, text, want)
		}
	}
	for _, who := range []string{roleMaintainer, roleOutsider, roleOperator} {
		if got, text, _ := g.call("POST", roleServers+"/"+id+"/join-codes", who, `{"uses":1}`); got != 404 {
			t.Errorf("a code issued by %s: %d %s", who, got, text)
		}
		if got, text, _ := g.call("POST", roleServers, who, `{"role":"devices","name":"west"}`); got != 404 {
			t.Errorf("a server registered by %s: %d %s", who, got, text)
		}
		if got, text, _ := g.call("POST", roleServers+"/"+id+"/revoke", who, `{}`); got != 404 {
			t.Errorf("a server revoked by %s: %d %s", who, got, text)
		}
		if got, text, _ := g.call("POST", roleServers+"/"+id+"/reject-pending", who, `{}`); got != 404 {
			t.Errorf("pending replicas refused by %s: %d %s", who, got, text)
		}
	}
	if got, text, _ := g.call("POST", roleServers+"/"+id+"/join-codes", roleOwner, `{"uses":1}`); got != 201 {
		t.Errorf("a code issued by the Owner: %d %s", got, text)
	}
	// The installation's routes ask for the operator's permission: the Owner is refused, the operator is let in.
	for who, want := range map[string]int{roleOwner: 403, roleMaintainer: 403, roleOperator: 200} {
		if got, text, _ := g.call("GET", "/v1/installation/role-servers", who, ""); got != want {
			t.Errorf("the installation's list of servers for %s: %d %s, want %d", who, got, text, want)
		}
	}
	for _, want := range []string{"createRoleServer roles.manage", "listRoleServers roles.read", "issueRoleJoinCode roles.manage", "revokeRoleServer roles.manage", "rejectPendingRoleReplicas roles.manage", "listInstallationRoleServers roles.operate"} {
		if !slices.Contains(*asked, want) {
			t.Errorf("the authorizer was never asked %q; it was asked %q", want, *asked)
		}
	}
	g.stop()
	<-g.done
}
