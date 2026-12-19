package access_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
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
		Type: stationkey.TypeRole, BodyDigest: stationkey.BodyDigest([]byte("{}")), IssuedAt: now.Unix(), Expires: now.Add(time.Minute).Unix(), ID: uuid.NewString(), NewKey: stationkey.EncodeKey(pub),
	})
	if err != nil {
		t.Fatal(err)
	}
	return token, stationkey.RoleRotateProof(next, token), next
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
// it forgets the replica used least recently, never one in use, so a busy replica is not stored again at once.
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

// A full memory forgets the replica used least recently and keeps the others, whatever the order they came in.
func TestTheSeenMemoryForgetsTheReplicaUsedLeastRecentlyAndNoOther(t *testing.T) {
	var memory access.RoleSeenMemory
	now := time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC)
	busy := uuid.New()
	memory.Due(busy, now)
	others := make([]uuid.UUID, access.RoleSeenLimit-1)
	for i := range others {
		others[i] = uuid.New()
		memory.Due(others[i], now)
	}
	if memory.Due(busy, now.Add(time.Second)) {
		t.Fatal("a replica seen within the period is stored again")
	}
	memory.Due(uuid.New(), now)
	if memory.Due(busy, now.Add(2*time.Second)) {
		t.Error("the memory forgot the replica used a moment ago, and stores it again")
	}
	if !memory.Due(others[0], now.Add(3*time.Second)) {
		t.Error("the memory still holds the replica used least recently")
	}
	if memory.Holds() > access.RoleSeenLimit {
		t.Errorf("the memory holds %d replicas", memory.Holds())
	}
}

// authorized is whether the authorizer lets the replica do an operation that names a permission.
func (r *roleRig) authorized(me api.Principal, operation, permission string) bool {
	r.t.Helper()
	err := r.s.svc.Authorize(r.t.Context(), api.AuthzRequest{Principal: me, OperationID: operation, Method: "GET", Permission: permission})
	if err != nil && !errors.Is(err, api.ErrDenied) {
		r.t.Fatalf("the authorizer failed: %v", err)
	}
	return err == nil
}

// A replica that is pending may read itself and nothing else; one whose key ended within the grace may read itself and rotate; every
// other operation, one that is not in the list of limited ones (a route added for replicas, here an operation id nobody lists), needs
// an active replica with a key within its life.
func TestAReplicaThatIsPendingOrPastItsKeyMayOnlyDoWhatTheListNames(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	j, err := r.join(r.code(srv, 1).Code, newStationKey(t), srv.Role)
	if err != nil {
		t.Fatal(err)
	}
	me := api.Principal{ID: j.Replica, Kind: entry.ActorRole, Via: entry.ViaRole, TokenRef: access.RoleKeyRef(j.Replica, 1)}
	const every, other = "roles.replica", "aNewRoleRoute"
	if got := [3]bool{r.authorized(me, "getRoleSelf", every), r.authorized(me, "rotateRoleKey", every), r.authorized(me, other, every)}; got != [3]bool{true, false, false} {
		t.Errorf("a pending replica may read itself, rotate and call a new route: %v, want [true false false]", got)
	}
	if _, err = r.s.svc.ConfirmRoleReplica(r.oper, uuid.Nil, j.Replica); err != nil {
		t.Fatal(err)
	}
	if got := [3]bool{r.authorized(me, "getRoleSelf", every), r.authorized(me, "rotateRoleKey", every), r.authorized(me, other, every)}; got != [3]bool{true, true, true} {
		t.Errorf("an active replica may read itself, rotate and call a new route: %v", got)
	}
	r.w.clk.Advance(access.RoleKeyLife + time.Hour)
	if got := [3]bool{r.authorized(me, "getRoleSelf", every), r.authorized(me, "rotateRoleKey", every), r.authorized(me, other, every)}; got != [3]bool{true, true, false} {
		t.Errorf("a replica past its key may read itself, rotate and not call a new route: %v", got)
	}
	if r.authorized(me, "getRoleSelf", "installation.read") || r.authorized(me, "getRoleSelf", "") {
		t.Error("a replica passed an operation that names no permission of replicas")
	}
}

