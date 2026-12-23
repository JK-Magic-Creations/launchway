package access_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
)

// listed is the delegation of the id as the list shows it to the browser, or nil.
func (w *delegationWorld) listed(t *testing.T, b *browser, id string) map[string]any {
	t.Helper()
	items, ok := made(t, w.s.do(b, "GET", orgPath+"/delegations", nil), 200)["items"].([]any)
	if !ok {
		t.Fatal("no list")
	}
	for _, i := range items {
		if d, is := i.(map[string]any); is && d["id"] == id {
			return d
		}
	}
	return nil
}

func TestADelegationThatCoversSecretsNamesThem(t *testing.T) {
	w := newDelegationWorld(t)
	for name, body := range map[string]map[string]any{
		"everything": {"token_id": w.agentID, "everything": true, "anywhere": true},
		"the area":   {"token_id": w.agentID, "areas": []string{"secrets"}, "anywhere": true},
	} {
		if got := w.s.do(w.owner, "POST", orgPath+"/delegations", body); got.status != 422 {
			t.Errorf("%s with none named: %d %s", name, got.status, got.body)
		}
	}
	made(t, w.s.do(w.owner, "POST", orgPath+"/delegations", map[string]any{"token_id": w.agentID, "areas": []string{"stations"}, "anywhere": true}), 201)
}

// A lesser role ends what its member delegated, for good; an Owner sees and ends what others delegated, and nobody else does.
func TestALesserRoleEndsDelegationsForGood(t *testing.T) {
	w := newDelegationWorld(t)
	second := w.member("owner")
	_, me := w.s.memberMe(second)
	d := made(t, w.s.do(second, "POST", orgPath+"/delegations",
		map[string]any{"token_id": w.agentID, "areas": []string{"stations"}, "anywhere": true}), 201)
	id := field(t, d, "id")
	if got := w.join(w.agent); got != 201 {
		t.Fatalf("the delegated token was refused: %d", got)
	}
	if seen := w.listed(t, w.owner, id); seen == nil || seen["maker_id"] != me.Member.String() || seen["ended_at"] != nil {
		t.Fatalf("an Owner does not see the delegation of another: %v", seen)
	}
	developer := w.member("maintainer")
	if seen := w.listed(t, developer, id); seen != nil {
		t.Errorf("a maintainer sees the delegation of another: %v", seen)
	}
	if got := w.s.do(developer, "POST", orgPath+"/delegations/"+id+"/end", map[string]any{}); got.status != 404 {
		t.Errorf("a maintainer ends the delegation of another: %d %s", got.status, got.body)
	}
	role := orgPath + "/members/" + me.Member.String() + "/role"
	made(t, w.s.do(w.owner, "PUT", role, map[string]string{"role": "viewer"}), 204)
	made(t, w.s.do(w.owner, "PUT", role, map[string]string{"role": "owner"}), 204)
	if got := w.join(w.agent); got == 201 {
		t.Fatal("a delegation came back with the role")
	}
	if seen := w.listed(t, w.owner, id); seen == nil || seen["ended_at"] == nil {
		t.Errorf("not shown as ended: %v", seen)
	}
	if n := len(w.w.ledgerOf(w.scope, access.KindStationCodeVoided)); n == 0 {
		t.Error("the join code made by the delegation was not voided")
	}
}

