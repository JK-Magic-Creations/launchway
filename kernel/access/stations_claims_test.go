package access_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// claimed claims one item for the Station through the API and returns it.
func (f *apiWorld) claimed(st *station) access.StationItem {
	f.t.Helper()
	stream, refused := f.open(st, "?wait=0")
	if refused != nil {
		f.t.Fatalf("the claim: %d %s", refused.status, refused.body)
	}
	return stream.claimed().Items[0]
}

// A Station claims what its pool has queued, renews the lease and finishes the item once, through the API; a renewal under another
// fence, or after the finish, is refused, and so is a finish with another outcome.
func TestAStationClaimsRenewsAndFinishesAnItemThroughTheAPI(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, []string{"linux"}, 3).Code)
	empty, refused := f.open(st, "?wait=0")
	if refused != nil || empty.event().event != "empty" {
		t.Fatalf("a claim with nothing queued: %+v", refused)
	}
	item := f.enqueue(f.pool.ID, "linux")
	stream, refused := f.open(st, "?wait=0&limit=4")
	if refused != nil {
		t.Fatalf("the claim: %d %s", refused.status, refused.body)
	}
	got := stream.claimed()
	if len(got.Items) != 1 || got.Items[0].Item != item || got.Items[0].Fence < 1 || got.Items[0].Kind != "test.step" || got.Items[0].RenewInSeconds != 10 {
		t.Fatalf("claimed %+v", got)
	}
	if e := stream.event(); e.event != "close" || !strings.Contains(e.data, "completed") {
		t.Errorf("the stream after the claim: %+v", e)
	}
	f.renewAndFinish(st, item, got.Items[0])
}

// renewAndFinish renews the lease of the item the Station claimed and finishes it once: a renewal under another fence, a finish with
// another outcome, and a renewal or a hand-back after the finish are refused.
func (f *apiWorld) renewAndFinish(st *station, item uuid.UUID, got access.StationItem) {
	t := f.t
	fence := got.Fence
	lease, result := itemPath("acme", item, "lease"), itemPath("acme", item, "result")
	f.w.clk.Advance(30 * time.Second)
	var renewed access.StationLease
	if r := f.as(st, "PUT", lease, map[string]int64{"fence": fence}); r.status != 200 || json.Unmarshal(r.body, &renewed) != nil || !renewed.LeaseExpiresAt.After(got.LeaseExpiresAt) {
		t.Fatalf("renew: %d %s", r.status, r.body)
	}
	r := f.as(st, "PUT", lease, map[string]int64{"fence": fence + 1})
	expect(t, r, 409, "renew under another fence")
	finish := map[string]any{"fence": fence, "outcome": "succeeded", "code": "ok"}
	var done access.StationFinished
	if r = f.as(st, "PUT", result, finish); r.status != 200 || json.Unmarshal(r.body, &done) != nil || done.Replayed {
		t.Fatalf("finish: %d %s", r.status, r.body)
	}
	if r = f.as(st, "PUT", result, finish); r.status != 200 || json.Unmarshal(r.body, &done) != nil || !done.Replayed {
		t.Errorf("finish again: %d %s", r.status, r.body)
	}
	expect(t, f.as(st, "PUT", result, map[string]any{"fence": fence, "outcome": "failed", "code": "ok"}), 409, "finish with another outcome")
	expect(t, f.as(st, "PUT", lease, map[string]int64{"fence": fence}), 409, "renew after the finish")
	expect(t, f.as(st, "DELETE", itemPath("acme", item, "claim")+"?fence="+fmt.Sprint(fence), nil), 409, "hand back after the finish")
}

