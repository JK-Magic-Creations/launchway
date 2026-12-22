package access_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

const poolsPath = "/v1/organizations/acme/station-pools"

// A member makes pools, issues a join code and sees the Stations that joined with it, through the API: a pool of a name that is
// taken, or that is not a name, is refused; a code of one use joins one Station, on the route that needs no credential.
func TestAMemberMakesPoolsAndJoinCodesAndSeesTheStationsThatJoined(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	s := f.s
	r := s.do(f.owner, "POST", poolsPath, map[string]string{"name": "builders"})
	expect(t, r, 409, "a pool of that name again")
	if r.code(t) != "already_exists" {
		t.Errorf("a pool of that name again: %s", r.body)
	}
	expect(t, s.do(f.owner, "POST", poolsPath, map[string]string{"name": "Not A Pool"}), 400, "a pool whose name is not one")
	if r = s.do(f.owner, "GET", poolsPath, nil); r.status != 200 || !strings.Contains(string(r.body), `"builders"`) {
		t.Errorf("list the pools: %d %s", r.status, r.body)
	}
	f.joinAndList()
}

// joinAndList issues a join code of one use, joins a Station with it on the route that needs no credential, and sees it in the list
// and the ledger, in its own name.
func (f *apiWorld) joinAndList() {
	t, s := f.t, f.s
	code := f.issue(f.owner, "acme", f.pool.ID, []string{"x64", "linux"}, 1)
	st := f.join(code.Code)
	if st.joined.Pool != f.pool.ID || st.joined.Organization != f.scope.Organization().ID() || len(st.joined.Labels) != 2 || st.joined.KeyVersion != 1 {
		t.Fatalf("joined %+v", st.joined)
	}
	expect(t, f.joinAs(newStationKey(t), code.Code), 401, "a code of one use, used again")
	var page access.StationPage
	if r := s.do(f.owner, "GET", poolsPath+"/"+f.pool.ID.String()+"/stations", nil); r.status != 200 || json.Unmarshal(r.body, &page) != nil || len(page.Items) != 1 || page.Items[0].ID != st.joined.Station {
		t.Fatalf("list the Stations: %d %s", r.status, r.body)
	}
	kinds := f.w.ledgerKinds(f.scope)
	if kinds[access.KindStationPoolCreated] != 1 || kinds[access.KindStationCodeIssued] != 1 || kinds[access.KindStationJoined] != 1 {
		t.Errorf("the ledger: %v", kinds)
	}
	for _, row := range f.w.ledgerOf(f.scope, access.KindStationJoined) {
		if row.Actor.Kind != entry.ActorStation || row.Actor.Ref != st.joined.Station {
			t.Errorf("the join is recorded as %+v", row.Actor)
		}
	}
}

// The permissions of a member's routes are the role's, and a Station's request is not a member's: a viewer holds neither permission,
// and a Station on a member's route is not authenticated (the database holds two roles for now, owner and viewer).
func TestMembersAreHeldToTheirRoleOnTheStationRoutes(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	s := f.s
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	list := poolsPath + "/" + f.pool.ID.String() + "/stations"
	stationOf := "/v1/organizations/acme/stations/" + st.joined.Station.String()
	viewer := newBrowser("192.0.2.30")
	viewer.cookies[access.PersonCookie] = f.w.addMember(s, f.scope, "viewer")
	expect(t, s.do(viewer, "GET", list, nil), 404, "a viewer lists the Stations")
	expect(t, s.do(viewer, "GET", poolsPath, nil), 404, "a viewer lists the pools")
	expect(t, s.do(viewer, "DELETE", stationOf, nil), 404, "a viewer revokes a Station")
	expect(t, s.do(viewer, "POST", poolsPath, map[string]string{"name": "viewers"}), 404, "a viewer makes a pool")
	expect(t, s.do(viewer, "POST", poolsPath+"/"+f.pool.ID.String()+"/join-codes", map[string]any{"uses": 1}), 404, "a viewer issues a code")
	expect(t, f.as(st, "GET", list, nil), 401, "a Station on a member's route")
	expect(t, f.as(st, "DELETE", stationOf, nil), 401, "a Station revoking a Station")
	expect(t, s.do(f.owner, "GET", list, nil), 200, "the Owner lists the Stations")
}