// A recovery in any Organization of the person ends what they delegated in all of them.
func TestARecoveryElsewhereEndsDelegations(t *testing.T) {
	w := newDelegationWorld(t)
	_, me := w.s.memberMe(w.owner)
	beta := w.s.org("beta")
	person, err := w.s.svc.PersonOf(t.Context(), w.scope.Organization().ID(), me.Member)
	if err != nil {
		t.Fatal(err)
	}
	there, err := w.s.svc.JoinForTest(t.Context(), person, beta.Organization().ID(), access.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	made(t, w.delegate(t, map[string]any{"token_id": w.agentID, "areas": []string{"stations"}, "anywhere": true}), 201)
	joinCode := w.code(t)
	code, err := w.s.svc.IssuePersonRecoveryCode(t.Context(), beta.Organization().ID(), there, access.RecoveryLostPasskeys, "")
	if err != nil {
		t.Fatal(err)
	}
	b := newBrowser("192.0.2.95")
	start := w.s.do(b, "POST", "/v1/access/member/recovery/start", map[string]string{"code": code})
	if start.status != 200 {
		t.Fatalf("%d %s", start.status, start.body)
	}
	challenge, handle := creation(t, start)
	_, registration, err := webauthntest.New(origin, "launchway.test").Register(challenge, handle)
	if err != nil {
		t.Fatal(err)
	}
	made(t, w.s.do(b, "POST", "/v1/access/member/recovery/finish", map[string]any{"credential": registration}), 204)
	if got := w.join(w.agent); got == 201 {
		t.Fatal("decided by a delegation made before the recovery")
	}
	if err = w.s.join(t, newStationKey(t), joinCode); err == nil {
		t.Error("a Station joined with a code made before the recovery")
	}
}

// names fails when no entry of the kind says the word.
func (w *delegationWorld) names(t *testing.T, kind, word string) {
	t.Helper()
	for _, r := range w.w.ledger(w.scope) {
		if string(r.Kind) == kind && strings.Contains(string(r.Facts), word) {
			return
		}
	}
	t.Errorf("no %s entry names %s", kind, word)
}

// A join code made by a delegation is for one Station and at most an hour, ends with the delegation, and the ledger names both the
// delegation and its maker.
func TestAJoinCodeMadeByADelegationIsShortAndEndsWithIt(t *testing.T) {
	w := newDelegationWorld(t)
	_, me := w.s.memberMe(w.owner)
	d := made(t, w.delegate(t, map[string]any{"token_id": w.agentID, "areas": []string{"stations"}, "networks": []string{"192.0.2.0/24"}}), 201)
	codes := orgPath + "/station-pools/" + w.pool.String() + "/join-codes"
	for name, body := range map[string]map[string]any{"two uses": {"uses": 2}, "two hours": {"uses": 1, "life_seconds": 7200}} {
		if got := w.s.do(newBrowser("192.0.2.200"), "POST", codes, body, bearerOf(w.agent)...); got.status != 422 {
			t.Errorf("%s: %d %s", name, got.status, got.body)
		}
	}
	before := len(w.w.ledgerOf(w.scope, access.KindStationCodeIssued))
	if got := w.join(w.agent); got != 201 {
		t.Fatalf("refused: %d", got)
	}
	issued := w.w.ledgerOf(w.scope, access.KindStationCodeIssued)
	if len(issued) != before+1 {
		t.Fatalf("%d codes recorded", len(issued))
	}
	var byDelegation int
	for _, r := range issued {
		if r.Actor.Delegation == uuid.MustParse(field(t, d, "id")) && r.Actor.OnBehalfOf == me.Member && r.Actor.TokenRef == w.agentID {
			byDelegation++
		}
	}
	if byDelegation != 1 {
		t.Errorf("%d entries name the delegation, its maker and the token", byDelegation)
	}
	w.names(t, string(access.KindDelegationSecret), "app/deploy")
	w.names(t, string(access.KindDelegationNetwork), "192.0.2.0/24")
	w.ended(t, field(t, d, "id"), me.Member, 0)
	voided := len(w.w.ledgerOf(w.scope, access.KindStationCodeVoided))
	made(t, w.s.do(w.owner, "POST", orgPath+"/delegations/"+field(t, d, "id")+"/end", map[string]any{}), 200)
	if n := len(w.w.ledgerOf(w.scope, access.KindStationCodeVoided)); n != voided+1 {
		t.Errorf("%d codes voided by the end, want 1", n-voided)
	}
	w.ended(t, field(t, d, "id"), me.Member, 1)
}

// ended fails unless the ledger has that many entries of the delegation's end, each with its maker.
func (w *delegationWorld) ended(t *testing.T, delegation string, maker uuid.UUID, want int) {
	t.Helper()
	var n int
	for _, r := range w.w.ledgerOf(w.scope, access.KindDelegationEnded) {
		if r.Target.ID == uuid.MustParse(delegation) && strings.Contains(string(r.Facts), maker.String()) {
			n++
		}
	}
	if n != want {
		t.Errorf("%d entries of the end of %s, want %d", n, delegation, want)
	}
}

// Another delegation for the same token ends the one before, and the ledger says so.
func TestAReplacedDelegationIsRecordedAsEnded(t *testing.T) {
	w := newDelegationWorld(t)
	_, me := w.s.memberMe(w.owner)
	body := map[string]any{"token_id": w.agentID, "areas": []string{"stations"}, "anywhere": true}
	first := made(t, w.delegate(t, body), 201)
	made(t, w.delegate(t, body), 201)
	w.ended(t, field(t, first, "id"), me.Member, 1)
}

func TestANamedSecretIsOneSecret(t *testing.T) {
	w := newDelegationWorld(t)
	for _, secret := range []map[string]any{{"store": "local", "key": "app/*"}, {"store": "*", "key": "a"}} {
		body := map[string]any{"token_id": w.agentID, "areas": []string{"secrets"}, "secrets": []map[string]any{secret}, "anywhere": true}
		if got := w.delegate(t, body); got.status != 422 {
			t.Errorf("%v: %d %s", secret, got.status, got.body)
		}
	}
}

// A code made by a delegation joins no Station once the token it was made with is revoked.
func TestARevokedTokensJoinCodeJoinsNothing(t *testing.T) {
	w := newDelegationWorld(t)
	made(t, w.delegate(t, map[string]any{"token_id": w.agentID, "areas": []string{"stations"}, "anywhere": true}), 201)
	code := w.code(t)
	revoke := orgPath + "/service-accounts/" + w.agentAccount.String() + "/tokens/" + w.agentID.String() + "/revoke"
	made(t, w.s.do(w.owner, "POST", revoke, map[string]any{}), 204)
	if err := w.s.join(t, newStationKey(t), code); err == nil {
		t.Error("a Station joined with a code of a revoked token")
	}
}

// code is a join code made with the delegated token.
func (w *delegationWorld) code(t *testing.T) string {
	t.Helper()
	path := orgPath + "/station-pools/" + w.pool.String() + "/join-codes"
	return field(t, made(t, w.s.do(newBrowser("192.0.2.200"), "POST", path, map[string]any{"uses": 1}, bearerOf(w.agent)...), 201), "code")
}

// Revoking a Station cannot be undone, and needs the word for that.
func TestRevokingAStationNeedsTheWordForWhatCannotBeUndone(t *testing.T) {
	w := newDelegationWorld(t)
	_, code := w.s.poolAndCode(t, w.scope, "lab", nil, 1)
	st := newStationKey(t)
	joined := read[access.Joined](t, must(t, w.s.do(newBrowser("192.0.2.90"), "POST", "/v1/stations/join",
		map[string]any{"code": code.Code, "public_key": stationkey.EncodeKey(st.pub), "proof": stationkey.JoinProof(st.key, code.Code)}, access.CSRFHeader, ""), 200))
	revoke := func(irreversible bool) int {
		made(t, w.delegate(t, map[string]any{"token_id": w.agentID, "areas": []string{"stations"}, "anywhere": true, "irreversible": irreversible}), 201)
		return w.s.do(newBrowser("192.0.2.200"), "DELETE", orgPath+"/stations/"+joined.Station.String(), nil, bearerOf(w.agent)...).status
	}
	if got := revoke(false); got == 204 {
		t.Error("revoked without the word")
	}
	if got := revoke(true); got != 204 {
		t.Errorf("with the word: %d", got)
	}
}