// A Station hands an item back and it is queued again at once, claimed under a larger fence; the queuing, the finish and the
// hand-back are recorded in the Organization's ledger in the Station's name, and a claim and a renewal are not.
func TestAStationHandsAnItemBackAndTheLedgerHoldsEveryWriteButClaimsAndRenewals(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	first, second := f.enqueue(f.pool.ID), f.enqueue(f.pool.ID)
	a := f.claimed(st)
	b := f.claimed(st)
	if a.Item != first {
		a, b = b, a
	}
	if b.Item != second {
		t.Fatalf("claimed %v and %v, want %v and %v", a.Item, b.Item, first, second)
	}
	expect(t, f.as(st, "PUT", itemPath("acme", a.Item, "lease"), map[string]int64{"fence": a.Fence}), 200, "renew")
	expect(t, f.as(st, "PUT", itemPath("acme", a.Item, "result"), map[string]any{"fence": a.Fence, "outcome": "succeeded", "code": "ok"}), 200, "finish")
	expect(t, f.as(st, "DELETE", itemPath("acme", b.Item, "claim")+"?fence="+fmt.Sprint(b.Fence), nil), 204, "hand back")
	if back := f.claimed(st); back.Item != b.Item || back.Fence <= b.Fence {
		t.Errorf("an item handed back claimed again: %+v after %+v", back, b)
	}
	kinds := f.w.ledgerKinds(f.scope)
	for kind, n := range map[entry.Kind]int{stations.KindItemQueued: 2, stations.KindItemFinished: 1, stations.KindItemReleased: 1} {
		if kinds[kind] != n {
			t.Errorf("%s recorded %d times, want %d (ledger %v)", kind, kinds[kind], n, kinds)
		}
	}
	for _, row := range f.w.ledgerOf(f.scope, stations.KindItemFinished) {
		if row.Actor.Kind != entry.ActorStation || row.Actor.Ref != st.joined.Station {
			t.Errorf("the finish is recorded as %+v", row.Actor)
		}
	}
	for kind := range kinds {
		if strings.Contains(string(kind), "claim") || strings.Contains(string(kind), "renew") {
			t.Errorf("a claim or a renewal was recorded: %s", kind)
		}
	}
}

// A Station that waits for work holds no transaction: with one connection to the database a member's request is served while it
// waits. Work queued then wakes it at once, and it is told the item.
func TestAWaitingStationHoldsNoTransactionAndIsWokenByQueuedWork(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{MaxConns: 1, AcquireTimeout: 3 * time.Second})
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	stream, refused := f.open(st, "?wait=30")
	if refused != nil {
		t.Fatalf("the claim: %d %s", refused.status, refused.body)
	}
	f.waiting(1)
	expect(t, f.s.do(f.owner, "GET", poolsPath, nil), 200, "a member's request while a Station waits")
	item := f.enqueue(f.pool.ID)
	if got := stream.claimed(); got.Items[0].Item != item {
		t.Fatalf("claimed %+v, want %v", got, item)
	}
	f.waiting(0)
}

// otherOrganization is a second Organization with its pool, a Station of it and an item queued for it.
type otherOrganization struct {
	scope   tenancy.Scope
	station *station
	item    uuid.UUID
}

func (f *apiWorld) otherOrganization() otherOrganization {
	f.t.Helper()
	scope, owner, _ := f.s.owner("globex", webauthntest.New(origin, "launchway.test"))
	pool := f.makePool(owner, "globex", "builders")
	st := f.join(f.issue(owner, "globex", pool.ID, nil, 1).Code)
	var item uuid.UUID
	write(f.t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		item, err = f.s.queue.Enqueue(ctx, tx, scope, stations.Item{Pool: pool.ID, Kind: "test.step", Subject: uuid.New()}, func(func()) error { return nil })
		return err
	})
	return otherOrganization{scope: scope, station: st, item: item}
}

// sameAnswer says the answers are one: the status, the code and the body but for what differs from request to request.
func sameAnswer(t *testing.T, what string, a, b reply) {
	t.Helper()
	if a.status != b.status || a.code(t) != b.code(t) || string(stripID(a.body)) != string(stripID(b.body)) {
		t.Errorf("%s: %d %s, but for a missing item or Organization %d %s", what, a.status, a.body, b.status, b.body)
	}
}

