package access_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// roleAPI is a server of an installation behind the API, an Organization with its Owner signed in, and an operator signed in.
type roleAPI struct {
	t     *testing.T
	w     *world
	s     *server
	scope tenancy.Scope
	org   string
	owner *browser
	oa    *webauthntest.Authenticator
	op    *browser
	opA   *webauthntest.Authenticator
	opKey *webauthntest.Passkey
	ownP  *webauthntest.Passkey
}

func newRoleAPI(t *testing.T) *roleAPI {
	t.Helper()
	w := newWorld(t)
	s := w.server()
	f := &roleAPI{t: t, w: w, s: s, org: "acme", oa: webauthntest.New(origin, "launchway.test"), opA: webauthntest.New(origin, "launchway.test")}
	f.scope, f.owner, f.ownP = s.owner(f.org, f.oa)
	f.op = newBrowser("192.0.2.30")
	f.opKey = s.setup(f.op, f.opA)
	return f
}

func (f *roleAPI) orgPath(rest string) string { return "/v1/organizations/" + f.org + rest }

// get decodes an answer of the status wanted into out.
func (f *roleAPI) decode(r reply, status int, out any) {
	f.t.Helper()
	if r.status != status {
		f.t.Fatalf("the answer is %d %s, want %d", r.status, r.body, status)
	}
	if out != nil {
		if err := json.Unmarshal(r.body, out); err != nil {
			f.t.Fatalf("%s: %v", r.body, err)
		}
	}
}

// server registers a server through the routes, inside the Organization or under the installation.
func (f *roleAPI) server(org bool, name string) access.RoleServerView {
	f.t.Helper()
	var out access.RoleServerView
	if org {
		f.decode(f.s.do(f.owner, "POST", f.orgPath("/role-servers"), map[string]string{"role": "devices", "name": name}), 201, &out)
	} else {
		f.decode(f.s.do(f.op, "POST", "/v1/installation/role-servers", map[string]string{"role": "devices", "name": name}), 201, &out)
	}
	return out
}

func (f *roleAPI) issue(org bool, server uuid.UUID, uses int, headers ...string) (reply, access.RoleJoinCodeAnswer) {
	f.t.Helper()
	path, who := "/v1/installation/role-servers/"+server.String()+"/join-codes", f.op
	if org {
		path, who = f.orgPath("/role-servers/"+server.String()+"/join-codes"), f.owner
	}
	r := f.s.do(who, "POST", path, map[string]any{"uses": uses}, headers...)
	var out access.RoleJoinCodeAnswer
	if r.status == 201 {
		f.decode(r, 201, &out)
	}
	return r, out
}

var apiJoins int

// join enrolls a replica with the code through the route, from an address of its own.
func (f *roleAPI) join(code string, st *station, role string) reply {
	f.t.Helper()
	apiJoins++
	b := newBrowser(fmt.Sprintf("198.19.%d.%d", apiJoins/250%250, apiJoins%250))
	return f.s.do(b, "POST", "/v1/role-servers/join", map[string]any{
		"code": code, "public_key": stationkey.EncodeKey(st.pub), "proof": stationkey.JoinProof(st.key, code), "role": role, "versions": []string{"core 1.0", "devices 1.0"},
	}, access.CSRFHeader, "")
}

func (f *roleAPI) joined(code string) access.RoleJoined {
	f.t.Helper()
	var out access.RoleJoined
	f.decode(f.join(code, newStationKey(f.t), "devices"), 200, &out)
	return out
}

