package main

import (
	"bytes"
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
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// replica is a replica program of a role server of the Organization acme, made as the real one is: it joins with a code and signs
// each call with its own key.
type replica struct {
	*program
	server uuid.UUID
	joined access.RoleJoined
}

var roleNames int

// joinReplica registers a role server of acme, issues a code, joins a replica to it and, when confirm is set, confirms its
// fingerprint, as Alice does.
func (w *stationWorld) joinReplica(r *running, confirm bool) *replica {
	w.t.Helper()
	roleNames++
	status, body := w.asAlice(r, "POST", "/v1/organizations/acme/role-servers", map[string]string{"role": "devices", "name": fmt.Sprintf("east-%d", roleNames)})
	var srv access.RoleServerView
	if err := json.Unmarshal(body, &srv); status != 201 || err != nil {
		w.t.Fatalf("register the server: %d %s", status, body)
	}
	status, body = w.asAlice(r, "POST", "/v1/organizations/acme/role-servers/"+srv.ID.String()+"/join-codes", map[string]int{"uses": 1})
	var code access.RoleJoinCode
	if err := json.Unmarshal(body, &code); status != 201 || err != nil {
		w.t.Fatalf("issue the code: %d %s", status, body)
	}
	p := newProgram(w.t, w.clk, "acme")
	p.scheme, p.typ = "Role ", "role"
	join := jsonOf(w.t, access.RoleJoin{Code: code.Code, PublicKey: b64(p.pub), Proof: proof("join", code.Code, p.pub, p.key), Role: "devices", Versions: []string{"core 1.0", "devices 1.0"}})
	req, err := http.NewRequestWithContext(w.t.Context(), "POST", r.base+"/v1/role-servers/join", bytes.NewReader(join))
	req.Header.Set("Content-Type", "application/json")
	if err != nil {
		w.t.Fatal(err)
	}
	var joined access.RoleJoined
	p.exchangeRequest(r, req, func(res *http.Response) {
		raw, rerr := io.ReadAll(res.Body)
		if rerr != nil {
			w.t.Fatal(rerr)
		}
		if res.StatusCode != 200 || json.Unmarshal(raw, &joined) != nil {
			w.t.Fatalf("join: %d %s", res.StatusCode, raw)
		}
	})
	p.id, p.org = joined.Replica, srv.ID
	rep := &replica{program: p, server: srv.ID, joined: joined}
	if confirm {
		w.confirmReplica(r, rep)
	}
	return rep
}

func (w *stationWorld) confirmReplica(r *running, rep *replica) {
	w.t.Helper()
	status, body := w.asAlice(r, "POST", "/v1/organizations/acme/role-replicas/"+rep.id.String()+"/confirm", map[string]string{"fingerprint": rep.joined.Fingerprint})
	check(w.t, status, body, 200, "confirm the replica")
}

// rotation makes the token and the proof of a move to a new key, and the key.
func (rep *replica) rotation(path string) (token, proofText string, nextPub ed25519.PublicKey, next ed25519.PrivateKey) {
	rep.t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		rep.t.Fatal(err)
	}
	claims := rep.claims("PUT", path, "", "", jsonOf(rep.t, map[string]any{}))
	claims["new_key"] = b64(pub)
	token = rep.jws(claims)
	return token, stationkey.RoleRotateProof(key, token), pub, key
}

// rotate moves the replica to a new key and returns the status and body of the answer; on success the program signs with the new key.
func (rep *replica) rotate(r *running) (int, []byte) {
	rep.t.Helper()
	const path = "/v1/role/key"
	token, pr, pub, next := rep.rotation(path)
	status, body := rep.send(r, token, "PUT", path, map[string]any{}, "Role-Key-Proof", pr)
	if status == 200 {
		rep.key, rep.pub, rep.version = next, pub, rep.version+1
	}
	return status, body
}

func (rep *replica) self(r *running) (int, []byte) {
	rep.t.Helper()
	return rep.do(r, "GET", "/v1/role/self", nil)
}

func stateOf(t *testing.T, body []byte) access.RoleSelf {
	t.Helper()
	var self access.RoleSelf
	if err := json.Unmarshal(body, &self); err != nil {
		t.Fatalf("read the answer %s: %v", body, err)
	}
	return self
}

