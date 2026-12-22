package access_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// roleRig is an installation with an Organization, the operator who runs the installation and a member of the Organization.
type roleRig struct {
	t      *testing.T
	w      *world
	s      *server
	scope  tenancy.Scope
	org    uuid.UUID
	oper   context.Context
	member context.Context
}

func newRoleRig(t *testing.T) *roleRig {
	t.Helper()
	w := newWorld(t)
	s := w.server()
	scope := s.org("acme")
	return &roleRig{
		t: t, w: w, s: s, scope: scope, org: scope.Organization().ID(),
		oper:   actortest.Operator(t.Context(), uuid.New(), uuid.New()),
		member: actortest.User(t.Context(), uuid.New(), uuid.New()),
	}
}

// caller is the context of whoever acts for the owner: the operator for the platform's servers, a member for an Organization's.
func (r *roleRig) caller(owner uuid.UUID) context.Context {
	if owner == uuid.Nil {
		return r.oper
	}
	return r.member
}

// server registers a pending server of the role with a name, for the owner (the zero id: the platform).
func (r *roleRig) server(owner uuid.UUID, role, name string) access.RoleServer {
	r.t.Helper()
	runBy := access.RunByPlatform
	if owner != uuid.Nil {
		runBy = access.RunByCustomer
	}
	srv, err := r.s.svc.RegisterRoleServer(r.caller(owner), role, name, runBy, owner)
	if err != nil {
		r.t.Fatal(err)
	}
	return srv
}