// An Owner registers a server, issues a code, a replica joins with it, the Owner reads the pending replica and confirms the
// fingerprint it shows: the replica is active, and everything is in the Organization's ledger and none in the installation's trail.
func TestAnOwnerEnrollsAReplicaThroughTheAPI(t *testing.T) {
	f := newRoleAPI(t)
	srv := f.server(true, "east")
	if srv.State != access.RoleServerPending || srv.RunBy != access.RunByCustomer || srv.Owner == nil || srv.ID == uuid.Nil {
		t.Fatalf("the server: %+v", srv)
	}
	_, code := f.issue(true, srv.ID, 2)
	if !strings.HasPrefix(code.Code, access.PrefixRoleJoin) || code.Uses != 2 || code.Server != srv.ID {
		t.Fatalf("the code: %+v", code)
	}
	j := f.joined(code.Code)
	f.expectOnePending(srv.ID, j)
	var got access.RoleReplicaView
	f.decode(f.s.do(f.owner, "POST", f.orgPath("/role-replicas/"+j.Replica.String()+"/confirm"), map[string]string{"fingerprint": j.Fingerprint}), 200, &got)
	if got.State != access.RoleReplicaActive || got.ConfirmedByKind != string(entry.ActorPerson) || got.ConfirmedBy == nil || got.ConfirmedAt == nil {
		t.Fatalf("the confirmed replica: %+v", got)
	}
	f.decode(f.s.do(f.owner, "GET", f.orgPath("/role-replicas/"+j.Replica.String()), nil), 200, &got)
	if got.State != access.RoleReplicaActive {
		t.Fatalf("the replica read again: %+v", got)
	}
	f.expectEnrollmentRecorded()
}

// expectOnePending checks that the server's replicas are the one that joined, pending and with the fingerprint it was told.
func (f *roleAPI) expectOnePending(server uuid.UUID, j access.RoleJoined) {
	f.t.Helper()
	var list access.RoleReplicaPage
	f.decode(f.s.do(f.owner, "GET", f.orgPath("/role-servers/"+server.String()+"/replicas"), nil), 200, &list)
	if len(list.Items) != 1 || list.Items[0].ID != j.Replica || list.Items[0].State != access.RoleReplicaPending || list.Items[0].Fingerprint != j.Fingerprint {
		f.t.Fatalf("the replicas: %+v, joined %+v", list, j)
	}
}

// expectEnrollmentRecorded checks that each step of one enrollment is in the Organization's ledger once, and none in the trail.
func (f *roleAPI) expectEnrollmentRecorded() {
	f.t.Helper()
	kinds := f.w.ledgerKinds(f.scope)
	for _, k := range []entry.Kind{access.KindRoleServerRegistered, access.KindRoleCodeIssued, access.KindRoleReplicaJoined, access.KindRoleReplicaConfirmed} {
		if kinds[k] != 1 {
			f.t.Errorf("%s: %d entries in the ledger, want one", k, kinds[k])
		}
	}
	for kind := range f.w.kinds() {
		if strings.HasPrefix(kind, "access.role_") {
			f.t.Errorf("the installation's trail holds %s of an Organization's server", kind)
		}
	}
}

// The confirmation carries the fingerprint the person read: another is refused and nothing changes; the same with other dashes or
// other case is the same fingerprint.
func TestAConfirmationWithTheWrongFingerprintIsRefused(t *testing.T) {
	f := newRoleAPI(t)
	srv := f.server(true, "east")
	_, code := f.issue(true, srv.ID, 1)
	j := f.joined(code.Code)
	path := f.orgPath("/role-replicas/" + j.Replica.String() + "/confirm")
	other := access.RoleKeyFingerprint(newStationKey(t).pub)
	if r := f.s.do(f.owner, "POST", path, map[string]string{"fingerprint": other}); r.status != 422 || r.code(t) != "unprocessable" {
		t.Fatalf("a wrong fingerprint: %d %s", r.status, r.body)
	}
	if r := f.s.do(f.owner, "POST", path, map[string]string{"fingerprint": strings.Repeat("0", 32)}); r.status != 422 {
		t.Fatalf("a fingerprint of zeros: %d %s", r.status, r.body)
	}
	var got access.RoleReplicaView
	f.decode(f.s.do(f.owner, "GET", f.orgPath("/role-replicas/"+j.Replica.String()), nil), 200, &got)
	if got.State != access.RoleReplicaPending {
		t.Fatalf("the replica after the refusals: %+v", got)
	}
	loose := strings.ToUpper(strings.ReplaceAll(j.Fingerprint, "-", ""))
	f.decode(f.s.do(f.owner, "POST", path, map[string]string{"fingerprint": loose}), 200, &got)
	if got.State != access.RoleReplicaActive {
		t.Fatalf("the replica after the right one: %+v", got)
	}
	if n := f.w.ledgerKinds(f.scope)[access.KindRoleReplicaConfirmed]; n != 1 {
		t.Errorf("%d confirmations recorded, want one", n)
	}
}

