package access_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// rotationOf is the assertion of a replica's move to a new key, and the new key's proof of it, as the replica makes them.
func rotationOf(t *testing.T, st *station, server, replica uuid.UUID, version int32, now time.Time) (token, proof string, next ed25519.PrivateKey) {
	t.Helper()
	pub, next, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	token, err = stationkey.Sign(st.key, stationkey.Claims{
		Issuer: replica.String(), Subject: replica.String(), Organization: server.String(), KeyVersion: version, Audience: "PUT /v1/role/key",
		BodyDigest: stationkey.BodyDigest([]byte("{}")), IssuedAt: now.Unix(), Expires: now.Add(time.Minute).Unix(), ID: uuid.NewString(), NewKey: stationkey.EncodeKey(pub),
	})
	if err != nil {
		t.Fatal(err)
	}
	return token, stationkey.RotateProof(next, token), next
}

// The rotation of a replica of a server the platform runs is in the installation's trail, never in an Organization's ledger, and it
// moves the replica to the new key only when the new key's proof of the assertion is its own and the replica is active.
func TestAPlatformReplicasRotationIsInTheTrailNotTheLedger(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	st := newStationKey(t)
	j, err := r.join(r.code(srv, 1).Code, st, srv.Role)
	if err != nil {
		t.Fatal(err)
	}
	me := api.Principal{ID: j.Replica, Kind: entry.ActorRole, Via: entry.ViaRole, TokenRef: access.RoleKeyRef(j.Replica, 1)}
	token, proof, _ := rotationOf(t, st, srv.ID, j.Replica, 1, r.w.clk.Now())
	if _, err = r.s.svc.RotateRoleKey(r.t.Context(), me, token, proof); !errors.Is(err, access.ErrRoleState) {
		t.Fatalf("a pending replica's rotation: %v", err)
	}
	if _, err = r.s.svc.ConfirmRoleReplica(r.oper, uuid.Nil, j.Replica); err != nil {
		t.Fatal(err)
	}
	other, otherProof, _ := rotationOf(t, newStationKey(t), srv.ID, j.Replica, 1, r.w.clk.Now())
	if _, err = r.s.svc.RotateRoleKey(r.t.Context(), me, token, otherProof); err == nil {
		t.Error("a proof of another assertion moved the replica")
	}
	if _, err = r.s.svc.RotateRoleKey(r.t.Context(), me, other, proof); err == nil {
		t.Error("a proof made for another assertion moved the replica")
	}
	version, err := r.s.svc.RotateRoleKey(r.t.Context(), me, token, proof)
	if err != nil || version != 2 {
		t.Fatalf("the rotation: %d, %v", version, err)
	}
	if _, err = r.s.svc.RotateRoleKey(r.t.Context(), me, token, proof); err == nil {
		t.Error("the same rotation moved the replica twice")
	}
	if n := r.w.kinds()["access.role_replica.key_rotated"]; n != 1 {
		t.Errorf("%d rotations in the trail", n)
	}
	if n := r.w.ledgerKinds(r.scope)[access.KindRoleKeyRotated]; n != 0 {
		t.Errorf("%d rotations in an Organization's ledger", n)
	}
	self, err := r.s.svc.SelfRole(r.t.Context(), me)
	if err != nil || self.KeyVersion != 2 || self.State != "active" || !self.RotateUntil.Equal(self.KeyExpiresAt.Add(access.RoleRotateGrace)) {
		t.Errorf("the replica reads %+v, %v", self, err)
	}
}

// A replica's time is stored at most once a minute by a server, and the memory of the replicas it stored is bounded: past its limit
// it forgets them all, and the next calls store again.
func TestAServerStoresAReplicasSeenTimeOncePerPeriod(t *testing.T) {
	var memory access.RoleSeenMemory
	id, now := uuid.New(), time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC)
	if !memory.Due(id, now) {
		t.Fatal("the first call of a replica is not stored")
	}
	if memory.Due(id, now.Add(30*time.Second)) {
		t.Error("a second call within the period is stored")
	}
	if !memory.Due(id, now.Add(time.Minute)) {
		t.Error("a call a period later is not stored")
	}
	if !memory.Due(id, now.Add(-time.Hour)) {
		t.Error("a call before the last stored time (the clock moved back) is not stored")
	}
	for range access.RoleSeenLimit + 1 {
		memory.Due(uuid.New(), now)
	}
	if memory.Holds() > access.RoleSeenLimit {
		t.Errorf("the memory holds %d replicas, more than %d", memory.Holds(), access.RoleSeenLimit)
	}
}