func (r *roleRig) code(srv access.RoleServer, uses int32) access.RoleJoinCode {
	r.t.Helper()
	c, err := r.s.svc.IssueRoleJoinCode(r.caller(srv.Owner), srv.Owner, srv.ID, uses, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

// roleJoins counts the joins of the tests, so each comes from its own address: the address's tries are not what they test.
var roleJoins atomic.Int64

var devicesVersions = []string{"core 1.0", "devices 1.0"}

func (r *roleRig) joinFrom(address, code string, st *station, role string) (access.RoleJoined, error) {
	r.t.Helper()
	return r.s.svc.JoinRole(r.t.Context(), address, code, stationkey.EncodeKey(st.pub), stationkey.JoinProof(st.key, code), role, devicesVersions)
}

func (r *roleRig) join(code string, st *station, role string) (access.RoleJoined, error) {
	r.t.Helper()
	n := roleJoins.Add(1)
	return r.joinFrom(fmt.Sprintf("198.18.%d.%d", n/250%250, n%250), code, st, role)
}

// joined joins a new replica to the server with a code and fails the test when it is refused.
func (r *roleRig) joined(srv access.RoleServer, code access.RoleJoinCode) access.RoleJoined {
	r.t.Helper()
	j, err := r.join(code.Code, newStationKey(r.t), srv.Role)
	if err != nil {
		r.t.Fatal(err)
	}
	return j
}

// A code joins at most as many replicas as it has uses, across servers of the installation, and each is its own replica.
func TestARoleJoinCodeJoinsAtMostItsUses(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	code := r.code(srv, 2)
	first, second := r.joined(srv, code), r.joined(srv, code)
	if first.Replica == second.Replica || first.Server != srv.ID || first.Role != "devices" {
		t.Fatalf("joined %+v and %+v", first, second)
	}
	if _, err := r.join(code.Code, newStationKey(t), "devices"); err == nil {
		t.Fatal("a third replica joined with a code of two uses")
	}
	other := r.w.server()
	if _, err := other.svc.JoinRole(t.Context(), "198.18.250.1", code.Code, stationkey.EncodeKey(newStationKey(t).pub), "x", "devices", devicesVersions); err == nil {
		t.Fatal("a join with no proof was accepted by a second server")
	}
	replicas, err := r.s.svc.ListRoleReplicas(r.oper, uuid.Nil, srv.ID, uuid.Nil, 10)
	if err != nil || len(replicas) != 2 {
		t.Fatalf("replicas: %d, %v", len(replicas), err)
	}
}

// A code that was voided, or whose life has passed, joins nothing, and the answer is the one of a code that was never issued.
func TestAnExpiredOrVoidedCodeJoinsNothing(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	voided, expiring, kept := r.code(srv, 1), r.code(srv, 1), r.code(srv, 1)
	if err := r.s.svc.VoidRoleJoinCode(r.oper, uuid.Nil, voided.ID); err != nil {
		t.Fatal(err)
	}
	_, never := r.join("lwe_"+strings.Repeat("0", 94), newStationKey(t), "devices")
	if _, err := r.join(voided.Code, newStationKey(t), "devices"); err == nil || !errors.Is(err, never) {
		t.Fatalf("a voided code: %v, want the answer of a code that does not exist: %v", err, never)
	}
	r.w.clk.Advance(access.RoleCodeLife + time.Second)
	for _, c := range []access.RoleJoinCode{expiring, kept} {
		if _, err := r.join(c.Code, newStationKey(t), "devices"); err == nil || !errors.Is(err, never) {
			t.Fatalf("an expired code: %v, want %v", err, never)
		}
	}
	fresh := r.code(srv, 1)
	r.w.clk.Advance(access.RoleCodeLife - time.Second)
	r.joined(srv, fresh)
}

// Whatever is wrong with a join, the answer is the same: a code of another role, a bad text, a wrong secret and a revoked server
// are not told apart.
func TestACodeOfAnotherRoleIsRefusedWithTheSameAnswer(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	revoked := r.server(uuid.Nil, "devices", "west")
	code, revokedCode := r.code(srv, 5), r.code(revoked, 5)
	if _, err := r.s.svc.RevokeRoleServer(r.oper, uuid.Nil, revoked.ID); err != nil {
		t.Fatal(err)
	}
	tampered := code.Code[:len(code.Code)-8] + "ABCDEFGH"
	_, want := r.join(tampered, newStationKey(t), "devices")
	if want == nil {
		t.Fatal("a tampered code was accepted")
	}
	for name, c := range map[string]struct{ code, role string }{
		"a role the code is not for": {code.Code, "git"}, "a role that is no name": {code.Code, "Devices!"},
		"a revoked server": {revokedCode.Code, "devices"}, "a station's code": {"lwj_" + code.Code[4:], "devices"},
	} {
		if _, err := r.join(c.code, newStationKey(t), c.role); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
	}
	if _, err := r.joinFrom("198.18.251.1", code.Code, newStationKey(t), "devices"); err != nil {
		t.Fatalf("the code, which none of those used, joins: %v", err)
	}
}

// A join shows the private key of the key it registers: a proof made with another key, or for another code, is refused, and the
// code's use stays.
func TestAJoinWithoutProofOfTheKeyIsRefused(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	code, other := r.code(srv, 1), r.code(srv, 1)
	thief, owner := newStationKey(t), newStationKey(t)
	for name, proof := range map[string]string{"another key's": stationkey.JoinProof(owner.key, code.Code), "another code's": stationkey.JoinProof(thief.key, other.Code), "none": ""} {
		if _, err := r.s.svc.JoinRole(t.Context(), "198.18.252."+fmt.Sprint(len(name)), code.Code, stationkey.EncodeKey(thief.pub), proof, "devices", devicesVersions); err == nil {
			t.Errorf("a join with %s proof was accepted", name)
		}
	}
	r.joined(srv, code) // the code still has its use
}

// Every replica starts pending, however its server stands, and says so, with the fingerprint of its key.
func TestEveryReplicaStartsPending(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	st := newStationKey(t)
	j, err := r.join(r.code(srv, 1).Code, st, "devices")
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.s.svc.GetRoleReplica(r.oper, uuid.Nil, j.Replica)
	if err != nil {
		t.Fatal(err)
	}
	if j.State != access.RoleReplicaPending || got.State != access.RoleReplicaPending || got.KeyVersion != 1 || got.ConfirmedAt != nil ||
		j.Fingerprint != access.RoleKeyFingerprint(st.pub) || got.Fingerprint != j.Fingerprint || !slices.Equal(got.Versions, devicesVersions) {
		t.Fatalf("joined %+v, stored %+v", j, got)
	}
	if !got.KeyExpiresAt.Equal(r.w.clk.Now().Add(access.RoleKeyLife)) {
		t.Fatalf("the key expires %v", got.KeyExpiresAt)
	}
}

// Only a person's confirmation makes a replica active, and the entry names the person: a member for an Organization's server, the
// operator for the installation's. A confirmation by another kind of caller, or a second one, changes nothing.
func TestOnlyAConfirmationMakesAReplicaActive(t *testing.T) {
	r := newRoleRig(t)
	for _, owner := range []uuid.UUID{uuid.Nil, r.org} {
		r.confirmOne(owner)
	}
	if n := r.w.kinds()[string(access.KindRoleReplicaConfirmed)]; n != 1 {
		t.Errorf("%d confirmations in the trail", n)
	}
	if n := r.w.ledgerKinds(r.scope)[access.KindRoleReplicaConfirmed]; n != 1 {
		t.Errorf("%d confirmations in the ledger", n)
	}
	for _, e := range r.w.ledgerOf(r.scope, access.KindRoleReplicaConfirmed) {
		if e.Actor.Kind != entry.ActorPerson {
			t.Errorf("the confirmation is recorded in the name of %+v", e.Actor)
		}
	}
}

// confirmOne joins a replica to a new server of the owner and confirms it, as the caller who may and as one who may not.
func (r *roleRig) confirmOne(owner uuid.UUID) {
	r.t.Helper()
	srv := r.server(owner, "devices", "east")
	j := r.joined(srv, r.code(srv, 1))
	if got, err := r.s.svc.GetRoleReplica(r.caller(owner), owner, j.Replica); err != nil || got.State != access.RoleReplicaPending {
		r.t.Fatalf("the replica is %s before any confirmation: %v", got.State, err)
	}
	wrong := r.member
	if owner != uuid.Nil {
		wrong = r.oper
	}
	if _, err := r.s.svc.ConfirmRoleReplica(wrong, owner, j.Replica); !errors.Is(err, access.ErrRoleActor) {
		r.t.Fatalf("a confirmation by the wrong kind of caller: %v", err)
	}
	confirmed, err := r.s.svc.ConfirmRoleReplica(r.caller(owner), owner, j.Replica)
	if err != nil {
		r.t.Fatal(err)
	}
	who, _ := entry.ActorFrom(r.caller(owner))
	if confirmed.State != access.RoleReplicaActive || confirmed.ConfirmedAt == nil || confirmed.ConfirmedBy != who.Ref || confirmed.ConfirmedByKind != string(who.Kind) {
		r.t.Fatalf("confirmed: %+v, by %+v", confirmed, who)
	}
	if again, err := r.s.svc.ConfirmRoleReplica(r.caller(owner), owner, j.Replica); err != nil || again.Version != confirmed.Version {
		r.t.Fatalf("a second confirmation: %+v, %v", again, err)
	}
}

// A server that is ready takes a second replica pending, as a server that is not: only a confirmation makes it active (ROLE-3).
func TestASecondReplicaOfAReadyServerIsPendingUntilConfirmed(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	code := r.code(srv, 2)
	first := r.joined(srv, code)
	if _, err := r.s.svc.ConfirmRoleReplica(r.oper, uuid.Nil, first.Replica); err != nil {
		t.Fatal(err)
	}
	if err := r.s.svc.MarkRoleServerReady(r.oper, srv.ID); err != nil {
		t.Fatal(err)
	}
	second := r.joined(srv, code)
	got, err := r.s.svc.GetRoleReplica(r.oper, uuid.Nil, second.Replica)
	if err != nil || got.State != access.RoleReplicaPending {
		t.Fatalf("the second replica of a ready server: %+v, %v", got, err)
	}
	if again, err := r.s.svc.GetRoleServer(r.oper, uuid.Nil, srv.ID); err != nil || again.State != access.RoleServerReady {
		t.Fatalf("the server: %+v, %v", again, err)
	}
	if _, err := r.s.svc.ConfirmRoleReplica(r.oper, uuid.Nil, second.Replica); err != nil {
		t.Fatal(err)
	}
}

// The state tables allow the moves of the design's state table and no other, over every pair of states and one that is none.
func TestTheStateTableAllowsOnlyItsMoves(t *testing.T) {
	servers := []string{access.RoleServerPending, access.RoleServerReady, access.RoleServerRevoked, "", "unreachable"}
	allowedServer := map[[2]string]bool{
		{access.RoleServerPending, access.RoleServerRevoked}: true, {access.RoleServerReady, access.RoleServerRevoked}: true,
	}
	for _, from := range servers {
		for _, to := range servers {
			if got := access.RoleServerMoveAllowed(from, to); got != allowedServer[[2]string{from, to}] {
				t.Errorf("a server %q to %q: %v", from, to, got)
			}
		}
	}
	replicas := []string{access.RoleReplicaPending, access.RoleReplicaActive, access.RoleReplicaRevoked, "", "ready"}
	allowedReplica := map[[2]string]bool{
		{access.RoleReplicaPending, access.RoleReplicaActive}: true, {access.RoleReplicaPending, access.RoleReplicaRevoked}: true,
		{access.RoleReplicaActive, access.RoleReplicaRevoked}: true,
	}
	for _, from := range replicas {
		for _, to := range replicas {
			if got := access.RoleReplicaMoveAllowed(from, to); got != allowedReplica[[2]string{from, to}] {
				t.Errorf("a replica %q to %q: %v", from, to, got)
			}
		}
	}
}

// A revoked replica or a rejected one is never active again, and a pending one that is revoked cannot be confirmed.
func TestARevokedReplicaStaysRevoked(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(r.org, "devices", "east")
	code := r.code(srv, 3)
	rejected, revoked, active := r.joined(srv, code), r.joined(srv, code), r.joined(srv, code)
	if got, err := r.s.svc.RejectRoleReplica(r.member, r.org, rejected.Replica); err != nil || got.State != access.RoleReplicaRevoked || got.RevokeReason != access.RoleRevokedRejected {
		t.Fatalf("reject: %+v, %v", got, err)
	}
	if got, err := r.s.svc.RevokeRoleReplica(r.member, r.org, revoked.Replica); err != nil || got.RevokeReason != access.RoleRevokedByPerson {
		t.Fatalf("revoke: %+v, %v", got, err)
	}
	if _, err := r.s.svc.ConfirmRoleReplica(r.member, r.org, active.Replica); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.svc.RejectRoleReplica(r.member, r.org, active.Replica); !errors.Is(err, access.ErrRoleState) {
		t.Errorf("rejecting an active replica: %v", err)
	}
	for _, id := range []uuid.UUID{rejected.Replica, revoked.Replica} {
		if _, err := r.s.svc.ConfirmRoleReplica(r.member, r.org, id); !errors.Is(err, access.ErrRoleState) {
			t.Errorf("confirming a revoked replica: %v", err)
		}
	}
	// A replay of each revocation has no second effect.
	before := r.w.ledgerKinds(r.scope)
	if _, err := r.s.svc.RevokeRoleReplica(r.member, r.org, revoked.Replica); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.svc.RejectRoleReplica(r.member, r.org, rejected.Replica); err != nil {
		t.Fatal(err)
	}
	if after := r.w.ledgerKinds(r.scope); after[access.KindRoleReplicaRevoked] != before[access.KindRoleReplicaRevoked] || after[access.KindRoleReplicaRejected] != before[access.KindRoleReplicaRejected] {
		t.Errorf("a replayed revocation was recorded again: %v, then %v", before, after)
	}
}

// Revoking a server revokes every replica of it, in one change; it takes no code or replica after, and a second revocation changes
// nothing.
func TestRevokingAServerRevokesEveryReplica(t *testing.T) {
	r := newRoleRig(t)
	for _, owner := range []uuid.UUID{uuid.Nil, r.org} {
		r.revokeOne(owner)
	}
	if n := r.w.kinds()[string(access.KindRoleServerRevoked)]; n != 1 {
		t.Errorf("%d revocations in the trail", n)
	}
	if n := r.w.ledgerKinds(r.scope)[access.KindRoleServerRevoked]; n != 1 {
		t.Errorf("%d revocations in the ledger", n)
	}
}

// revokeOne revokes a server of the owner with a pending and an active replica and checks what follows.
func (r *roleRig) revokeOne(owner uuid.UUID) {
	r.t.Helper()
	srv := r.server(owner, "devices", "east")
	code := r.code(srv, 4)
	pending, active := r.joined(srv, code), r.joined(srv, code)
	if _, err := r.s.svc.ConfirmRoleReplica(r.caller(owner), owner, active.Replica); err != nil {
		r.t.Fatal(err)
	}
	got, err := r.s.svc.RevokeRoleServer(r.caller(owner), owner, srv.ID)
	if err != nil || got.State != access.RoleServerRevoked || got.RevokedAt == nil || got.RevokeReason != access.RoleRevokedByPerson {
		r.t.Fatalf("revoke: %+v, %v", got, err)
	}
	for _, id := range []uuid.UUID{pending.Replica, active.Replica} {
		rep, rerr := r.s.svc.GetRoleReplica(r.caller(owner), owner, id)
		if rerr != nil || rep.State != access.RoleReplicaRevoked || rep.RevokeReason != access.RoleRevokedWithServer {
			r.t.Fatalf("a replica after its server's revocation: %+v, %v", rep, rerr)
		}
	}
	if _, jerr := r.join(code.Code, newStationKey(r.t), "devices"); jerr == nil {
		r.t.Error("a replica joined a revoked server")
	}
	if _, ierr := r.s.svc.IssueRoleJoinCode(r.caller(owner), owner, srv.ID, 1, 0); !errors.Is(ierr, access.ErrRoleState) {
		r.t.Errorf("a code for a revoked server: %v", ierr)
	}
	if again, aerr := r.s.svc.RevokeRoleServer(r.caller(owner), owner, srv.ID); aerr != nil || again.Version != got.Version {
		r.t.Errorf("a second revocation: %+v, %v", again, aerr)
	}
}

// Each address has CodeTriesFree tries of one code and then one each CodeAddressEvery. Another code, or junk, shuts nobody out,
// and a join that succeeds spends nothing, so a pool of Stations behind one address joins.
func TestJoinTriesAreLimitedPerAddress(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	code := r.code(srv, 20)
	const address = "198.18.253.9"
	for range 2 * access.CodeTriesFree {
		if _, err := r.joinFrom(address, "lwe_"+strings.Repeat("1", 94), newStationKey(t), "devices"); err == nil {
			t.Fatal("a join of a code that does not exist was accepted")
		}
	}
	for range access.CodeTriesFree + 2 {
		if _, err := r.joinFrom(address, code.Code, newStationKey(t), "devices"); err != nil {
			t.Fatalf("a good join after junk from the same address: %v", err)
		}
	}
	for range access.CodeTriesFree {
		if _, err := r.joinFrom(address, code.Code, newStationKey(t), "No such role"); err == nil {
			t.Fatal("a join for a role that does not exist was accepted")
		}
	}
	if _, err := r.joinFrom(address, code.Code, newStationKey(t), "devices"); err == nil {
		t.Fatal("a good join from an address that spent its tries was accepted")
	}
	r.w.clk.Advance(access.CodeAddressEvery)
	if _, err := r.joinFrom(address, code.Code, newStationKey(t), "devices"); err != nil {
		t.Fatalf("a try that came back: %v", err)
	}
	if _, err := r.joinFrom("198.18.253.10", code.Code, newStationKey(t), "devices"); err != nil {
		t.Fatalf("another address: %v", err)
	}
}

// A code's text is shown once and nothing in the records holds it: the row keeps a sealed verifier of its secret, which does not
// contain the secret or the text, and no entry in the trail or the ledger carries either.
func TestOnlyTheSealedVerifierIsStored(t *testing.T) {
	r := newRoleRig(t)
	var texts []string
	for _, owner := range []uuid.UUID{uuid.Nil, r.org} {
		srv := r.server(owner, "devices", "east")
		code := r.code(srv, 1)
		texts = append(texts, code.Code)
		secret, ok := access.RoleCodeSecret(code.Code)
		if !ok || len(secret) != 32 {
			t.Fatalf("the code's secret: %d bytes, %v", len(secret), ok)
		}
		sealed, err := r.s.svc.RoleCodeVerifier(t.Context(), code.ID)
		if err != nil || len(sealed) < 62 || sealed[0] != 1 {
			t.Fatalf("the stored verifier: %d bytes, %v", len(sealed), err)
		}
		if strings.Contains(string(sealed), string(secret)) || strings.Contains(string(sealed), code.Code) {
			t.Fatal("the stored verifier holds the code")
		}
		// A verifier copied to the row of another code does not open there: what it opens against is the row it was sealed for.
		r.verifierOpensOnlyAtItsOwnRow(owner, srv, code, sealed)
		r.joined(srv, code)
	}
	for _, text := range texts {
		body := text[len(text)-46 : len(text)-6]
		for _, e := range r.w.trail() {
			if strings.Contains(string(e.Facts), body) {
				t.Errorf("an entry of the trail holds a code: %v", e.Kind)
			}
		}
		for _, e := range r.w.ledger(r.scope) {
			if strings.Contains(string(e.Facts), body) {
				t.Errorf("an entry of the ledger holds a code: %v", e.Kind)
			}
		}
	}
}

// verifierOpensOnlyAtItsOwnRow checks that a code's sealed verifier opens at the row of its code and not at another code's.
func (r *roleRig) verifierOpensOnlyAtItsOwnRow(owner uuid.UUID, srv access.RoleServer, code access.RoleJoinCode, sealed []byte) {
	r.t.Helper()
	if err := r.s.svc.RoleCodeOpens(r.t.Context(), owner, sealed, code.ID); err != nil {
		r.t.Fatalf("the verifier does not open at its own row: %v", err)
	}
	if err := r.s.svc.RoleCodeOpens(r.t.Context(), owner, sealed, r.code(srv, 1).ID); err == nil {
		r.t.Fatal("a verifier copied to another code's row opened")
	}
}

// Every change is recorded where it belongs: in the installation's trail for a platform-run server and in the Organization's ledger
// for its own, and never in both.
func TestEveryEnrollmentChangeIsRecordedWhereItBelongs(t *testing.T) {
	r := newRoleRig(t)
	for _, owner := range []uuid.UUID{uuid.Nil, r.org} {
		srv := r.server(owner, "devices", "east")
		code := r.code(srv, 1)
		other := r.code(srv, 1)
		if err := r.s.svc.VoidRoleJoinCode(r.caller(owner), owner, other.ID); err != nil {
			t.Fatal(err)
		}
		j := r.joined(srv, code)
		if _, err := r.s.svc.ConfirmRoleReplica(r.caller(owner), owner, j.Replica); err != nil {
			t.Fatal(err)
		}
		if _, err := r.s.svc.RevokeRoleReplica(r.caller(owner), owner, j.Replica); err != nil {
			t.Fatal(err)
		}
		again := r.joinedAgain(srv)
		if _, err := r.s.svc.RejectRoleReplica(r.caller(owner), owner, again.Replica); err != nil {
			t.Fatal(err)
		}
		if _, err := r.s.svc.RevokeRoleServer(r.caller(owner), owner, srv.ID); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]int{
		"access.role_server.registered": 1, "access.role_code.issued": 3, "access.role_code.voided": 1, "access.role_replica.joined": 2,
		"access.role_replica.confirmed": 1, "access.role_replica.revoked": 1, "access.role_replica.rejected": 1, "access.role_server.revoked": 1,
	}
	trail := r.w.kinds()
	ledger := r.w.ledgerKinds(r.scope)
	for kind, n := range want {
		if trail[kind] != n || ledger[entry.Kind(kind)] != n {
			t.Errorf("%s: %d in the trail and %d in the ledger, want %d in each, one for each of the two servers", kind, trail[kind], ledger[entry.Kind(kind)], n)
		}
	}
	// What the platform's server wrote is not in the Organization's ledger, and the trail does not hold the Organization's.
	for _, e := range r.w.trail() {
		if strings.HasPrefix(e.Kind, "access.role_") && e.SubjectOrg == r.org {
			t.Errorf("the trail holds an entry about the Organization's server: %s", e.Kind)
		}
	}
}

// joinedAgain joins one more replica to the server with a code of its own.
func (r *roleRig) joinedAgain(srv access.RoleServer) access.RoleJoined {
	r.t.Helper()
	return r.joined(srv, r.code(srv, 1))
}

// The records of another Organization's servers are not found by id: a missing one and another's answer alike, for every read and
// every change.
func TestAServerOfAnotherOwnerIsNotFound(t *testing.T) {
	r := newRoleRig(t)
	mine := r.server(r.org, "devices", "east")
	theirs := r.s.org("globex").Organization().ID()
	other := r.server(theirs, "devices", "east")
	platform := r.server(uuid.Nil, "devices", "east")
	code := r.code(mine, 1)
	j := r.joined(mine, code)
	if _, err := r.s.svc.GetRoleServer(r.member, theirs, mine.ID); !errors.Is(err, access.ErrNotFound) {
		t.Errorf("read: %v", err)
	}
	if _, err := r.s.svc.GetRoleServer(r.member, r.org, uuid.New()); !errors.Is(err, access.ErrNotFound) {
		t.Errorf("read of a missing one: %v", err)
	}
	for name, err := range map[string]error{
		"list replicas": func() error { _, e := r.s.svc.ListRoleReplicas(r.member, theirs, mine.ID, uuid.Nil, 10); return e }(),
		"get replica":   func() error { _, e := r.s.svc.GetRoleReplica(r.member, theirs, j.Replica); return e }(),
		"confirm":       func() error { _, e := r.s.svc.ConfirmRoleReplica(r.member, theirs, j.Replica); return e }(),
		"reject":        func() error { _, e := r.s.svc.RejectRoleReplica(r.member, theirs, j.Replica); return e }(),
		"revoke":        func() error { _, e := r.s.svc.RevokeRoleReplica(r.member, theirs, j.Replica); return e }(),
		"revoke server": func() error { _, e := r.s.svc.RevokeRoleServer(r.member, theirs, mine.ID); return e }(),
		"issue":         func() error { _, e := r.s.svc.IssueRoleJoinCode(r.member, theirs, mine.ID, 1, 0); return e }(),
		"void":          func() error { return r.s.svc.VoidRoleJoinCode(r.member, theirs, code.ID) }(),
		"platform's":    func() error { _, e := r.s.svc.RevokeRoleServer(r.member, r.org, platform.ID); return e }(),
		"as platform":   func() error { _, e := r.s.svc.RevokeRoleServer(r.oper, uuid.Nil, mine.ID); return e }(),
	} {
		if !errors.Is(err, access.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got, err := r.s.svc.GetRoleReplica(r.member, r.org, j.Replica); err != nil || got.State != access.RoleReplicaPending {
		t.Errorf("the replica after the refused changes: %+v, %v", got, err)
	}
	if list, err := r.s.svc.ListRoleServers(r.member, theirs, uuid.Nil, 10); err != nil || len(list) != 1 || list[0].ID != other.ID {
		t.Errorf("the other Organization's servers: %v, %v", list, err)
	}
}

// Two servers of one role and one owner cannot share a name while neither is revoked; another owner may use it, and the name of a
// revoked server is free.
func TestTwoLiveServersCannotShareAName(t *testing.T) {
	r := newRoleRig(t)
	first := r.server(r.org, "devices", "east")
	if _, err := r.s.svc.RegisterRoleServer(r.member, "devices", "east", access.RunByCustomer, r.org); !errors.Is(err, access.ErrRoleExists) {
		t.Fatalf("a second server of the name: %v", err)
	}
	r.server(r.org, "git", "east")
	r.server(uuid.Nil, "devices", "east")
	if _, err := r.s.svc.RevokeRoleServer(r.member, r.org, first.ID); err != nil {
		t.Fatal(err)
	}
	r.server(r.org, "devices", "east")
	for name, c := range map[string]struct {
		role, name, runBy string
		owner             uuid.UUID
	}{
		"a platform server with an owner": {"devices", "x", access.RunByPlatform, r.org}, "a customer server with none": {"devices", "x", access.RunByCustomer, uuid.Nil},
		"a bad role": {"Devices", "x", access.RunByPlatform, uuid.Nil}, "a bad name": {"devices", "", access.RunByPlatform, uuid.Nil}, "an unknown runner": {"devices", "x", "friend", uuid.Nil},
	} {
		if _, err := r.s.svc.RegisterRoleServer(r.oper, c.role, c.name, c.runBy, c.owner); !errors.Is(err, access.ErrRoleRequest) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// What one owner and one server may hold is bounded: servers, replicas and codes each stop at their limit with a refusal in words.
func TestTheRecordsOfRolesAreBounded(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	for i := range access.MaxRoleCodes {
		if _, err := r.s.svc.IssueRoleJoinCode(r.oper, uuid.Nil, srv.ID, 1, 0); err != nil {
			t.Fatalf("code %d: %v", i, err)
		}
	}
	if _, err := r.s.svc.IssueRoleJoinCode(r.oper, uuid.Nil, srv.ID, 1, 0); !errors.Is(err, access.ErrRoleLimit) {
		t.Errorf("a code beyond the limit: %v", err)
	}
	for _, c := range []struct {
		uses int32
		life time.Duration
	}{{0, 0}, {access.MaxRoleCodeUses + 1, 0}, {1, time.Second}, {1, access.MaxRoleCodeLife + time.Second}} {
		if _, err := r.s.svc.IssueRoleJoinCode(r.oper, uuid.Nil, srv.ID, c.uses, c.life); !errors.Is(err, access.ErrRoleRequest) && !errors.Is(err, access.ErrRoleLimit) {
			t.Errorf("uses %d, life %v: %v", c.uses, c.life, err)
		}
	}
	for _, limit := range []int32{0, access.MaxRolePage + 2} {
		if _, err := r.s.svc.ListRoleServers(r.oper, uuid.Nil, uuid.Nil, limit); !errors.Is(err, access.ErrRoleRequest) {
			t.Errorf("a page of %d: %v", limit, err)
		}
	}
}

func TestAServerHoldsNoMoreReplicasThanItMay(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	for range access.MaxRoleReplicas / access.MaxRoleCodes {
		code, err := r.s.svc.IssueRoleJoinCode(r.oper, uuid.Nil, srv.ID, access.MaxRoleCodes, 0)
		if err != nil {
			t.Fatal(err)
		}
		for range access.MaxRoleCodes {
			r.joined(srv, code)
		}
	}
	code, err := r.s.svc.IssueRoleJoinCode(r.oper, uuid.Nil, srv.ID, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.join(code.Code, newStationKey(t), "devices"); err == nil {
		t.Fatal("a replica joined a server that holds as many as it may")
	}
	if replicas, lerr := r.s.svc.ListRoleReplicas(r.oper, uuid.Nil, srv.ID, uuid.Nil, access.MaxRolePage); lerr != nil || len(replicas) != access.MaxRolePage {
		t.Fatalf("a page of replicas: %d, %v", len(replicas), lerr)
	}
	// A revoked replica takes no place: replicas that expired and joined again do not lock the server out.
	replicas, err := r.s.svc.ListRoleReplicas(r.oper, uuid.Nil, srv.ID, uuid.Nil, 1)
	if err != nil || len(replicas) != 1 {
		t.Fatalf("a replica to revoke: %v, %v", replicas, err)
	}
	if _, err = r.s.svc.RevokeRoleReplica(r.oper, uuid.Nil, replicas[0].ID); err != nil {
		t.Fatal(err)
	}
	r.joined(srv, code)
	if _, err = r.join(r.code(srv, 1).Code, newStationKey(t), "devices"); err == nil {
		t.Fatal("a replica joined a server that is full again")
	}
	r.revokedReplicaIsSweptAfterItsTime(srv, replicas[0].ID)
}

// revokedReplicaIsSweptAfterItsTime checks that the sweep removes a revoked replica after it has been revoked for as long as it is
// kept, and not before, and that it removes nothing else: the server's replicas that are not revoked (all older than that) and one
// revoked a short while ago stay.
func (r *roleRig) revokedReplicaIsSweptAfterItsTime(srv access.RoleServer, id uuid.UUID) {
	r.t.Helper()
	t := r.t
	r.confirmPending(srv) // a replica that is not confirmed within a day is removed by the sweep, so those that stay are confirmed first
	r.w.clk.Advance(access.RoleReplicaKept - time.Hour)
	if err := r.s.svc.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, gerr := r.s.svc.GetRoleReplica(r.oper, uuid.Nil, id); gerr != nil || got.State != access.RoleReplicaRevoked {
		t.Fatalf("the revoked replica before its time: %+v, %v", got, gerr)
	}
	all := r.replicasOf(srv)
	var recent uuid.UUID
	for _, rep := range all {
		if rep.State != access.RoleReplicaRevoked {
			recent = rep.ID
			break
		}
	}
	if _, err := r.s.svc.RevokeRoleReplica(r.oper, uuid.Nil, recent); err != nil {
		t.Fatal(err)
	}
	r.w.clk.Advance(2 * time.Hour)
	if err := r.s.svc.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, gerr := r.s.svc.GetRoleReplica(r.oper, uuid.Nil, id); !errors.Is(gerr, access.ErrNotFound) {
		t.Fatalf("the revoked replica after its time: %v", gerr)
	}
	left, revoked := r.replicasOf(srv), 0
	for _, rep := range left {
		if rep.State == access.RoleReplicaRevoked {
			revoked++
			if rep.ID != recent {
				t.Errorf("a revoked replica other than the recent one is left: %v", rep.ID)
			}
		}
	}
	if len(left) != access.MaxRoleReplicas || revoked != 1 {
		t.Fatalf("after the sweep %d replicas are left, %d of them revoked: want %d, the recently revoked one and %d that are not revoked", len(left), revoked, access.MaxRoleReplicas, access.MaxRoleReplicas-1)
	}
}

// confirmPending confirms every pending replica of a platform server.
func (r *roleRig) confirmPending(srv access.RoleServer) {
	r.t.Helper()
	for _, rep := range r.replicasOf(srv) {
		if rep.State == access.RoleReplicaPending {
			if _, err := r.s.svc.ConfirmRoleReplica(r.oper, uuid.Nil, rep.ID); err != nil {
				r.t.Fatal(err)
			}
		}
	}
}

// replicasOf lists every replica of the server, a page at a time.
func (r *roleRig) replicasOf(srv access.RoleServer) []access.RoleReplica {
	r.t.Helper()
	var all []access.RoleReplica
	after := uuid.Nil
	for {
		page, err := r.s.svc.ListRoleReplicas(r.oper, uuid.Nil, srv.ID, after, access.MaxRolePage)
		if err != nil {
			r.t.Fatal(err)
		}
		all = append(all, page...)
		if len(page) < access.MaxRolePage {
			return all
		}
		after = page[len(page)-1].ID
	}
}

// An owner holds at most MaxRoleServersHeld rows of servers, revoked ones included: a loop of registering and revoking is stopped, for
// the platform and for an Organization.
func TestTheRowsOfServersAnOwnerHoldsAreBounded(t *testing.T) {
	r := newRoleRig(t)
	for _, owner := range []uuid.UUID{uuid.Nil, r.org} {
		runBy := access.RunByPlatform
		if owner != uuid.Nil {
			runBy = access.RunByCustomer
		}
		for i := range access.MaxRoleServersHeld {
			srv, err := r.s.svc.RegisterRoleServer(r.caller(owner), "devices", "churn", runBy, owner)
			if err != nil {
				t.Fatalf("server %d: %v", i, err)
			}
			if _, err = r.s.svc.RevokeRoleServer(r.caller(owner), owner, srv.ID); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := r.s.svc.RegisterRoleServer(r.caller(owner), "devices", "churn", runBy, owner); !errors.Is(err, access.ErrRoleLimit) {
			t.Errorf("a server beyond the rows an owner may hold: %v", err)
		}
	}
}

// A server that is revoked takes no place against the owner's limit, the platform's or an Organization's: a revoked one is replaced.
func TestARevokedServerTakesNoPlaceAgainstTheLimit(t *testing.T) {
	r := newRoleRig(t)
	for _, owner := range []uuid.UUID{uuid.Nil, r.org} {
		runBy := access.RunByPlatform
		if owner != uuid.Nil {
			runBy = access.RunByCustomer
		}
		var first access.RoleServer
		for i := range access.MaxRoleServers {
			srv := r.server(owner, "devices", fmt.Sprintf("s%d", i))
			if i == 0 {
				first = srv
			}
		}
		if _, err := r.s.svc.RegisterRoleServer(r.caller(owner), "devices", "one-more", runBy, owner); !errors.Is(err, access.ErrRoleLimit) {
			t.Fatalf("a server beyond the limit: %v", err)
		}
		if _, err := r.s.svc.RevokeRoleServer(r.caller(owner), owner, first.ID); err != nil {
			t.Fatal(err)
		}
		r.server(owner, "devices", "replacement")
		if _, err := r.s.svc.RegisterRoleServer(r.caller(owner), "devices", "one-more", runBy, owner); !errors.Is(err, access.ErrRoleLimit) {
			t.Fatalf("a server beyond the limit again: %v", err)
		}
	}
}

// The limit on codes counts the codes that can still join: a used up, voided or expired code takes no place. The rows a server holds
// are bounded too, and the sweep frees them.
func TestOnlyTheCodesThatCanStillJoinCountAgainstTheLimit(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	codes := make([]access.RoleJoinCode, access.MaxRoleCodes)
	for i := range codes {
		codes[i] = r.code(srv, 1)
	}
	issue := func() error { _, err := r.s.svc.IssueRoleJoinCode(r.oper, uuid.Nil, srv.ID, 1, 0); return err }
	if err := issue(); !errors.Is(err, access.ErrRoleLimit) {
		t.Fatalf("a code beyond the limit: %v", err)
	}
	r.joined(srv, codes[0])
	if err := issue(); err != nil {
		t.Fatalf("after a code was used up: %v", err)
	}
	if err := issue(); !errors.Is(err, access.ErrRoleLimit) {
		t.Fatalf("a code beyond the limit again: %v", err)
	}
	if err := r.s.svc.VoidRoleJoinCode(r.oper, uuid.Nil, codes[1].ID); err != nil {
		t.Fatal(err)
	}
	if err := issue(); err != nil {
		t.Fatalf("after a code was voided: %v", err)
	}
	r.w.clk.Advance(access.RoleCodeLife + time.Second)
	if live, err := r.s.svc.RoleCodesLiveOf(t.Context(), srv.ID); err != nil || live != 0 {
		t.Fatalf("%d codes can still join after their life: %v", live, err)
	}
	for range access.MaxRoleCodes {
		if err := issue(); err != nil {
			t.Fatalf("after the codes expired: %v", err)
		}
	}
	if held, err := r.s.svc.RoleCodesOf(t.Context(), srv.ID); err != nil || held != 2*access.MaxRoleCodes+2 {
		t.Fatalf("%d rows held: %v", held, err)
	}
}

// A server holds at most MaxRoleCodesHeld rows of codes, voided and used up ones included, until the sweep removes them.
func TestTheRowsOfCodesAServerHoldsAreBounded(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	for i := range access.MaxRoleCodesHeld {
		c, err := r.s.svc.IssueRoleJoinCode(r.oper, uuid.Nil, srv.ID, 1, 0)
		if err != nil {
			t.Fatalf("code %d: %v", i, err)
		}
		if err = r.s.svc.VoidRoleJoinCode(r.oper, uuid.Nil, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.s.svc.IssueRoleJoinCode(r.oper, uuid.Nil, srv.ID, 1, 0); !errors.Is(err, access.ErrRoleLimit) {
		t.Fatalf("a code beyond the rows a server may hold: %v", err)
	}
	r.w.clk.Advance(access.RoleCodeLife + 25*time.Hour)
	for range 2 {
		if err := r.s.svc.SweepRoleCodes(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.s.svc.IssueRoleJoinCode(r.oper, uuid.Nil, srv.ID, 1, 0); err != nil {
		t.Fatalf("after the sweep: %v", err)
	}
}

// The system acts for the server it hosts in its own process: it issues codes for any server and confirms replicas of a platform's
// server. It never confirms for an Organization (a member compares the fingerprint), and a caller of another kind is refused in words.
func TestTheSystemMayIssueAndConfirmForAPlatformServer(t *testing.T) {
	r := newRoleRig(t)
	system := actortest.Job(t.Context(), "host", uuid.New())
	platform, mine := r.server(uuid.Nil, "devices", "east"), r.server(r.org, "devices", "east")
	code, err := r.s.svc.IssueRoleJoinCode(system, uuid.Nil, platform.ID, 1, 0)
	if err != nil {
		t.Fatalf("the system issues for the platform: %v", err)
	}
	j := r.joined(platform, code)
	got, err := r.s.svc.ConfirmRoleReplica(system, uuid.Nil, j.Replica)
	if err != nil || got.State != access.RoleReplicaActive || got.ConfirmedByKind != string(entry.ActorSystem) {
		t.Fatalf("the system confirms for the platform: %+v, %v", got, err)
	}
	if _, err = r.s.svc.IssueRoleJoinCode(system, r.org, mine.ID, 1, 0); !errors.Is(err, access.ErrRoleActor) {
		t.Fatalf("the system issues for an Organization: %v", err)
	}
	own := r.joined(mine, r.code(mine, 1))
	if _, err = r.s.svc.ConfirmRoleReplica(system, r.org, own.Replica); !errors.Is(err, access.ErrRoleActor) {
		t.Fatalf("the system confirms for an Organization: %v", err)
	}
	for name, who := range map[string]context.Context{"a station": actortest.Station(t.Context(), uuid.New(), "ref", uuid.New())} {
		for _, owner := range []uuid.UUID{uuid.Nil, r.org} {
			srv := platform
			if owner != uuid.Nil {
				srv = mine
			}
			if _, err = r.s.svc.IssueRoleJoinCode(who, owner, srv.ID, 1, 0); !errors.Is(err, access.ErrRoleActor) {
				t.Errorf("%s issues: %v", name, err)
			}
		}
		if _, err = r.s.svc.ConfirmRoleReplica(who, uuid.Nil, j.Replica); !errors.Is(err, access.ErrRoleActor) {
			t.Errorf("%s confirms: %v", name, err)
		}
	}
}

// deleteOrganization begins the deletion of the rig's Organization and runs its erasure to the end.
func (r *roleRig) deleteOrganization() {
	r.t.Helper()
	if _, err := r.w.cell.BeginDeletionAlso(r.t.Context(), r.org, func(ctx context.Context, tx tenancy.Tx, o tenancy.Organization) error {
		return r.s.svc.OrganizationGoneIn(ctx, tx, o.ID())
	}); err != nil {
		r.t.Fatal(err)
	}
	for done := false; !done; {
		var err error
		if done, err = wall.SweepBatches(r.t.Context(), r.w.cell, r.org, 100); err != nil {
			r.t.Fatalf("the sweep: %v", err)
		}
	}
}

// The servers an Organization owns are revoked, with their replicas, when its deletion begins, and their records stay.
func TestADeletedOrganizationsServersAreRevokedAndTheirRecordsStay(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(r.org, "devices", "east")
	other := r.server(r.org, "git", "east")
	j := r.joined(srv, r.code(srv, 1))
	if _, err := r.s.svc.ConfirmRoleReplica(r.member, r.org, j.Replica); err != nil {
		t.Fatal(err)
	}
	platform := r.server(uuid.Nil, "devices", "east")
	r.deleteOrganization()
	for _, id := range []uuid.UUID{srv.ID, other.ID} {
		got, gerr := r.s.svc.GetRoleServer(r.oper, r.org, id)
		if gerr != nil || got.State != access.RoleServerRevoked || got.RevokeReason != access.RoleRevokedWithOrg || got.Owner != r.org {
			t.Fatalf("a server of the deleted Organization: %+v, %v", got, gerr)
		}
	}
	rep, err := r.s.svc.GetRoleReplica(r.oper, r.org, j.Replica)
	if err != nil || rep.State != access.RoleReplicaRevoked || rep.RevokeReason != access.RoleRevokedWithOrg {
		t.Fatalf("the replica: %+v, %v", rep, err)
	}
	if got, perr := r.s.svc.GetRoleServer(r.oper, uuid.Nil, platform.ID); perr != nil || got.State != access.RoleServerPending {
		t.Fatalf("the platform's server: %+v, %v", got, perr)
	}
	if _, err = r.s.svc.RegisterRoleServer(r.member, "devices", "west", access.RunByCustomer, r.org); err == nil {
		t.Fatal("a server was registered for an Organization that is being deleted")
	}
}

// Two servers make the same change at once: a join takes the code's use under its row lock, so the uses are never exceeded, and
// two confirmations of one replica record once.
func TestTheCodesUsesAreNeverExceededByJoinsAtOnce(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	code := r.code(srv, 3)
	const tries = 12
	results := make(chan error, tries)
	servers := []*server{r.s, r.w.server(), r.w.server()}
	for i := range tries {
		st := newStationKey(t)
		go func() {
			_, err := servers[i%len(servers)].svc.JoinRole(t.Context(), fmt.Sprintf("198.18.254.%d", i), code.Code, stationkey.EncodeKey(st.pub), stationkey.JoinProof(st.key, code.Code), "devices", devicesVersions)
			results <- err
		}()
	}
	joined := 0
	for range tries {
		if err := <-results; err == nil {
			joined++
		}
	}
	replicas, err := r.s.svc.ListRoleReplicas(r.oper, uuid.Nil, srv.ID, uuid.Nil, 50)
	if err != nil || joined != 3 || len(replicas) != 3 {
		t.Fatalf("%d joins succeeded and %d replicas were made, want 3 each: %v", joined, len(replicas), err)
	}
}

// A join takes the same public key only once, whatever code it comes with.
func TestAPublicKeyEnrollsOneReplica(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	st := newStationKey(t)
	code := r.code(srv, 5)
	if _, err := r.join(code.Code, st, "devices"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.join(code.Code, st, "devices"); err == nil {
		t.Fatal("one key enrolled two replicas")
	}
	if got, err := r.s.svc.ListRoleReplicas(r.oper, uuid.Nil, srv.ID, uuid.Nil, 10); err != nil || len(got) != 1 {
		t.Fatalf("%d replicas, %v", len(got), err)
	}
	// The use a refused join would have taken stays: only the first join used the code.
	for range 4 {
		r.joined(srv, code)
	}
	// One key does not enroll on two servers either, of the platform or of an Organization, and the refused join took no use.
	other, mine := r.server(uuid.Nil, "devices", "west"), r.server(r.org, "devices", "east")
	shared := newStationKey(t)
	otherCode, mineCode := r.code(other, 1), r.code(mine, 1)
	if _, err := r.join(r.code(srv, 1).Code, shared, "devices"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]access.RoleJoinCode{"a second platform server": otherCode, "an Organization's server": mineCode} {
		if _, err := r.join(c.Code, shared, "devices"); err == nil {
			t.Errorf("one key enrolled on %s", name)
		}
	}
	for _, srv := range []access.RoleServer{other, mine} {
		if got, err := r.s.svc.ListRoleReplicas(r.caller(srv.Owner), srv.Owner, srv.ID, uuid.Nil, 10); err != nil || len(got) != 0 {
			t.Errorf("%d replicas on a server a refused join came to: %v", len(got), err)
		}
	}
	r.joined(other, otherCode)
}

// The versions a replica advertises are one to eight, each a name and a major and a minor number, and none twice.
func TestTheVersionsAReplicaAdvertisesAreChecked(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	code := r.code(srv, 5)
	for name, versions := range map[string][]string{
		"none": nil, "a name alone": {"core"}, "no minor number": {"core 1"}, "a twice": {"core 1.0", "core 1.0"}, "nine": {"a 1.0", "b 1.0", "c 1.0", "d 1.0", "e 1.0", "f 1.0", "g 1.0", "h 1.0", "i 1.0"},
	} {
		st := newStationKey(t)
		if _, err := r.s.svc.JoinRole(t.Context(), "198.18.249."+fmt.Sprint(len(name)), code.Code, stationkey.EncodeKey(st.pub), stationkey.JoinProof(st.key, code.Code), "devices", versions); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	r.joined(srv, code)
}

// A role's code carries its own prefix, so no text of one credential is read as the other's.
func TestARoleCodeIsNotAStationCode(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	code := r.code(srv, 1)
	if !strings.HasPrefix(code.Code, access.PrefixRoleJoin) || access.PrefixRoleJoin != "lwe_" || len(code.Code) != 4+88+6 {
		t.Fatalf("the code's text: %q", code.Code)
	}
	st := newStationKey(t)
	if _, err := r.s.svc.Join(t.Context(), "198.18.248.1", code.Code, stationkey.EncodeKey(st.pub), stationkey.JoinProof(st.key, code.Code)); err == nil {
		t.Fatal("a Station joined with a role's code")
	}
	pool, stationCode := r.s.poolAndCode(t, r.scope, "builders", nil, 1)
	_ = pool
	if _, err := r.join(stationCode.Code, newStationKey(t), "devices"); err == nil {
		t.Fatal("a replica joined with a Station's code")
	}
}

// The fingerprint of a key is stable, groups the first 16 bytes of the SHA-256 of the key by four hexadecimal digits, and differs
// between keys.
func TestTheFingerprintOfAKeyIsStableAndShort(t *testing.T) {
	a, b := newStationKey(t), newStationKey(t)
	fa := access.RoleKeyFingerprint(a.pub)
	if fa != access.RoleKeyFingerprint(a.pub) || fa == access.RoleKeyFingerprint(b.pub) || len(fa) != 39 || strings.Count(fa, "-") != 7 {
		t.Fatalf("fingerprints %q and %q", fa, access.RoleKeyFingerprint(b.pub))
	}
}

// The sweep removes the codes that expired a day ago, and no other.
func TestTheSweepRemovesOnlyOldExpiredCodes(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	r.code(srv, 1)
	r.w.clk.Advance(access.RoleCodeLife + time.Hour)
	if err := r.s.svc.SweepRoleCodes(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n, err := r.s.svc.RoleCodesOf(t.Context(), srv.ID); err != nil || n != 1 {
		t.Fatalf("%d codes after an hour: an expired code is kept a day: %v", n, err)
	}
	r.w.clk.Advance(24 * time.Hour)
	if err := r.s.svc.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n, err := r.s.svc.RoleCodesOf(t.Context(), srv.ID); err != nil || n != 0 {
		t.Fatalf("%d codes after the day: %v", n, err)
	}
}

// Revoking and refusing what a server holds is for the owner's own kinds of caller: an operator or the system for the platform's
// servers, a person, a service or an agent of the Organization for its own. Any other kind is refused in words, and nothing changes.
func TestOnlyTheOwnersKindsMayRevokeOrRefuse(t *testing.T) {
	r := newRoleRig(t)
	station := actortest.Station(t.Context(), uuid.New(), "ref", uuid.New())
	system := actortest.Job(t.Context(), "host", uuid.New())
	for i, c := range []struct {
		name  string
		owner uuid.UUID
		who   context.Context
	}{
		{"a station on the platform's", uuid.Nil, station}, {"a person on the platform's", uuid.Nil, r.member},
		{"a station on an Organization's", r.org, station}, {"an operator on an Organization's", r.org, r.oper}, {"the system on an Organization's", r.org, system},
	} {
		srv := r.server(c.owner, "devices", fmt.Sprintf("east%d", i))
		j := r.joined(srv, r.code(srv, 1))
		if _, err := r.s.svc.RevokeRoleReplica(c.who, c.owner, j.Replica); !errors.Is(err, access.ErrRoleActor) {
			t.Errorf("%s revokes a replica: %v", c.name, err)
		}
		if _, err := r.s.svc.RejectRoleReplica(c.who, c.owner, j.Replica); !errors.Is(err, access.ErrRoleActor) {
			t.Errorf("%s refuses a replica: %v", c.name, err)
		}
		if _, err := r.s.svc.RevokeRoleServer(c.who, c.owner, srv.ID); !errors.Is(err, access.ErrRoleActor) {
			t.Errorf("%s revokes a server: %v", c.name, err)
		}
		if got, err := r.s.svc.GetRoleReplica(r.caller(c.owner), c.owner, j.Replica); err != nil || got.State != access.RoleReplicaPending {
			t.Errorf("%s: the replica after the refusals: %+v, %v", c.name, got, err)
		}
	}
	// The kinds that may do it, may.
	srv := r.server(uuid.Nil, "devices", "west")
	j := r.joined(srv, r.code(srv, 1))
	if _, err := r.s.svc.RevokeRoleReplica(system, uuid.Nil, j.Replica); err != nil {
		t.Errorf("the system revokes a platform replica: %v", err)
	}
}

// Every refusal of the tenancy part to open an Organization for its state is folded into the refusal a join gives for a code that is
// not there, so a join never answers with the state of an Organization; a failure of the database is not folded.
func TestEveryStateOfAnOrganizationIsFoldedIntoTheJoinRefusal(t *testing.T) {
	for _, err := range []error{tenancy.ErrSuspended, tenancy.ErrInvalidState, tenancy.ErrNotHere, tenancy.ErrWrongOrganization, tenancy.ErrGone, tenancy.ErrNotFound, tenancy.ErrNoScope, fmt.Errorf("wrapped: %w", tenancy.ErrSuspended)} {
		if !access.IsTenancyState(err) {
			t.Errorf("%v is not folded", err)
		}
	}
	if access.IsTenancyState(errors.New("the database is down")) || access.IsTenancyState(tenancy.ErrConflict) {
		t.Error("a failure that is not a state of an Organization is folded")
	}
}

// Issuing and voiding a join code are for the owner's own kinds of caller, as revoking is: an operator or the system for the platform's
// servers, a person, a service or an agent of the Organization for its own. Another kind is refused in words and nothing is issued or
// voided.
func TestOnlyTheOwnersKindsMayIssueOrVoid(t *testing.T) {
	r := newRoleRig(t)
	station := actortest.Station(t.Context(), uuid.New(), "ref", uuid.New())
	system := actortest.Job(t.Context(), "host", uuid.New())
	for i, c := range []struct {
		name  string
		owner uuid.UUID
		who   context.Context
	}{
		{"a station on the platform's", uuid.Nil, station}, {"a person on the platform's", uuid.Nil, r.member},
		{"a station on an Organization's", r.org, station}, {"an operator on an Organization's", r.org, r.oper}, {"the system on an Organization's", r.org, system},
	} {
		srv := r.server(c.owner, "devices", fmt.Sprintf("east%d", i))
		code := r.code(srv, 1)
		if _, err := r.s.svc.IssueRoleJoinCode(c.who, c.owner, srv.ID, 1, 0); !errors.Is(err, access.ErrRoleActor) {
			t.Errorf("%s issues a code: %v", c.name, err)
		}
		if err := r.s.svc.VoidRoleJoinCode(c.who, c.owner, code.ID); !errors.Is(err, access.ErrRoleActor) {
			t.Errorf("%s voids a code: %v", c.name, err)
		}
		if n, err := r.s.svc.RoleCodesOf(t.Context(), srv.ID); err != nil || n != 1 {
			t.Errorf("%s: %d codes after the refusals: %v", c.name, n, err)
		}
		if _, err := r.join(code.Code, newStationKey(t), "devices"); err != nil {
			t.Errorf("%s: the code was voided: %v", c.name, err)
		}
	}
	srv := r.server(uuid.Nil, "devices", "west")
	if _, err := r.s.svc.IssueRoleJoinCode(system, uuid.Nil, srv.ID, 1, 0); err != nil {
		t.Errorf("the system issues a platform code: %v", err)
	}
}

// One code lets at most as many replicas join as a server may hold, so a code that leaks is no more than the server's own limit.
func TestACodeLetsNoMoreReplicasJoinThanAServerHolds(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	if access.MaxRoleCodeUses != access.MaxRoleReplicas || access.MaxRoleReplicas != 256 {
		t.Fatalf("a code's uses are at most %d, a server's replicas %d", access.MaxRoleCodeUses, access.MaxRoleReplicas)
	}
	if _, err := r.s.svc.IssueRoleJoinCode(r.oper, uuid.Nil, srv.ID, access.MaxRoleReplicas+1, 0); !errors.Is(err, access.ErrRoleRequest) {
		t.Errorf("a code of %d uses: %v", access.MaxRoleReplicas+1, err)
	}
	if _, err := r.s.svc.IssueRoleJoinCode(r.oper, uuid.Nil, srv.ID, access.MaxRoleReplicas, 0); err != nil {
		t.Errorf("a code of %d uses: %v", access.MaxRoleReplicas, err)
	}
}

// Refusing every pending replica is one step with one entry that says how many: the active replicas stay, a second call changes and
// records nothing, and only the owner's own kinds of caller may make it, for its own servers.
func TestEveryPendingReplicaIsRefusedInOneStepAndOneEntry(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(r.org, "devices", "east")
	code := r.code(srv, 4)
	kept := r.joined(srv, code)
	for range 3 {
		r.joined(srv, code)
	}
	if _, err := r.s.svc.ConfirmRoleReplica(r.member, r.org, kept.Replica); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.svc.RejectPendingRoleReplicas(r.oper, r.org, srv.ID); !errors.Is(err, access.ErrRoleActor) {
		t.Errorf("an operator refuses an Organization's pending replicas: %v", err)
	}
	if _, err := r.s.svc.RejectPendingRoleReplicas(r.member, uuid.Nil, srv.ID); !errors.Is(err, access.ErrRoleActor) {
		t.Errorf("a person refuses the platform's pending replicas: %v", err)
	}
	if _, err := r.s.svc.RejectPendingRoleReplicas(r.member, r.org, uuid.New()); !errors.Is(err, access.ErrNotFound) {
		t.Errorf("a server that is not there: %v", err)
	}
	n, err := r.s.svc.RejectPendingRoleReplicas(r.member, r.org, srv.ID)
	if err != nil || n != 3 {
		t.Fatalf("refused %d, %v, want 3", n, err)
	}
	r.expectOnlyActive(srv, kept.Replica)
	if n, err = r.s.svc.RejectPendingRoleReplicas(r.member, r.org, srv.ID); err != nil || n != 0 {
		t.Errorf("a second call refused %d, %v", n, err)
	}
	entries := r.w.ledgerOf(r.scope, access.KindRolePendingRejected)
	if len(entries) != 1 {
		t.Fatalf("%d entries for the refusals, want one", len(entries))
	}
	if !strings.Contains(string(entries[0].Facts), `"replicas":3`) {
		t.Errorf("the entry's facts are %s, want 3 replicas", entries[0].Facts)
	}
}

// expectOnlyActive checks that the Organization's server holds four replicas, and that all but the one given are revoked.
func (r *roleRig) expectOnlyActive(srv access.RoleServer, active uuid.UUID) {
	r.t.Helper()
	t := r.t
	reps, lerr := r.s.svc.ListRoleReplicas(r.member, r.org, srv.ID, uuid.Nil, access.MaxRolePage)
	if lerr != nil || len(reps) != 4 {
		t.Fatalf("the replicas: %d, %v", len(reps), lerr)
	}
	for _, rep := range reps {
		want := access.RoleReplicaRevoked
		if rep.ID == active {
			want = access.RoleReplicaActive
		}
		if rep.State != want {
			t.Errorf("replica %v is %s, want %s", rep.ID, rep.State, want)
		}
	}
}

// A replica that is not confirmed within a day is refused a confirmation, takes no place of a server's, and is removed by the sweep;
// one that was confirmed stays, however old.
func TestAReplicaNotConfirmedInADayIsRefusedAndSwept(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	code := r.code(srv, 3)
	late, kept, fresh := r.joined(srv, code), r.joined(srv, code), access.RoleJoined{}
	if _, err := r.s.svc.ConfirmRoleReplica(r.oper, uuid.Nil, kept.Replica); err != nil {
		t.Fatal(err)
	}
	r.w.clk.Advance(access.RolePendingLife - time.Minute)
	if err := r.s.svc.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, err := r.s.svc.GetRoleReplica(r.oper, uuid.Nil, late.Replica); err != nil || got.State != access.RoleReplicaPending {
		t.Fatalf("the replica before its day: %+v, %v", got, err)
	}
	r.w.clk.Advance(2 * time.Minute)
	if _, err := r.s.svc.ConfirmRoleReplica(r.oper, uuid.Nil, late.Replica); !errors.Is(err, access.ErrRoleState) {
		t.Errorf("a confirmation after the day: %v", err)
	}
	fresh = r.joined(srv, r.code(srv, 1))
	if err := r.s.svc.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.svc.GetRoleReplica(r.oper, uuid.Nil, late.Replica); !errors.Is(err, access.ErrNotFound) {
		t.Errorf("the replica after the sweep: %v", err)
	}
	for name, id := range map[string]uuid.UUID{"a confirmed one": kept.Replica, "one that joined a moment ago": fresh.Replica} {
		if _, err := r.s.svc.GetRoleReplica(r.oper, uuid.Nil, id); err != nil {
			t.Errorf("%s was removed: %v", name, err)
		}
	}
}

// A pending replica that waited more than a day takes no place of a server's, so a server that a leaked code filled with replicas that
// nobody confirmed is open again without waiting for the sweep.
func TestAnExpiredPendingReplicaTakesNoPlace(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	for range access.MaxRoleReplicas / access.MaxRoleCodes {
		code := r.code(srv, access.MaxRoleCodes)
		for range access.MaxRoleCodes {
			r.joined(srv, code)
		}
	}
	code := r.code(srv, 1)
	if _, err := r.join(code.Code, newStationKey(t), "devices"); err == nil {
		t.Fatal("a replica joined a server that holds as many as it may")
	}
	r.w.clk.Advance(access.RolePendingLife + time.Minute)
	code = r.code(srv, 1)
	if _, err := r.join(code.Code, newStationKey(t), "devices"); err != nil {
		t.Fatalf("a replica was refused although every other one waited more than a day: %v", err)
	}
}

// A server that holds as many replicas as it may, and as many more that waited too long and are not swept yet, has its live pending
// replicas refused first by one request to refuse them all: the ones that crowd the batch are the old ones.
func TestRefusingEveryPendingReplicaRefusesTheLiveOnesFirst(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	for range access.MaxRoleReplicas / access.MaxRoleCodes {
		code := r.code(srv, access.MaxRoleCodes)
		for range access.MaxRoleCodes {
			r.joined(srv, code)
		}
	}
	r.w.clk.Advance(access.RolePendingLife + time.Minute)
	live := r.joined(srv, r.code(srv, 1))
	n, err := r.s.svc.RejectPendingRoleReplicas(r.oper, uuid.Nil, srv.ID)
	if err != nil || n != access.MaxRoleReplicas {
		t.Fatalf("refused %d, %v, want %d", n, err, access.MaxRoleReplicas)
	}
	if got, gerr := r.s.svc.GetRoleReplica(r.oper, uuid.Nil, live.Replica); gerr != nil || got.State != access.RoleReplicaRevoked {
		t.Fatalf("the replica that joined a moment ago after the refusal: %+v, %v", got, gerr)
	}
}