// An operator manages the servers the platform runs and no other: a server of an Organization is not found under the installation,
// a platform's is not found inside an Organization, and each is recorded where it belongs.
func TestAnOperatorManagesPlatformServersOnly(t *testing.T) {
	f := newRoleAPI(t)
	platform, mine := f.server(false, "west"), f.server(true, "east")
	if platform.RunBy != access.RunByPlatform || platform.Owner != nil {
		t.Fatalf("the platform's server: %+v", platform)
	}
	_, code := f.issue(false, platform.ID, 1)
	j := f.joined(code.Code)
	var got access.RoleReplicaView
	f.decode(f.s.do(f.op, "POST", "/v1/installation/role-replicas/"+j.Replica.String()+"/confirm", map[string]string{"fingerprint": j.Fingerprint}), 200, &got)
	if got.State != access.RoleReplicaActive || got.ConfirmedByKind != string(entry.ActorOperator) {
		t.Fatalf("the platform's replica: %+v", got)
	}
	for name, r := range map[string]reply{
		"read the Organization's server":      f.s.do(f.op, "GET", "/v1/installation/role-servers/"+mine.ID.String(), nil),
		"revoke the Organization's server":    f.s.do(f.op, "POST", "/v1/installation/role-servers/"+mine.ID.String()+"/revoke", map[string]any{}),
		"list its replicas":                   f.s.do(f.op, "GET", "/v1/installation/role-servers/"+mine.ID.String()+"/replicas", nil),
		"issue a code":                        f.s.do(f.op, "POST", "/v1/installation/role-servers/"+mine.ID.String()+"/join-codes", map[string]any{"uses": 1}),
		"read the platform's in the Org":      f.s.do(f.owner, "GET", f.orgPath("/role-servers/"+platform.ID.String()), nil),
		"revoke the platform's in the Org":    f.s.do(f.owner, "POST", f.orgPath("/role-servers/"+platform.ID.String()+"/revoke"), map[string]any{}),
		"its replica in the Org":              f.s.do(f.owner, "GET", f.orgPath("/role-replicas/"+j.Replica.String()), nil),
		"confirm the platform's replica":      f.s.do(f.owner, "POST", f.orgPath("/role-replicas/"+j.Replica.String()+"/confirm"), map[string]string{"fingerprint": j.Fingerprint}),
		"issue for the platform's in the Org": func() reply { r, _ := f.issue2(platform.ID); return r }(),
	} {
		if r.status != 404 {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	trail, ledger := f.w.kinds(), f.w.ledgerKinds(f.scope)
	if trail["access.role_server.registered"] != 1 || ledger[access.KindRoleServerRegistered] != 1 || trail["access.role_replica.confirmed"] != 1 || ledger[access.KindRoleReplicaConfirmed] != 0 {
		t.Errorf("the platform's server is recorded in the trail (%v) and the Organization's in its ledger (%v)", trail, ledger)
	}
}

// issue2 issues a code in the Organization for a server id, whoever's.
func (f *roleAPI) issue2(server uuid.UUID) (reply, struct{}) {
	return f.s.do(f.owner, "POST", f.orgPath("/role-servers/"+server.String()+"/join-codes"), map[string]any{"uses": 1}), struct{}{}
}

// Another Organization's Owner finds none of an Organization's servers, codes or replicas: every route answers as it does for an
// id that is not there.
func TestAnOrganizationSeesOnlyItsOwnServers(t *testing.T) {
	f := newRoleAPI(t)
	srv := f.server(true, "east")
	r0, code := f.issue(true, srv.ID, 1)
	_ = r0
	j := f.joined(code.Code)
	other := f.s.org("globex")
	_ = other
	ob := newBrowser("192.0.2.31")
	a2 := webauthntest.New(origin, "launchway.test")
	invite := f.s.invite(other)
	if p, r := f.s.accept(ob, a2, invite); p == nil {
		t.Fatalf("the second Owner: %d %s", r.status, r.body)
	}
	gx := func(rest string) string { return "/v1/organizations/globex" + rest }
	missing := uuid.New().String()
	for name, pair := range map[string][2]reply{
		"read":           {f.s.do(ob, "GET", gx("/role-servers/"+srv.ID.String()), nil), f.s.do(ob, "GET", gx("/role-servers/"+missing), nil)},
		"revoke":         {f.s.do(ob, "POST", gx("/role-servers/"+srv.ID.String()+"/revoke"), map[string]any{}), f.s.do(ob, "POST", gx("/role-servers/"+missing+"/revoke"), map[string]any{})},
		"issue":          {f.s.do(ob, "POST", gx("/role-servers/"+srv.ID.String()+"/join-codes"), map[string]any{"uses": 1}), f.s.do(ob, "POST", gx("/role-servers/"+missing+"/join-codes"), map[string]any{"uses": 1})},
		"list replicas":  {f.s.do(ob, "GET", gx("/role-servers/"+srv.ID.String()+"/replicas"), nil), f.s.do(ob, "GET", gx("/role-servers/"+missing+"/replicas"), nil)},
		"read replica":   {f.s.do(ob, "GET", gx("/role-replicas/"+j.Replica.String()), nil), f.s.do(ob, "GET", gx("/role-replicas/"+missing), nil)},
		"confirm":        {f.s.do(ob, "POST", gx("/role-replicas/"+j.Replica.String()+"/confirm"), map[string]string{"fingerprint": j.Fingerprint}), f.s.do(ob, "POST", gx("/role-replicas/"+missing+"/confirm"), map[string]string{"fingerprint": j.Fingerprint})},
		"reject":         {f.s.do(ob, "POST", gx("/role-replicas/"+j.Replica.String()+"/reject"), map[string]any{}), f.s.do(ob, "POST", gx("/role-replicas/"+missing+"/reject"), map[string]any{})},
		"revoke replica": {f.s.do(ob, "POST", gx("/role-replicas/"+j.Replica.String()+"/revoke"), map[string]any{}), f.s.do(ob, "POST", gx("/role-replicas/"+missing+"/revoke"), map[string]any{})},
		"void":           {f.s.do(ob, "DELETE", gx("/role-join-codes/"+code.ID.String()), nil), f.s.do(ob, "DELETE", gx("/role-join-codes/"+missing), nil)},
	} {
		if pair[0].status != 404 || pair[1].status != 404 || roleProblemOf(t, pair[0]) != roleProblemOf(t, pair[1]) {
			t.Errorf("%s: %d %s, but a missing id answers %d %s", name, pair[0].status, pair[0].body, pair[1].status, pair[1].body)
		}
	}
	var list access.RoleServerPage
	f.decode(f.s.do(ob, "GET", gx("/role-servers"), nil), 200, &list)
	if len(list.Items) != 0 {
		t.Errorf("another Organization lists %d servers", len(list.Items))
	}
	var mine access.RoleReplicaView
	f.decode(f.s.do(f.owner, "GET", f.orgPath("/role-replicas/"+j.Replica.String()), nil), 200, &mine)
	if mine.State != access.RoleReplicaPending {
		t.Errorf("the replica after the refused changes: %+v", mine)
	}
}

// roleProblemOf is a problem document without the id of its request.
func roleProblemOf(t *testing.T, r reply) string {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal(r.body, &fields); err != nil {
		t.Fatalf("%d %s: %v", r.status, r.body, err)
	}
	delete(fields, "request_id")
	out, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// A retried issue under the same Idempotency-Key is answered with the same code's id and without the code, which no retry record
// holds: the code is shown once.
func TestARetriedIssueNeverShowsTheCodeTwice(t *testing.T) {
	f := newRoleAPI(t)
	srv := f.server(true, "east")
	first, code := f.issue(true, srv.ID, 1, "Idempotency-Key", "issue-key-0001")
	again, retried := f.issue(true, srv.ID, 1, "Idempotency-Key", "issue-key-0001")
	if first.status != 201 || code.Code == "" || again.status != 201 || retried.ID != code.ID || retried.Code != "" || retried.Note == "" {
		t.Fatalf("first %d %s, retry %d %s", first.status, first.body, again.status, again.body)
	}
	if strings.Contains(string(again.body), code.Code[8:40]) {
		t.Fatal("the retry's answer holds the code")
	}
	if n := f.w.ledgerKinds(f.scope)[access.KindRoleCodeIssued]; n != 1 {
		t.Errorf("%d codes issued, want one for the two requests", n)
	}
	f.joined(code.Code)
}

// Whatever is wrong with a join the answer is the same: no code, a code that was never issued, a code of the wrong role, one that
// was voided, one that expired, a revoked server and a proof of another key.
func TestJoinRoleAnswersEveryFailureAlike(t *testing.T) {
	f := newRoleAPI(t)
	srv := f.server(false, "west")
	_, voided := f.issue(false, srv.ID, 1)
	_, expiring := f.issue(false, srv.ID, 1)
	_, good := f.issue(false, srv.ID, 5)
	if r := f.s.do(f.op, "DELETE", "/v1/installation/role-join-codes/"+voided.ID.String(), nil); r.status != 204 {
		t.Fatalf("void: %d %s", r.status, r.body)
	}
	revoked := f.server(false, "north")
	_, onRevoked := f.issue(false, revoked.ID, 1)
	if r := f.s.do(f.op, "POST", "/v1/installation/role-servers/"+revoked.ID.String()+"/revoke", map[string]any{}); r.status != 200 {
		t.Fatalf("revoke: %d %s", r.status, r.body)
	}
	st := newStationKey(t)
	apiJoins++
	b := newBrowser(fmt.Sprintf("198.19.%d.%d", apiJoins/250%250, apiJoins%250))
	wrongProof := f.s.do(b, "POST", "/v1/role-servers/join", map[string]any{"code": good.Code, "public_key": stationkey.EncodeKey(st.pub), "proof": stationkey.JoinProof(newStationKey(t).key, good.Code), "role": "devices", "versions": []string{"core 1.0"}}, access.CSRFHeader, "")
	want := roleProblemOf(t, wrongProof)
	if wrongProof.status != 401 {
		t.Fatalf("a wrong proof: %d %s", wrongProof.status, wrongProof.body)
	}
	tampered := good.Code[:len(good.Code)-8] + "ABCDEFGH"
	for name, r := range map[string]reply{
		"never issued":   f.join("lwe_"+strings.Repeat("0", 94), newStationKey(t), "devices"),
		"tampered":       f.join(tampered, newStationKey(t), "devices"),
		"another role":   f.join(good.Code, newStationKey(t), "git"),
		"voided":         f.join(voided.Code, newStationKey(t), "devices"),
		"revoked server": f.join(onRevoked.Code, newStationKey(t), "devices"),
		"a Station code": f.join("lwj_"+good.Code[4:], newStationKey(t), "devices"),
	} {
		if r.status != 401 || roleProblemOf(t, r) != want {
			t.Errorf("%s: %d %s, want the answer %d %s", name, r.status, r.body, wrongProof.status, want)
		}
	}
	f.w.clk.Advance(access.RoleCodeLife + time.Second)
	if r := f.join(expiring.Code, newStationKey(t), "devices"); r.status != 401 || roleProblemOf(t, r) != want {
		t.Errorf("expired: %d %s", r.status, r.body)
	}
}

// An Organization that is suspended, or being deleted, answers a join as a code that is not there (enrollment grants access, and suspension stops new grants): byte for byte the answer of a
// wrong proof, so nobody who knows a code's id and its server's learns the state of the Organization.
func TestAJoinToASuspendedOrDeletedOrganizationAnswersAsAnyOther(t *testing.T) {
	f := newRoleAPI(t)
	srv := f.server(true, "east")
	_, suspended := f.issue(true, srv.ID, 1)
	_, deleted := f.issue(true, srv.ID, 1)
	_, good := f.issue(true, srv.ID, 1)
	apiJoins++
	b := newBrowser(fmt.Sprintf("198.19.%d.%d", apiJoins/250%250, apiJoins%250))
	wrong := f.s.do(b, "POST", "/v1/role-servers/join", map[string]any{"code": good.Code, "public_key": stationkey.EncodeKey(newStationKey(t).pub), "proof": stationkey.JoinProof(newStationKey(t).key, good.Code), "role": "devices", "versions": []string{"core 1.0"}}, access.CSRFHeader, "")
	want := roleProblemOf(t, wrong)
	org := f.scope.Organization().ID()
	if _, err := f.w.cell.Suspend(t.Context(), org); err != nil {
		t.Fatal(err)
	}
	if r := f.join(suspended.Code, newStationKey(t), "devices"); r.status != 401 || roleProblemOf(t, r) != want {
		t.Errorf("a suspended Organization's server: %d %s, want the answer %s", r.status, r.body, want)
	}
	// The refusal took no use of the code: once the Organization is active again the same code joins.
	if _, err := f.w.cell.Resume(t.Context(), org); err != nil {
		t.Fatal(err)
	}
	if r := f.join(suspended.Code, newStationKey(t), "devices"); r.status != 200 {
		t.Errorf("the same code after the Organization is active again: %d %s", r.status, r.body)
	}
	f.w.deleteOrganization(org)
	if r := f.join(deleted.Code, newStationKey(t), "devices"); r.status != 401 || roleProblemOf(t, r) != want {
		t.Errorf("a deleted Organization's server: %d %s, want the answer %s", r.status, r.body, want)
	}
}

// Revoking a server, issuing a code and confirming a replica each need a passkey assertion of the last five minutes, for a member
// and for an operator; reading and refusing do not.
func TestTheStepsThatGrantNeedARecentPasskey(t *testing.T) {
	f := newRoleAPI(t)
	mine, platform := f.server(true, "east"), f.server(false, "west")
	_, c1 := f.issue(true, mine.ID, 1)
	_, c2 := f.issue(false, platform.ID, 1)
	j1, j2 := f.joined(c1.Code), f.joined(c2.Code)
	f.w.clk.Advance(6 * time.Minute)
	for name, r := range map[string]reply{
		"issue (member)":     func() reply { r, _ := f.issue(true, mine.ID, 1); return r }(),
		"confirm (member)":   f.s.do(f.owner, "POST", f.orgPath("/role-replicas/"+j1.Replica.String()+"/confirm"), map[string]string{"fingerprint": j1.Fingerprint}),
		"revoke (member)":    f.s.do(f.owner, "POST", f.orgPath("/role-servers/"+mine.ID.String()+"/revoke"), map[string]any{}),
		"issue (operator)":   func() reply { r, _ := f.issue(false, platform.ID, 1); return r }(),
		"confirm (operator)": f.s.do(f.op, "POST", "/v1/installation/role-replicas/"+j2.Replica.String()+"/confirm", map[string]string{"fingerprint": j2.Fingerprint}),
		"revoke (operator)":  f.s.do(f.op, "POST", "/v1/installation/role-servers/"+platform.ID.String()+"/revoke", map[string]any{}),
	} {
		if r.status != 401 || r.code(t) != "step_up_required" {
			t.Errorf("%s with a stale passkey: %d %s", name, r.status, r.body)
		}
	}
	for name, r := range map[string]reply{
		"read (member)":     f.s.do(f.owner, "GET", f.orgPath("/role-servers/"+mine.ID.String()), nil),
		"refuse (member)":   f.s.do(f.owner, "POST", f.orgPath("/role-replicas/"+j1.Replica.String()+"/reject"), map[string]any{}),
		"read (operator)":   f.s.do(f.op, "GET", "/v1/installation/role-servers/"+platform.ID.String(), nil),
		"refuse (operator)": f.s.do(f.op, "POST", "/v1/installation/role-replicas/"+j2.Replica.String()+"/reject", map[string]any{}),
	} {
		if r.status != 200 {
			t.Errorf("%s with a stale passkey: %d %s", name, r.status, r.body)
		}
	}
	f.s.memberStepUp(f.owner, f.oa, f.ownP)
	if r, _ := f.issue(true, mine.ID, 1); r.status != 201 {
		t.Errorf("issue after the step-up: %d %s", r.status, r.body)
	}
}

// The lists are pages: a page of one, the cursor of the next, and the last page without one.
func TestTheListsOfRoleServersArePages(t *testing.T) {
	f := newRoleAPI(t)
	for _, name := range []string{"a", "b", "c"} {
		f.server(true, name)
		f.server(false, name)
	}
	for _, path := range []string{f.orgPath("/role-servers"), "/v1/installation/role-servers"} {
		who := f.owner
		if strings.HasPrefix(path, "/v1/installation") {
			who = f.op
		}
		seen, cursor := map[uuid.UUID]bool{}, ""
		for pages := 0; pages < 5; pages++ {
			target := path + "?limit=1"
			if cursor != "" {
				target += "&cursor=" + cursor
			}
			var page access.RoleServerPage
			f.decode(f.s.do(who, "GET", target, nil), 200, &page)
			if len(page.Items) != 1 || seen[page.Items[0].ID] {
				t.Fatalf("%s page %d: %+v", path, pages, page)
			}
			seen[page.Items[0].ID] = true
			if page.NextCursor == nil {
				break
			}
			cursor = *page.NextCursor
		}
		if len(seen) != 3 {
			t.Errorf("%s: %d servers seen over the pages, want 3", path, len(seen))
		}
	}
}

var _ = wall.Pool{}

// The Owner of an Organization, and an operator for a server the platform runs, refuse every pending replica in one request that
// needs no passkey assertion: the answer says how many, the active replica stays, and a server of another owner is not found.
func TestEveryPendingReplicaIsRefusedThroughTheAPI(t *testing.T) {
	f := newRoleAPI(t)
	f.w.clk.Advance(6 * time.Minute) // a stale passkey assertion: refusing takes nothing it may not
	for _, org := range []bool{true, false} {
		srv := f.server(org, "east")
		f.s.memberStepUp(f.owner, f.oa, f.ownP)
		f.s.stepUp(f.op, f.opA, f.opKey)
		_, code := f.issue(org, srv.ID, 3)
		j1 := f.joined(code.Code)
		f.joined(code.Code)
		f.joined(code.Code)
		confirm := "/v1/installation/role-replicas/"
		who := f.op
		path := "/v1/installation/role-servers/" + srv.ID.String() + "/reject-pending"
		other := f.orgPath("/role-servers/" + srv.ID.String() + "/reject-pending")
		otherWho := f.owner
		if org {
			confirm, who, path, other, otherWho = f.orgPath("/role-replicas/"), f.owner, f.orgPath("/role-servers/"+srv.ID.String()+"/reject-pending"), "/v1/installation/role-servers/"+srv.ID.String()+"/reject-pending", f.op
		}
		f.decode(f.s.do(who, "POST", confirm+j1.Replica.String()+"/confirm", map[string]string{"fingerprint": j1.Fingerprint}), 200, nil)
		f.w.clk.Advance(6 * time.Minute)
		if r := f.s.do(otherWho, "POST", other, map[string]any{}); r.status != 404 {
			t.Errorf("org=%v: another owner's route: %d %s", org, r.status, r.body)
		}
		var out access.RoleReplicasRejected
		f.decode(f.s.do(who, "POST", path, map[string]any{}), 200, &out)
		if out.Rejected != 2 {
			t.Errorf("org=%v: %d refused, want 2", org, out.Rejected)
		}
		f.decode(f.s.do(who, "POST", path, map[string]any{}), 200, &out)
		if out.Rejected != 0 {
			t.Errorf("org=%v: a second request refused %d", org, out.Rejected)
		}
		var kept access.RoleReplicaView
		f.decode(f.s.do(who, "GET", confirm+j1.Replica.String(), nil), 200, &kept)
		if kept.State != access.RoleReplicaActive {
			t.Errorf("org=%v: the confirmed replica is %s", org, kept.State)
		}
	}
}

// While the Organization is suspended its Owner can read the role servers and cannot confirm a replica: the granting operation is
// refused with organization_suspended, and the replica stays pending.
func TestAnOwnerCannotConfirmAReplicaWhileTheOrganizationIsSuspended(t *testing.T) {
	f := newRoleAPI(t)
	srv := f.server(true, "east")
	_, code := f.issue(true, srv.ID, 1)
	j := f.joined(code.Code)
	org := f.scope.Organization().ID()
	if _, err := f.w.cell.Suspend(t.Context(), org); err != nil {
		t.Fatal(err)
	}
	path := f.orgPath("/role-replicas/" + j.Replica.String() + "/confirm")
	if r := f.s.do(f.owner, "POST", path, map[string]string{"fingerprint": j.Fingerprint}); r.code(t) != "organization_suspended" {
		t.Errorf("a confirmation while suspended: %d %s", r.status, r.body)
	}
	var got access.RoleReplicaView
	f.decode(f.s.do(f.owner, "GET", f.orgPath("/role-replicas/"+j.Replica.String()), nil), 200, &got)
	if got.State != access.RoleReplicaPending {
		t.Errorf("the replica after the refusal: %+v", got)
	}
	if _, err := f.w.cell.Resume(t.Context(), org); err != nil {
		t.Fatal(err)
	}
	f.decode(f.s.do(f.owner, "POST", path, map[string]string{"fingerprint": j.Fingerprint}), 200, &got)
	if got.State != access.RoleReplicaActive {
		t.Errorf("the replica once the Organization is active again: %+v", got)
	}
}