// A replica that is confirmed reads itself with a signed call; the answer is its own state and no other replica's.
func TestAReplicaReadsItselfWithASignedCall(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	rep := w.joinReplica(r, true)
	status, body := rep.self(r)
	check(t, status, body, 200, "a confirmed replica reads itself")
	if got := stateOf(t, body); got.Replica != rep.id || got.Server != rep.server || got.State != "active" || got.KeyVersion != 1 || got.Role != "devices" || got.ServerState == "revoked" {
		t.Errorf("the replica reads %+v", got)
	}
	r.stop()
	<-r.done
}

// A request signed for one query, one body or one Idempotency-Key and sent with another is refused before any handler runs; the same
// request sent as it was signed is accepted, so the refusal is the binding and not the route.
func TestAChangedQueryBodyOrIdempotencyKeyIsRefused(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	rep := w.joinReplica(r, true)
	// The body: signed for an empty one, sent with another.
	const path = "/v1/role/key"
	token, pr, _, _ := rep.rotation(path)
	status, body := rep.send(r, token, "PUT", path, map[string]any{"changed": true}, "Role-Key-Proof", pr)
	check(t, status, body, 401, "a rotation with a changed body")
	// The Idempotency-Key.
	token = rep.token("GET", "/v1/role/self", nil, "Idempotency-Key", "retry-aaaa-0001")
	status, body = rep.send(r, token, "GET", "/v1/role/self", nil, "Idempotency-Key", "retry-bbbb-0002")
	check(t, status, body, 401, "a read with a changed key")
	// The query.
	token = rep.token("GET", "/v1/role/self?a=1", nil)
	status, body = rep.send(r, token, "GET", "/v1/role/self?a=2", nil)
	check(t, status, body, 401, "a read with a changed query")
	// What was signed is accepted.
	token = rep.token("GET", "/v1/role/self", nil, "Idempotency-Key", "retry-aaaa-0001")
	status, body = rep.send(r, token, "GET", "/v1/role/self", nil, "Idempotency-Key", "retry-aaaa-0001")
	check(t, status, body, 200, "a read as it was signed")
	r.stop()
	<-r.done
}

// An assertion is accepted once by a server; sent again to the same server it is refused. A rotation, which a repeat would move, is
// accepted once in all: the second server of the cell refuses it too, because the key it was signed for is no longer the replica's.
func TestAnAssertionIsAcceptedOncePerServer(t *testing.T) {
	w, servers := startStations(t, 2)
	a, b := servers[0], servers[1]
	rep := w.joinReplica(a, true)
	token := rep.token("GET", "/v1/role/self", nil)
	status, body := rep.send(a, token, "GET", "/v1/role/self", nil)
	check(t, status, body, 200, "a read")
	status, body = rep.send(a, token, "GET", "/v1/role/self", nil)
	check(t, status, body, 401, "the same read again on the same server")
	status, body = rep.send(b, token, "GET", "/v1/role/self", nil)
	check(t, status, body, 200, "the same read on the other server, which is only a read")
	const path = "/v1/role/key"
	rot, pr, pub, next := rep.rotation(path)
	status, body = rep.send(a, rot, "PUT", path, map[string]any{}, "Role-Key-Proof", pr)
	check(t, status, body, 200, "the rotation")
	status, body = rep.send(b, rot, "PUT", path, map[string]any{}, "Role-Key-Proof", pr)
	check(t, status, body, 401, "the same rotation on the other server")
	rep.key, rep.pub, rep.version = next, pub, 2
	status, body = rep.self(b)
	check(t, status, body, 200, "a read signed with the new key")
	for _, s := range servers {
		s.stop()
		<-s.done
	}
}

// A revoked replica is refused on its next call, on every server of the cell, whatever its assertion's age.
func TestARevokedReplicaIsRefusedOnItsNextCall(t *testing.T) {
	w, servers := startStations(t, 2)
	a, b := servers[0], servers[1]
	rep := w.joinReplica(a, true)
	status, body := rep.self(b)
	check(t, status, body, 200, "a read before the revocation")
	token := rep.token("GET", "/v1/role/self", nil)
	status, body = w.asAlice(a, "POST", "/v1/organizations/acme/role-replicas/"+rep.id.String()+"/revoke", map[string]any{})
	check(t, status, body, 200, "revoke")
	for name, s := range map[string]*running{"first": a, "second": b} {
		status, body = rep.send(s, token, "GET", "/v1/role/self", nil)
		check(t, status, body, 401, "the read signed before the revocation, on the "+name+" server")
		status, body = rep.self(s)
		check(t, status, body, 401, "a read signed after it, on the "+name+" server")
	}
	for _, s := range servers {
		s.stop()
		<-s.done
	}
}