// A Station of one Organization asking about another's item gets exactly what it gets for an item that is not there, and naming the
// other Organization is the answer for an Organization that does not exist.
func TestAStationOfOneOrganizationGetsTheAnswerForAMissingItemForAnothersItems(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	other := f.otherOrganization()
	mine := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	missing := uuid.New()
	for _, c := range []struct {
		name, method, tail string
		body               any
	}{
		{"a renewal", "PUT", "lease", map[string]int64{"fence": 1}},
		{"a finish", "PUT", "result", map[string]any{"fence": 1, "outcome": "succeeded", "code": "ok"}},
		{"a hand-back", "DELETE", "claim?fence=1", nil},
	} {
		foreign := f.as(mine, c.method, itemPath("acme", other.item, c.tail), c.body)
		expect(t, foreign, 409, c.name+" of another Organization's item")
		sameAnswer(t, c.name+" of another Organization's item", foreign, f.as(mine, c.method, itemPath("acme", missing, c.tail), c.body))
		inOther := f.as(mine, c.method, itemPath("globex", other.item, c.tail), c.body)
		expect(t, inOther, 404, c.name+" in another Organization's path")
		sameAnswer(t, c.name+" in another Organization's path", inOther, f.as(mine, c.method, itemPath("nowhere", other.item, c.tail), c.body))
	}
}

// A Station of one Organization is offered only its own Organization's items, and claims in no other's path.
func TestAStationOfOneOrganizationClaimsOnlyItsOwnItems(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	other := f.otherOrganization()
	mine := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	if _, refused := f.openAs(mine, "/v1/organizations/globex/station-claims?wait=0"); refused == nil || refused.status != 404 {
		t.Errorf("a claim in another Organization: %+v", refused)
	}
	stream, _ := f.open(mine, "?wait=0&limit=32")
	if e := stream.event(); e.event != "empty" {
		t.Fatalf("a Station of acme was offered %+v of globex", e)
	}
	own, _ := f.openAs(other.station, "/v1/organizations/globex/station-claims?wait=0")
	if got := own.claimed(); got.Items[0].Item != other.item {
		t.Errorf("a Station of globex claimed %+v, want %v", got, other.item)
	}
	if state := f.s.item(t, other.scope, other.item); state.State != "leased" {
		t.Errorf("the item of globex is %s", state.State)
	}
}

// stripID removes the request's id from a problem's body, which differs from request to request.
func stripID(body []byte) []byte {
	var p map[string]any
	if json.Unmarshal(body, &p) != nil {
		return body
	}
	delete(p, "request_id")
	delete(p, "instance")
	out, err := json.Marshal(p)
	if err != nil {
		return body
	}
	return out
}

// A revoked Station is refused on its next request, and one that waits is cut off at the next check of its stream, which asks the
// Station's row only; a Station that was not revoked is not touched.
func TestARevokedStationIsRefusedAndCutOffAtTheNextRecheck(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 2).Code)
	idle := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	stream, refused := f.open(st, "?wait=30")
	if refused != nil {
		t.Fatalf("the claim: %d %s", refused.status, refused.body)
	}
	f.waiting(1)
	expect(t, f.s.do(f.owner, "DELETE", "/v1/organizations/acme/stations/"+st.joined.Station.String(), nil), 204, "revoke")
	expect(t, f.as(st, "GET", claimsPath+"?wait=0", nil), 401, "a revoked Station's next request")
	// Until the next check the open stream goes on.
	f.waiting(1)
	f.beat(11 * time.Second)
	if e := stream.event(); e.event != "close" || !strings.Contains(e.data, "identity_revoked") {
		t.Fatalf("the stream of a revoked Station at its check: %+v", e)
	}
	expect(t, f.as(idle, "GET", claimsPath+"?wait=0", nil), 200, "a Station that was not revoked")
}

// rotate moves the Station to a new key through the API: its request names the new key, and proofKey signs that request (the new
// key does, when the Station is honest). The request's body is empty, and the proof is in a header.
func (f *apiWorld) rotate(st *station, newPub ed25519.PublicKey, proofKey ed25519.PrivateKey) reply {
	f.t.Helper()
	rot := f.rotation(st, newPub)
	r := f.signedWith(rot, "PUT", "/v1/organizations/acme/station-key", struct{}{}, "")
	r.Header.Set("Station-Key-Proof", stationkey.RotateProof(proofKey, rot))
	return f.serve(r)
}