// The permission of one kind is for the replicas of that kind of server: a replica of devices does not pass a route of git.
func TestAReplicaOfOneKindDoesNotPassARouteOfAnother(t *testing.T) {
	r := newRoleRig(t)
	srv := r.server(uuid.Nil, "devices", "east")
	j, err := r.join(r.code(srv, 1).Code, newStationKey(t), srv.Role)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.s.svc.ConfirmRoleReplica(r.oper, uuid.Nil, j.Replica); err != nil {
		t.Fatal(err)
	}
	me := api.Principal{ID: j.Replica, Kind: entry.ActorRole, Via: entry.ViaRole, TokenRef: access.RoleKeyRef(j.Replica, 1)}
	if !r.authorized(me, "aDevicesRoute", "roles.replica.devices") {
		t.Error("a replica of devices does not pass a route of devices")
	}
	if r.authorized(me, "aGitRoute", "roles.replica.git") {
		t.Error("a replica of devices passes a route of git")
	}
	if r.authorized(me, "aRoute", "roles.replica.") {
		t.Error("a permission with no kind was passed")
	}
}

// The operations a limited replica may call are the ones the contract marks limited, and no others: a route marked so that the
// server does not list is refused to a limited replica, and a route the server lists that the contract does not mark would be one it
// could not see.
func TestTheLimitedOperationsAreTheOnesTheContractMarks(t *testing.T) {
	doc, err := contract.Merge(api.CoreContract(), access.Fragment())
	if err != nil {
		t.Fatal(err)
	}
	var marked []string
	for _, op := range doc.Operations() {
		if op.Credential == contract.CredentialRole && op.RoleStanding == contract.StandingLimited {
			marked = append(marked, op.ID)
		}
	}
	sort.Strings(marked)
	if !slices.Equal(marked, access.RoleLimitedOperations()) {
		t.Errorf("the contract marks %v limited and the server lists %v", marked, access.RoleLimitedOperations())
	}
}

// The memory of assertion ids is bounded for each principal as well as in all: a principal that fills its share is refused alone, the
// ones that expired are forgotten first, and a memory that is full of ids still accepted refuses everyone and forgets none.
func TestAPrincipalThatFillsItsShareOfTheReplayMemoryIsRefusedAlone(t *testing.T) {
	now := time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC)
	m := access.NewReplayMemory(10, 4)
	for i := range 4 {
		if !m.Take("loud", fmt.Sprint(i), now.Add(time.Hour), now) {
			t.Fatalf("id %d was refused within the share", i)
		}
	}
	if m.Take("loud", "4", now.Add(time.Hour), now) {
		t.Error("a principal past its share was served")
	}
	if !m.Take("quiet", "0", now.Add(time.Hour), now) {
		t.Error("a principal that is not at its share was refused because another is")
	}
	if m.Take("loud", "0", now.Add(time.Hour), now) {
		t.Error("an id that was taken was taken again")
	}
	later := now.Add(2 * time.Hour)
	if !m.Take("loud", "5", later.Add(time.Hour), later) {
		t.Error("a principal whose ids expired was refused")
	}
	full := access.NewReplayMemory(3, 3)
	for i := range 3 {
		full.Take(fmt.Sprint("p", i), "id", now.Add(time.Hour), now)
	}
	if full.Take("another", "id", now.Add(time.Hour), now) {
		t.Error("a memory full of ids that are still accepted took another")
	}
	if full.Take("p0", "id", now.Add(time.Hour), now) {
		t.Error("a full memory forgot an id that is still accepted")
	}
}

// The Stations' assertions and the replicas' are remembered apart: the ids of one kind never use the room of the other.
func TestEachKindOfCredentialHasItsOwnReplayMemory(t *testing.T) {
	w := newWorld(t)
	stations, roles := w.server().svc.ReplayMemories()
	now := time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC)
	if !stations.Take("same", "id", now.Add(time.Hour), now) || !roles.Take("same", "id", now.Add(time.Hour), now) {
		t.Error("an id taken by a Station was refused for a replica, or the reverse")
	}
}