// A replica that is pending may read its own state and nothing else: a rotation is refused as not allowed to it, until a
// person confirms the replica.
func TestAPendingReplicaMayOnlyAskItsOwnState(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	rep := w.joinReplica(r, false)
	status, body := rep.self(r)
	check(t, status, body, 200, "a pending replica reads itself")
	if got := stateOf(t, body); got.State != "pending" {
		t.Errorf("the state is %q", got.State)
	}
	status, body = rep.rotate(r)
	check(t, status, body, 403, "a pending replica's rotation")
	w.confirmReplica(r, rep)
	status, body = rep.rotate(r)
	check(t, status, body, 200, "the same rotation once it is confirmed")
	r.stop()
	<-r.done
}

// ledgerKinds is the entries of acme's ledger of a kind: how many, and the actor of the first.
func (w *stationWorld) ledgerKinds(kind string) (count int, actorKind, via string) {
	w.t.Helper()
	err := wall.InOrg(w.t.Context(), w.scopes["acme"], tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		from, until := records.SearchWindow(time.Now()) // the database records entries at its own time
		rows, err := records.List(ctx, tx, w.scopes["acme"], records.Query{From: from, Until: until, Limit: records.MaxPageSize})
		for _, r := range rows {
			if string(r.Kind) == kind {
				if count == 0 {
					actorKind, via = string(r.Actor.Kind), r.Actor.Via
				}
				count++
			}
		}
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return count, actorKind, via
}

// After a rotation a call signed with the old key is refused, on every server, and the first such use is recorded once, in the name
// of the replica.
func TestAnOldKeyVersionIsRefusedAndRecorded(t *testing.T) {
	w, servers := startStations(t, 2)
	a, b := servers[0], servers[1]
	rep := w.joinReplica(a, true)
	oldKey, oldPub := rep.key, rep.pub
	status, body := rep.rotate(a)
	check(t, status, body, 200, "the rotation")
	if n, _, _ := w.ledgerKinds("access.role_replica.old_key_used"); n != 0 {
		t.Fatalf("a use of the old key was recorded before there was one")
	}
	// A call of the old key issued after the rotation, and past the skew, is not the replica's own.
	w.clk.Advance(3 * time.Minute)
	old := &replica{program: &program{t: t, clk: w.clk, pub: oldPub, key: oldKey, org: rep.org, id: rep.id, version: 1, slug: "acme", scheme: "Role ", typ: "role"}}
	for name, s := range map[string]*running{"first": a, "second": b} {
		status, body = old.self(s)
		check(t, status, body, 401, "a read signed with the old key on the "+name+" server")
	}
	if n, actorKind, via := w.ledgerKinds("access.role_replica.old_key_used"); n != 1 || actorKind != "role" || via != "role" {
		t.Errorf("the use of the old key is recorded %d times, by %q via %q", n, actorKind, via)
	}
	status, body = rep.self(a)
	check(t, status, body, 200, "a read signed with the new key")
	for _, s := range servers {
		s.stop()
		<-s.done
	}
}

// A replica's rotation is in the Organization's ledger in its own name: the ledger holds the role as an actor and as a way in.
func TestTheRoleActorIsInTheLedger(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	rep := w.joinReplica(r, true)
	status, body := rep.rotate(r)
	check(t, status, body, 200, "the rotation")
	if n, actorKind, via := w.ledgerKinds("access.role_replica.key_rotated"); n != 1 || actorKind != "role" || via != "role" {
		t.Errorf("the rotation is recorded %d times, by %q via %q", n, actorKind, via)
	}
	r.stop()
	<-r.done
}

// A key that has ended may still read its replica's state and rotate within the grace of fourteen days after its end; after the grace
// the replica is refused and joins again.
func TestAnExpiredKeyMayOnlyRotateWithinTheGrace(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	within, beyond := w.joinReplica(r, true), w.joinReplica(r, true)
	w.clk.Advance(access.RoleKeyLife + access.RoleRotateGrace/2)
	status, body := within.self(r)
	check(t, status, body, 200, "a read with a key past its end, within the grace")
	status, body = within.rotate(r)
	check(t, status, body, 200, "a rotation within the grace")
	status, body = within.self(r)
	check(t, status, body, 200, "a read with the new key")
	w.clk.Advance(access.RoleRotateGrace)
	status, body = beyond.self(r)
	check(t, status, body, 401, "a read past the grace")
	status, body = beyond.rotate(r)
	check(t, status, body, 401, "a rotation past the grace")
	r.stop()
	<-r.done
}

// A Station's assertion is refused on a replica's route, and a replica's on a Station's, whichever word it is sent under.
func TestAStationAssertionIsRefusedOnARoleRoute(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	st, _ := w.joined(r, "acme")
	rep := w.joinReplica(r, true)
	station := st.token("GET", "/v1/role/self", nil)
	for _, word := range []string{"Station ", "Role "} {
		st.scheme = word
		status, body := st.send(r, station, "GET", "/v1/role/self", nil)
		check(t, status, body, 401, "a Station's assertion on a replica's route as "+strings.TrimSpace(word))
	}
	st.scheme = ""
	target := "/v1/organizations/acme/station-claims?wait=0"
	token := rep.token("GET", target, nil)
	for _, word := range []string{"Station ", "Role "} {
		rep.scheme = word
		status, body := rep.send(r, token, "GET", target, nil)
		check(t, status, body, 401, "a replica's assertion on a Station's route as "+strings.TrimSpace(word))
	}
	rep.scheme = "Role "
	status, body := rep.self(r)
	check(t, status, body, 200, "the replica's own read still works")
	r.stop()
	<-r.done
}

// seenAt is the time stored for a replica, and whether there is one.
func (w *stationWorld) seenAt(replica uuid.UUID) (at time.Time, found bool) {
	w.t.Helper()
	w.mu.Lock()
	ids := w.ids[0]
	w.mu.Unlock()
	at, found, err := ids.RoleSeenAt(w.t.Context(), replica)
	if err != nil {
		w.t.Fatal(err)
	}
	return at, found
}

// The time a replica was seen is stored by its first call and again only when the stored time is a period old, whichever server of the
// cell the call reaches: a second server that has never stored it leaves a recent time as it is.
func TestAReplicasSeenTimeIsStoredAtMostOncePerPeriodAcrossServers(t *testing.T) {
	w, servers := startStations(t, 2)
	a, b := servers[0], servers[1]
	rep := w.joinReplica(a, true)
	if _, found := w.seenAt(rep.id); found {
		t.Fatal("a time was stored before the replica's first call")
	}
	first := w.clk.Now()
	status, body := rep.self(a)
	check(t, status, body, 200, "the first call")
	if at, found := w.seenAt(rep.id); !found || !at.Equal(first) {
		t.Fatalf("after the first call the stored time is %v, %v, want %v", at, found, first)
	}
	w.clk.Advance(30 * time.Second)
	status, body = rep.self(b)
	check(t, status, body, 200, "a call on the other server within the period")
	if at, _ := w.seenAt(rep.id); !at.Equal(first) {
		t.Errorf("a call within the period moved the stored time to %v", at)
	}
	w.clk.Advance(time.Minute)
	status, body = rep.self(b)
	check(t, status, body, 200, "a call on the other server a period later")
	if at, _ := w.seenAt(rep.id); !at.Equal(w.clk.Now()) {
		t.Errorf("a call a period later left the stored time at %v, want %v", at, w.clk.Now())
	}
	for _, s := range servers {
		s.stop()
		<-s.done
	}
}

// oldKeyUses is what is counted of the uses of the key a replica left, and whether anything is.
func (w *stationWorld) oldKeyUses(replica uuid.UUID) (access.RoleOldKeyUses, bool) {
	w.t.Helper()
	w.mu.Lock()
	ids := w.ids[0]
	w.mu.Unlock()
	got, found, err := ids.OldKeyUses(w.t.Context(), replica)
	if err != nil {
		w.t.Fatal(err)
	}
	return got, found
}

// the key a replica left, as someone who copied it signs: a program with the old key and the old version.
func (rep *replica) left(w *stationWorld, key ed25519.PrivateKey, pub ed25519.PublicKey) *replica {
	return &replica{program: &program{t: rep.t, clk: w.clk, pub: pub, key: key, org: rep.org, id: rep.id, version: 1, slug: "acme", scheme: "Role ", typ: "role"}}
}

// A rotation sent again, to this server or another, and a call signed just before the rotation are the replica's own and raise no
// alarm; a call of the old key issued after the rotation does, once as an entry, and each later one is counted, at most once a minute,
// so repeated use stays visible and floods nothing.
func TestOnlyACallOfTheOldKeyIssuedAfterTheRotationIsAnAlarm(t *testing.T) {
	w, servers := startStations(t, 2)
	a, b := servers[0], servers[1]
	rep := w.joinReplica(a, true)
	oldKey, oldPub := rep.key, rep.pub
	inFlight := rep.token("GET", "/v1/role/self", nil)
	const path = "/v1/role/key"
	rot, pr, pub, next := rep.rotation(path)
	status, body := rep.send(a, rot, "PUT", path, map[string]any{}, "Role-Key-Proof", pr)
	check(t, status, body, 200, "the rotation")
	rep.key, rep.pub, rep.version = next, pub, 2
	status, body = rep.send(b, rot, "PUT", path, map[string]any{}, "Role-Key-Proof", pr)
	check(t, status, body, 401, "the rotation sent again to the other server")
	status, body = rep.send(a, rot, "PUT", path, map[string]any{}, "Role-Key-Proof", pr)
	check(t, status, body, 401, "the rotation sent again to the same server")
	status, body = rep.send(b, inFlight, "GET", "/v1/role/self", nil)
	check(t, status, body, 401, "a call signed before the rotation")
	if n, _, _ := w.ledgerKinds("access.role_replica.old_key_used"); n != 0 {
		t.Fatalf("%d alarms for calls the replica made itself", n)
	}
	if _, found := w.oldKeyUses(rep.id); found {
		t.Fatal("a use was counted for calls the replica made itself")
	}
	thief := rep.left(w, oldKey, oldPub)
	w.clk.Advance(3 * time.Minute)
	status, body = thief.self(a)
	check(t, status, body, 401, "a call of the old key issued after the rotation")
	if n, _, _ := w.ledgerKinds("access.role_replica.old_key_used"); n != 1 {
		t.Fatalf("%d alarms for the first call of the old key", n)
	}
	if got, found := w.oldKeyUses(rep.id); !found || got.Uses != 1 || got.KeyVersion != 1 {
		t.Fatalf("the count after the first use is %+v, %v", got, found)
	}
	w.clk.Advance(10 * time.Second)
	status, body = thief.self(b)
	check(t, status, body, 401, "a second call of the old key within the minute")
	if got, _ := w.oldKeyUses(rep.id); got.Uses != 1 {
		t.Errorf("a second use within the minute was counted: %+v", got)
	}
	w.clk.Advance(time.Minute)
	status, body = thief.self(b)
	check(t, status, body, 401, "a call of the old key a minute later")
	if got, _ := w.oldKeyUses(rep.id); got.Uses != 2 || !got.LastUsedAt.Equal(w.clk.Now()) {
		t.Errorf("the count a minute later is %+v, want 2 uses last at %v", got, w.clk.Now())
	}
	if n, _, _ := w.ledgerKinds("access.role_replica.old_key_used"); n != 1 {
		t.Errorf("%d alarms in the ledger after repeated use, want the first only", n)
	}
	status, body = rep.self(a)
	check(t, status, body, 200, "the replica, still on its new key")
	for _, s := range servers {
		s.stop()
		<-s.done
	}
}

// A key two rotations old turning up is an alarm too: the replica no longer holds a key of that version, so its signature cannot be
// checked, but the call is refused and counted, at most once a minute, as the call of the key it just left is.
func TestAKeyTwoRotationsOldIsCounted(t *testing.T) {
	w, servers := startStations(t, 1)
	a := servers[0]
	rep := w.joinReplica(a, true)
	oldKey, oldPub := rep.key, rep.pub
	const path = "/v1/role/key"
	for next := 2; next <= 3; next++ {
		rot, pr, pub, nk := rep.rotation(path)
		status, body := rep.send(a, rot, "PUT", path, map[string]any{}, "Role-Key-Proof", pr)
		check(t, status, body, 200, "a rotation")
		rep.key, rep.pub, rep.version = nk, pub, next
		w.clk.Advance(3 * time.Minute)
	}
	thief := rep.left(w, oldKey, oldPub)
	status, body := thief.self(a)
	check(t, status, body, 401, "a call of a key two rotations old")
	if got, found := w.oldKeyUses(rep.id); !found || got.Uses != 1 || got.KeyVersion != 1 {
		t.Fatalf("the count after a key two rotations old was presented: %+v, %v", got, found)
	}
	status, body = thief.self(a)
	check(t, status, body, 401, "a second call within the minute")
	if got, _ := w.oldKeyUses(rep.id); got.Uses != 1 {
		t.Errorf("a second use within the minute was counted: %+v", got)
	}
	servers[0].stop()
	<-servers[0].done
}

// The time a replica was seen is stored by a call that was authenticated and whose body is the one it was signed for, and by no
// other: a call refused for its body leaves nothing.
func TestARefusedCallLeavesNoSeenTime(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	rep := w.joinReplica(r, true)
	const path = "/v1/role/key"
	token, pr, _, _ := rep.rotation(path)
	status, body := rep.send(r, token, "PUT", path, map[string]any{"changed": true}, "Role-Key-Proof", pr)
	check(t, status, body, 401, "a rotation with a changed body")
	if _, found := w.seenAt(rep.id); found {
		t.Error("a call refused for its body stored the time the replica was seen")
	}
	status, body = rep.self(r)
	check(t, status, body, 200, "a call as it was signed")
	if _, found := w.seenAt(rep.id); !found {
		t.Error("an accepted call stored no time")
	}
	r.stop()
	<-r.done
}

// An assertion of one kind is refused at the routes of the other by its typ claim whatever else it holds: a replica's without it, a
// Station's with it, and a rotation whose proof was made for a Station's rotation.
func TestTheKindOfAnAssertionAndOfARotationProofIsChecked(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	rep := w.joinReplica(r, true)
	rep.typ = ""
	status, body := rep.self(r)
	check(t, status, body, 401, "a replica's assertion with no typ")
	rep.typ = "role"
	status, body = rep.self(r)
	check(t, status, body, 200, "a replica's assertion with its typ")
	st, _ := w.joined(r, "acme")
	if got, _ := st.claim(r, "?wait=0"); got != 200 {
		t.Fatalf("a Station's own claim is %d", got)
	}
	st.typ = "role"
	if got, _ := st.claim(r, "?wait=0"); got != 401 {
		t.Errorf("a Station's assertion that says it is a replica's is %d, want 401", got)
	}
	const path = "/v1/role/key"
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	claims := rep.claims("PUT", path, "", "", jsonOf(t, map[string]any{}))
	claims["new_key"] = b64(pub)
	token := rep.jws(claims)
	status, body = rep.send(r, token, "PUT", path, map[string]any{}, "Role-Key-Proof", stationkey.RotateProof(key, token))
	check(t, status, body, 401, "a rotation proved with the proof of a Station's rotation")
	r.stop()
	<-r.done
}

// Until the installation is told that every instance reads an entry made in a replica's name, a rotation is refused and nothing is
// recorded in a replica's name, and the use of a key a replica left is counted but not entered, by the server that was not told.
func TestAServerNotToldThatInstancesReadReplicaEntriesRecordsNone(t *testing.T) {
	w, servers := startStationsRoles(t, 2, 0, func(i int) bool { return i == 0 }, nil)
	on, off := servers[0], servers[1]
	rep := w.joinReplica(on, true)
	oldKey, oldPub := rep.key, rep.pub
	const path = "/v1/role/key"
	rot, pr, pub, next := rep.rotation(path)
	status, body := rep.send(off, rot, "PUT", path, map[string]any{}, "Role-Key-Proof", pr)
	check(t, status, body, 409, "the rotation on a server that was not told")
	status, body = rep.send(on, rot, "PUT", path, map[string]any{}, "Role-Key-Proof", pr)
	check(t, status, body, 200, "the same rotation on a server that was told")
	rep.key, rep.pub, rep.version = next, pub, 2
	thief := rep.left(w, oldKey, oldPub)
	w.clk.Advance(3 * time.Minute)
	status, body = thief.self(off)
	check(t, status, body, 401, "the old key on the server that was not told")
	if n, _, _ := w.ledgerKinds("access.role_replica.old_key_used"); n != 0 {
		t.Fatalf("%d entries in a replica's name from a server that was not told", n)
	}
	if got, found := w.oldKeyUses(rep.id); !found || got.Uses != 1 {
		t.Fatalf("the use was not counted: %+v, %v", got, found)
	}
	w.clk.Advance(2 * time.Minute)
	status, body = thief.self(on)
	check(t, status, body, 401, "the old key on the server that was told")
	if n, _, _ := w.ledgerKinds("access.role_replica.old_key_used"); n != 1 {
		t.Errorf("%d entries from the server that was told, want 1", n)
	}
	for _, s := range servers {
		s.stop()
		<-s.done
	}
}