// rotation is the token of a rotation: the old key signs it, and it names the new key and the empty body.
func (f *apiWorld) rotation(st *station, newPub ed25519.PublicKey) string {
	f.t.Helper()
	now := f.w.clk.Now()
	rot, err := stationkey.Sign(st.key, stationkey.Claims{
		Issuer: st.joined.Station.String(), Subject: st.joined.Station.String(), Organization: st.joined.Organization.String(), KeyVersion: st.joined.KeyVersion,
		Audience: "PUT /v1/organizations/acme/station-key", BodyDigest: stationkey.BodyDigest([]byte("{}")), IssuedAt: now.Unix(), Expires: now.Unix() + 30,
		ID: uuid.NewString(), NewKey: stationkey.EncodeKey(newPub),
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return rot
}

// A check the Station passes leaves its stream open (the heartbeat is written after the check), and the request the stream was
// opened with is refused to any other call, as every request signed once is: the check did not accept it a second time.
func TestTheRecheckOfAnOpenStreamDoesNotTakeTheReplayMemoryAgain(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	token := tokenOf(f.request(st, "GET", claimsPath+"?wait=30", nil))
	stream, refused := f.openToken(token, claimsPath+"?wait=30")
	if refused != nil {
		t.Fatalf("the claim: %d %s", refused.status, refused.body)
	}
	f.waiting(1)
	for range 2 {
		f.beat(11 * time.Second)
		if e := stream.next(); e.event != "#" {
			t.Fatalf("the stream after a check the Station passes: %+v", e)
		}
	}
	if _, refused = f.openToken(token, claimsPath+"?wait=30"); refused == nil || refused.status != 401 {
		t.Fatalf("the request of an open stream, sent to a new call: %+v", refused)
	}
	f.waiting(1)
}

// A key rotated away ends the streams opened under it at their next check, and the new key is accepted; a rotation the old key
// alone vouches for is refused and leaves the stream open.
func TestARotatedKeyEndsAnOpenStreamAtItsNextCheck(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	stream, refused := f.open(st, "?wait=30")
	if refused != nil {
		t.Fatalf("the claim: %d %s", refused.status, refused.body)
	}
	f.waiting(1)
	newPub, newKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, f.rotate(st, newPub, st.key), 401, "a rotation the old key alone vouches for")
	f.beat(11 * time.Second)
	if e := stream.next(); e.event != "#" {
		t.Fatalf("a refused rotation ended the stream: %+v", e)
	}
	var version access.StationKeyVersion
	if r := f.rotate(st, newPub, newKey); r.status != 200 || json.Unmarshal(r.body, &version) != nil || version.KeyVersion != 2 {
		t.Fatalf("the rotation: %d %s", r.status, r.body)
	}
	f.waiting(1)
	f.beat(11 * time.Second)
	if e := stream.event(); e.event != "close" || !strings.Contains(e.data, "identity_revoked") {
		t.Fatalf("the stream opened under the old key at its check: %+v", e)
	}
	expect(t, f.as(st, "GET", claimsPath+"?wait=0", nil), 401, "the old key")
	st.key, st.pub = newKey, newPub
	st.joined.KeyVersion = 2
	expect(t, f.as(st, "GET", claimsPath+"?wait=0", nil), 200, "the new key")
	if kinds := f.w.ledgerKinds(f.scope); kinds[access.KindStationKeyRotated] != 1 {
		t.Errorf("the ledger: %v", kinds)
	}
}

// claimedForBinding is a Station that holds an item, for the tests of what an assertion binds.
func (f *apiWorld) claimedForBinding() (*station, uuid.UUID, int64) {
	f.t.Helper()
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	item := f.enqueue(f.pool.ID)
	return st, item, f.claimed(st).Fence
}

// A token signed for one body is refused with another, or with none, before any handler runs: the Station signed a success, and the
// item is not finished as a failure. The same request as it was signed passes.
func TestAStationsAssertionIsRefusedForAChangedBody(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	st, item, fence := f.claimedForBinding()
	path := itemPath("acme", item, "result")
	finish := func(outcome string) map[string]any {
		return map[string]any{"fence": fence, "outcome": outcome, "code": "ok"}
	}
	signed := tokenOf(f.request(st, "PUT", path, finish("succeeded")))
	expect(t, f.serve(f.signedWith(signed, "PUT", path, finish("failed"), "")), 401, "a finish with a changed body")
	if state := f.s.item(t, f.scope, item); state.State != "leased" {
		t.Errorf("the item is %s after a refused finish", state.State)
	}
	expect(t, f.serve(f.signedWith(tokenOf(f.request(st, "PUT", path, finish("succeeded"))), "PUT", path, nil, "")), 401, "a request with its body taken away")
	expect(t, f.as(st, "PUT", path, finish("succeeded")), 200, "a finish as signed")
	if state := f.s.item(t, f.scope, item); state.State != "succeeded" || state.Outcome != "succeeded" {
		t.Errorf("the item is %+v", state)
	}
}

// A token signed for one query is refused with another; the same query in another order is the same query.
func TestAStationsAssertionIsRefusedForAChangedQuery(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	narrow := tokenOf(f.request(st, "GET", claimsPath+"?wait=0&limit=1", nil))
	if _, refused := f.openToken(narrow, claimsPath+"?wait=0&limit=32"); refused == nil || refused.status != 401 {
		t.Errorf("a claim with a changed query: %+v", refused)
	}
	reordered := tokenOf(f.request(st, "GET", claimsPath+"?wait=0&limit=2", nil))
	if _, refused := f.openToken(reordered, claimsPath+"?limit=2&wait=0"); refused != nil {
		t.Errorf("the same query in another order: %d %s", refused.status, refused.body)
	}
}

// A token signed for one Idempotency-Key is refused with another, with one added and with it taken away; as signed, it passes.
func TestAStationsAssertionIsRefusedForAChangedIdempotencyKey(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	st, item, fence := f.claimedForBinding()
	lease, body := itemPath("acme", item, "lease"), map[string]int64{"fence": fence}
	for _, c := range []struct{ name, signedFor, sentWith string }{
		{"changed", "once-aaaa-1111", "once-bbbb-2222"}, {"added", "", "once-bbbb-2222"}, {"taken away", "once-aaaa-1111", ""},
	} {
		token := tokenOf(f.request(st, "PUT", lease, body, c.signedFor))
		expect(t, f.serve(f.signedWith(token, "PUT", lease, body, c.sentWith)), 401, "a renewal with an Idempotency-Key "+c.name)
	}
	expect(t, f.as(st, "PUT", lease, body), 200, "a renewal as signed")
	expect(t, f.serve(f.request(st, "PUT", lease, body, "once-aaaa-1111")), 200, "a renewal as signed, with its key")
}

// replayed sends the very request again: first to the server it was made on, where it is refused (the server saw it), then to
// another, where it is accepted once. It returns the answers of the first and of the other.
func (f *apiWorld) replayed(other *server, req *http.Request, method, target string, body any) (reply, reply) {
	f.t.Helper()
	token := tokenOf(req)
	first := f.serve(req)
	expect(f.t, f.serve(f.signedWith(token, method, target, body, "")), 401, method+" "+target+" replayed to the same server")
	return first, f.serveOn(other, f.signedWith(token, method, target, body, ""))
}

// A finish replayed to another server within its life is accepted there once (the known limit of the memory of each server) and has
// no second effect: it is answered as the replay it is.
func TestAnIdenticalFinishReplayedToAnotherServerHasNoSecondEffect(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	other := f.w.server()
	st, item, fence := f.claimedForBinding()
	result, fin := itemPath("acme", item, "result"), map[string]any{"fence": fence, "outcome": "succeeded", "code": "ok"}
	one, two := f.replayed(other, f.request(st, "PUT", result, fin), "PUT", result, fin)
	if one.status != 200 || !strings.Contains(string(one.body), `"replayed":false`) || two.status != 200 || !strings.Contains(string(two.body), `"replayed":true`) {
		t.Errorf("a finish replayed: %d %s, then %d %s", one.status, one.body, two.status, two.body)
	}
	if kinds := f.w.ledgerKinds(f.scope); kinds[stations.KindItemFinished] != 1 {
		t.Errorf("the finish was recorded %d times", kinds[stations.KindItemFinished])
	}
}

// A renewal is held to the same shared gate as a claim: the same request sent to another server later, when it would extend the lease
// a second time, is refused there though that server never saw it; a renewal signed anew is accepted and extends it.
func TestARenewalReplayedToAnotherServerIsRefusedAndExtendsNothing(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	other := f.w.server()
	st, item, fence := f.claimedForBinding()
	lease, body := itemPath("acme", item, "lease"), map[string]int64{"fence": fence}
	req := f.request(st, "PUT", lease, body)
	token := tokenOf(req)
	var first access.StationLease
	if r := f.serve(req); r.status != 200 || json.Unmarshal(r.body, &first) != nil {
		t.Fatalf("the renewal: %d %s", r.status, r.body)
	}
	f.w.clk.Advance(30 * time.Second)
	expect(t, f.serveOn(other, f.signedWith(token, "PUT", lease, body, "")), 401, "the same renewal replayed to another server, thirty seconds later")
	var again access.StationLease
	if r := f.serveOn(other, f.request(st, "PUT", lease, body)); r.status != 200 || json.Unmarshal(r.body, &again) != nil || !again.LeaseExpiresAt.After(first.LeaseExpiresAt) || again.Stop || again.RenewInSeconds != 10 {
		t.Errorf("a renewal signed anew: %d %s, want a later end than %v", r.status, r.body, first.LeaseExpiresAt)
	}
}

// An identical hand-back replayed to another server finds the item no longer held and changes nothing; an identical rotation is
// refused because the key version it was signed under is gone.
func TestAnIdenticalHandBackOrRotationReplayedToAnotherServerHasNoSecondEffect(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	other := f.w.server()
	st, item, fence := f.claimedForBinding()
	release := itemPath("acme", item, "claim") + "?fence=" + fmt.Sprint(fence)
	one, two := f.replayed(other, f.request(st, "DELETE", release, nil), "DELETE", release, nil)
	if one.status != 204 || two.status != 409 {
		t.Errorf("a hand-back replayed: %d %s, then %d %s", one.status, one.body, two.status, two.body)
	}
	if state := f.s.item(t, f.scope, item); state.State != "queued" || state.Fence != fence {
		t.Errorf("the item handed back is %+v after its replay", state)
	}
	newPub, newKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rot := f.rotation(st, newPub)
	send := func(s *server) reply {
		r := f.signedWith(rot, "PUT", "/v1/organizations/acme/station-key", struct{}{}, "")
		r.Header.Set("Station-Key-Proof", stationkey.RotateProof(newKey, rot))
		return f.serveOn(s, r)
	}
	expect(t, send(f.s), 200, "the rotation")
	expect(t, send(other), 401, "a rotation replayed to another server")
	kinds := f.w.ledgerKinds(f.scope)
	if kinds[stations.KindItemReleased] != 1 || kinds[access.KindStationKeyRotated] != 1 {
		t.Errorf("the writes were recorded %d and %d times, want once each", kinds[stations.KindItemReleased], kinds[access.KindStationKeyRotated])
	}
}

// The claim is the one request a replay would give something, so its assertion is remembered in the database: the same signed claim
// sent to another server is refused there, though that server never saw it, and a claim signed anew is accepted. The Station's
// items are taken once.
func TestAClaimReplayedToAnotherServerIsRefused(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	other := f.w.server()
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	first, second := f.enqueue(f.pool.ID), f.enqueue(f.pool.ID)
	req := f.request(st, "GET", claimsPath+"?wait=0&limit=1", nil)
	token := tokenOf(req)
	if r := f.serve(req); r.status != 200 || !strings.Contains(string(r.body), first.String()) {
		t.Fatalf("the claim: %d %s", r.status, r.body)
	}
	expect(t, f.serveOn(other, f.signedWith(token, "GET", claimsPath+"?wait=0&limit=1", nil, "")), 401, "the same claim replayed to another server")
	expect(t, f.serve(f.signedWith(token, "GET", claimsPath+"?wait=0&limit=1", nil, "")), 401, "the same claim replayed to the same server")
	if r := f.serveOn(other, f.request(st, "GET", claimsPath+"?wait=0&limit=1", nil)); r.status != 200 || !strings.Contains(string(r.body), second.String()) {
		t.Errorf("a claim signed anew on the other server: %d %s", r.status, r.body)
	}
	if state := f.s.item(t, f.scope, first); state.Fence != 1 || state.Attempts != 1 {
		t.Errorf("the item claimed once is %+v after the replays", state)
	}
}

// What the database remembers of claims is bounded: a claim removes a few of the Organization's claims that could no longer be
// accepted before it remembers its own, and the sweep removes the rest.
func TestTheClaimsRememberedAreRemovedByTheNextClaimAndBySweep(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	org := f.scope.Organization().ID()
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	for range 7 {
		expect(t, f.as(st, "GET", claimsPath+"?wait=0", nil), 200, "a claim")
	}
	f.w.clk.Advance(10 * time.Minute)
	expect(t, f.as(st, "GET", claimsPath+"?wait=0", nil), 200, "a claim after the others ended")
	// The claim removed five of the seven that ended; the sweep finds the other two, and the new claim stays.
	n, err := f.s.svc.PurgeClaimsForTest(t.Context(), org, f.w.clk.Now(), 100)
	if err != nil || n != 2 {
		t.Fatalf("the sweep removed %d claims (%v), want the two the claim left", n, err)
	}
	if n, err = f.s.svc.PurgeClaimsForTest(t.Context(), org, f.w.clk.Now().Add(time.Hour), 100); err != nil || n != 1 {
		t.Errorf("%d claims were left (%v), want the last one", n, err)
	}
}

// The record of a claim outlasts the claim's acceptance, so it is never dropped while a server whose clock is behind by up to the
// skew between servers could still accept the assertion: at the instant a server with the latest clock removes records that ended,
// the claim is still refused by the server whose clock is earliest; and it is removed after.
func TestTheRecordOfAClaimOutlastsItsAcceptanceBySkewBetweenServers(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	org := f.scope.Organization().ID()
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	issued := f.w.clk.Now()
	req := f.request(st, "GET", claimsPath+"?wait=0", nil)
	expect(t, f.serve(req), 200, "the claim")
	limits := access.DefaultStationLimits()
	accepted := time.Unix(issued.Add(time.Minute).Unix(), 0).Add(limits.MaxSkew + time.Second) // the end of acceptance
	kept := accepted.Add(limits.MaxSkew)
	if n, err := f.s.svc.PurgeClaimsForTest(t.Context(), org, kept, 10); err != nil || n != 0 {
		t.Fatalf("a server whose clock reads the end of the record removed %d (%v)", n, err)
	}
	if n, err := f.s.svc.PurgeClaimsForTest(t.Context(), org, accepted.Add(time.Second), 10); err != nil || n != 0 {
		t.Fatalf("a server whose clock is just past the end of acceptance removed %d (%v)", n, err)
	}
	if n, err := f.s.svc.PurgeClaimsForTest(t.Context(), org, kept.Add(time.Millisecond), 10); err != nil || n != 1 {
		t.Fatalf("a server past the end of the record removed %d (%v), want the claim's record", n, err)
	}
}

// The order is signature, binding, admission: a request that is not the one signed spends nothing. A token sent with another body is
// refused and is not spent, in memory or in the database, and the same token sent with the body it was signed for is then accepted.
func TestARequestThatIsNotTheOneSignedSpendsNoAssertion(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	org := f.scope.Organization().ID()
	st, item, fence := f.claimedForBinding()
	lease, body := itemPath("acme", item, "lease"), map[string]int64{"fence": fence}
	token := tokenOf(f.request(st, "PUT", lease, body))
	expect(t, f.serve(f.signedWith(token, "PUT", lease, map[string]int64{"fence": fence + 1}, "")), 401, "the token with another body")
	if n, err := f.s.svc.PurgeClaimsForTest(t.Context(), org, f.w.clk.Now().Add(time.Hour), 100); err != nil || n != 1 {
		t.Fatalf("the database holds %d assertions (%v), want only the claim's: the refused request spent none", n, err)
	}
	expect(t, f.serve(f.signedWith(token, "PUT", lease, body, "")), 200, "the same token with the body it was signed for")
	expect(t, f.serve(f.signedWith(token, "PUT", lease, body, "")), 401, "and that token again")
}

// A stream takes no body, and a body that is not known to be empty is refused as one that is not: a GET claim with a body, with a
// body of unknown length, or in chunks is refused before the credential is bound or admitted, and the token is not spent.
func TestAClaimWithABodyOrOfUnknownLengthIsRefusedAndSpendsNothing(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 1).Code)
	target := claimsPath + "?wait=0"
	token := tokenOf(f.request(st, "GET", target, nil))
	for name, shape := range map[string]func(r *http.Request){
		"a body":                   func(r *http.Request) { r.Body, r.ContentLength = io.NopCloser(strings.NewReader("x")), 1 },
		"a body of unknown length": func(r *http.Request) { r.Body, r.ContentLength = io.NopCloser(strings.NewReader("")), -1 },
		"a body in chunks": func(r *http.Request) {
			r.Body, r.ContentLength, r.TransferEncoding = io.NopCloser(strings.NewReader("")), -1, []string{"chunked"}
		},
	} {
		r := f.signedWith(token, "GET", target, nil, "")
		shape(r)
		if got := f.serve(r); got.status != 400 && got.status != 413 {
			t.Errorf("a claim with %s: %d %s", name, got.status, got.body)
		}
	}
	expect(t, f.serve(f.signedWith(token, "GET", target, nil, "")), 200, "the same token with no body, which the refused ones did not spend")
}