// A member revokes a Station: it is refused on its next request, stays in the list marked revoked, cannot be revoked again, and the
// revocation is recorded in the member's name.
func TestAMemberRevokesAStationThroughTheAPI(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	s := f.s
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	stationOf := "/v1/organizations/acme/stations/" + st.joined.Station.String()
	expect(t, f.as(st, "GET", claimsPath+"?wait=0", nil), 200, "the Station's claim")
	expect(t, s.do(f.owner, "DELETE", stationOf, nil), 204, "revoke the Station")
	expect(t, s.do(f.owner, "DELETE", stationOf, nil), 404, "revoke it again")
	expect(t, f.as(st, "GET", claimsPath+"?wait=0", nil), 401, "the revoked Station's claim")
	var page access.StationPage
	if r := s.do(f.owner, "GET", poolsPath+"/"+f.pool.ID.String()+"/stations", nil); r.status != 200 || json.Unmarshal(r.body, &page) != nil || page.Items[0].RevokedAt == nil {
		t.Errorf("the revoked Station in the list: %d %s", r.status, r.body)
	}
	for _, row := range f.w.ledgerOf(f.scope, access.KindStationRevoked) {
		if row.Actor.Kind != entry.ActorPerson {
			t.Errorf("the revocation is recorded as %+v", row.Actor)
		}
	}
	if kinds := f.w.ledgerKinds(f.scope); kinds[access.KindStationRevoked] != 1 {
		t.Errorf("the ledger: %v", kinds)
	}
}

// The join answers the same for every wrong code, and an address that tries too often is refused, the right code included.
func TestTheJoinRouteRefusesAWrongCodeTheSameWayAndAnAddressThatTriesTooOften(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	code := f.issue(f.owner, "acme", f.pool.ID, nil, 5)
	st := newStationKey(t)
	b := newBrowser("198.51.100.77")
	send := func(code, proof string) reply {
		return f.s.do(b, "POST", "/v1/stations/join", map[string]string{"code": code, "public_key": stationkey.EncodeKey(st.pub), "proof": proof}, access.CSRFHeader, "")
	}
	first := send("lwj_nonsense", "x")
	expect(t, first, 401, "a wrong code")
	for _, r := range []reply{send(code.Code, stationkey.JoinProof(newStationKey(t).key, code.Code)), send(code.Code+"x", stationkey.JoinProof(st.key, code.Code+"x"))} {
		if r.status != first.status || r.code(t) != first.code(t) {
			t.Errorf("another wrong join: %d %s, not as a wrong code: %d %s", r.status, r.body, first.status, first.body)
		}
	}
	// Junk shuts nobody out; wrong tries of this code, from this address, do.
	for range 10 {
		send(code.Code, stationkey.JoinProof(newStationKey(t).key, code.Code))
	}
	// A try beyond the address's tries is refused without being compared, so the right code is refused too.
	if r := send(code.Code, stationkey.JoinProof(st.key, code.Code)); r.status == 200 {
		t.Errorf("the right code from an address that tried too often: %d %s", r.status, r.body)
	}
}

// A join code is shown once: the retry record of an Idempotency-Key does not hold it, so a retry of the issue is answered with the
// code's id, its end, its uses and a note, and nothing a Station could join with; the code of the first answer still joins.
func TestARetryOfTheIssueOfAJoinCodeIsAnsweredWithoutTheCode(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	path := poolsPath + "/" + f.pool.ID.String() + "/join-codes"
	body := map[string]any{"labels": []string{"linux"}, "uses": 2}
	first := f.s.do(f.owner, "POST", path, body, "Idempotency-Key", "retry-aaaa-0001")
	retry := f.s.do(f.owner, "POST", path, body, "Idempotency-Key", "retry-aaaa-0001")
	var a, b access.StationJoinCodeAnswer
	if first.status != 201 || json.Unmarshal(first.body, &a) != nil || a.Code == "" || a.Uses != 2 {
		t.Fatalf("the first answer: %d %s", first.status, first.body)
	}
	if retry.status != 201 || retry.header.Get("Idempotency-Replayed") != "true" || json.Unmarshal(retry.body, &b) != nil {
		t.Fatalf("the retry: %d %s", retry.status, retry.body)
	}
	if b.Code != "" || strings.Contains(string(retry.body), "lwj_") || b.ID != a.ID || !b.ExpiresAt.Equal(a.ExpiresAt) || b.Uses != 2 || b.Note == "" {
		t.Errorf("the retry was answered %s, want the id, the end and the uses of %s, a note, and no code", retry.body, first.body)
	}
	f.codeStillJoinsAndWasIssuedOnce(a.Code)
}

// codeStillJoinsAndWasIssuedOnce checks that the code of the first answer joins a Station and that the retry issued no other.
func (f *apiWorld) codeStillJoinsAndWasIssuedOnce(code string) {
	if st := f.join(code); st.joined.Station == uuid.Nil {
		f.t.Error("the code of the first answer did not join a Station")
	}
	if kinds := f.w.ledgerKinds(f.scope); kinds[access.KindStationCodeIssued] != 1 {
		f.t.Errorf("the retry issued another code: %v", kinds)
	}
}