// pastTheCutoff is what happens between the verification of a request and its admission, on a server whose clock is ahead: time
// passes the end of the assertion's acceptance, and another server removes the assertion's record.
func (f *apiWorld) pastTheCutoff(other *server, stage string) func(string) {
	org := f.scope.Organization().ID()
	return func(at string) {
		if at != stage {
			return
		}
		f.w.clk.Advance(10 * time.Minute)
		if _, err := other.svc.PurgeClaimsForTest(f.t.Context(), org, f.w.clk.Now().Add(time.Hour), 100); err != nil {
			f.t.Error(err)
		}
	}
}

// An assertion that was verified is not admitted after its acceptance ended, though another server removed its record meanwhile: the
// record's absence is no proof it was not admitted. The cutoff is asked again after the record is made and before the transaction
// commits, and a late admission rolls back, leaving no record; on a route that keeps no record it is refused before it is spent.
func TestAnAssertionIsNotAdmittedAfterItsAcceptanceEndedAndItsRecordWasPurged(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	other := f.w.server()
	st, item, fence := f.claimedForBinding()
	lease, body := itemPath("acme", item, "lease"), map[string]int64{"fence": fence}
	req := f.request(st, "PUT", lease, body)
	token := tokenOf(req)
	expect(t, f.serve(req), 200, "the renewal on the first server")
	other.svc.BeforeAdmissionForTest(f.pastTheCutoff(other, "recording"))
	expect(t, f.serveOn(other, f.signedWith(token, "PUT", lease, body, "")), 401, "the renewal sent to another server, whose clock passes the cutoff as it records it")
	other.svc.BeforeAdmissionForTest(nil)
	if n, err := other.svc.PurgeClaimsForTest(t.Context(), f.scope.Organization().ID(), f.w.clk.Now().Add(time.Hour), 100); err != nil || n != 0 {
		t.Errorf("%d records were left by the refused admission (%v), want none", n, err)
	}
}

// The same for a route with no record in the database: the memory of the server is no check of the cutoff, so it is asked of the
// clock before the assertion is spent.
func TestAnAssertionIsNotAdmittedByMemoryAloneAfterItsAcceptanceEnded(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	other := f.w.server()
	st, item, fence := f.claimedForBinding()
	result, fin := itemPath("acme", item, "result"), map[string]any{"fence": fence, "outcome": "succeeded", "code": "ok"}
	token := tokenOf(f.request(st, "PUT", result, fin))
	other.svc.BeforeAdmissionForTest(f.pastTheCutoff(other, "verified"))
	expect(t, f.serveOn(other, f.signedWith(token, "PUT", result, fin, "")), 401, "the finish admitted after its acceptance ended")
	if state := f.s.item(t, f.scope, item); state.State != "leased" {
		t.Errorf("the item is %s after the refused finish", state.State)
	}
}
