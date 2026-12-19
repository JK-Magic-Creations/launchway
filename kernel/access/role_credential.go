package access

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/actor"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/roledb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The credential of a role server's replica: an assertion signed with the key it enrolled, in an Authorization header of the scheme
// "Role ". It is built from the same parts as a Station's (stationkey), with the replica for the Station and its server for the
// Organization: the claims name the replica (iss, sub), its server (org), the version of its key, and bind the method, path,
// canonical query, body digest and idempotency key of the one request it is for. It lives one assertion life; the servers of a cell
// accept it once each. A repeat of the one operation that changes anything of the replica's, the rotation, is refused on every
// server by the version of the key it was signed for, which the rotation changes in the database. What the replica is allowed is read
// from the database on every call, so a revocation or a rotation holds from its commit on.
const (
	roleScheme = "Role "
	// RoleRotateGrace is how long after the end of its key a replica may still read its own state and rotate the key: after it, the
	// replica joins again with a new code.
	RoleRotateGrace = 14 * 24 * time.Hour
	// PermissionRoleReplica is the permission of the operations a replica calls: held by replicas of role servers, and by no role.
	PermissionRoleReplica = "roles.replica"
	// KindRoleKeyRotated is the entry of a replica that moved to a new key; KindRoleOldKeyUsed the entry of the first use, after a
	// rotation, of the key the replica left (refused).
	KindRoleKeyRotated entry.Kind = "access.role_replica.key_rotated"
	KindRoleOldKeyUsed entry.Kind = "access.role_replica.old_key_used"
	// roleSeenEvery is how often at most the time a replica was seen is stored, and roleSeenMemory how many replicas this server
	// remembers having stored: past it the memory is dropped whole, and the next calls store again.
	roleSeenEvery  = time.Minute
	roleSeenMemory = 4096
)

// roleSeen remembers when this server last stored the time a replica was seen.
type roleSeen struct {
	mu   sync.Mutex
	last map[uuid.UUID]time.Time
}

// due says whether the time of the replica is to be stored now, and remembers it.
func (r *roleSeen) due(id uuid.UUID, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if last, ok := r.last[id]; ok && now.Sub(last) < roleSeenEvery && !now.Before(last) {
		return false
	}
	if len(r.last) >= roleSeenMemory {
		r.last = map[uuid.UUID]time.Time{}
	}
	if r.last == nil {
		r.last = map[uuid.UUID]time.Time{}
	}
	r.last[id] = now
	return true
}

// roleKeyRef names the key a replica signed with, for the ledger: never the key, a stable id of the replica's key version.
func roleKeyRef(replica uuid.UUID, version int32) uuid.UUID {
	return uuid.NewSHA1(replica, strconv.AppendInt([]byte("role/"), int64(version), 10))
}

// roleAssertion reads the assertion of a replica's request: the Authorization header, "Role " and the token, once.
func roleAssertion(r *http.Request) (string, bool) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return "", false
	}
	token, ok := strings.CutPrefix(values[0], roleScheme)
	return token, ok && token != ""
}

// readRoleCaller reads the replica and its server on every call; found is false when there is none.
func (s *Service) readRoleCaller(ctx context.Context, replica uuid.UUID) (row roledb.GetRoleCallerRow, found bool, err error) {
	err = s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		var gerr error
		row, gerr = roledb.New(tx).GetRoleCaller(ctx, replica)
		if tenancy.IsNoRows(gerr) {
			return nil
		}
		found = gerr == nil
		return gerr
	})
	return row, found, err
}

// authenticateRole turns a replica's signed request into its principal: the assertion verifies under the replica's current key, for
// this request's method, path, canonical query and Idempotency-Key, within its times; the replica and its server are not revoked and
// the replica's key has not been expired longer than the grace. A pending replica is let in too: the routes it may call say what
// it may do. It spends nothing: the binding of the body and the single use are CheckStationBody's, made before any handler runs. A
// call signed with the key the replica left is refused and, the first time after a rotation, recorded. Every refusal is the same
// api.ErrUnauthenticated.
func (s *Service) authenticateRole(ctx context.Context, r *http.Request) (api.Principal, error) {
	token, ok := roleAssertion(r)
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	c, server, replica, err := stationkey.Peek(token)
	if err != nil {
		return api.Principal{}, api.ErrUnauthenticated
	}
	row, found, err := s.readRoleCaller(ctx, replica)
	if err != nil {
		return api.Principal{}, err
	}
	audience, bound := roleRequestBound(r, c)
	if !found || row.ServerID != server || row.State == RoleReplicaRevoked || row.ServerState == RoleServerRevoked || !bound {
		return api.Principal{}, api.ErrUnauthenticated
	}
	now := s.clock.Now()
	switch {
	case c.KeyVersion == row.KeyVersion:
		_, verr := stationkey.Verify(token, ed25519.PublicKey(row.PublicKey), audience, now, s.assertionLimits())
		if verr != nil || !now.Before(row.KeyExpiresAt.Add(RoleRotateGrace)) {
			return api.Principal{}, api.ErrUnauthenticated
		}
	case row.PreviousKeyVersion > 0 && c.KeyVersion == row.PreviousKeyVersion && row.PreviousKeyUsedAt == nil:
		return api.Principal{}, s.refuseOldKey(ctx, row, token, audience, now)
	default:
		return api.Principal{}, api.ErrUnauthenticated
	}
	s.noteRoleSeen(ctx, replica, now)
	return api.Principal{ID: replica, Kind: entry.ActorRole, Via: entry.ViaRole, TokenRef: roleKeyRef(replica, row.KeyVersion)}, nil
}

// roleRequestBound is the audience the request names and whether the assertion was signed for its query and its Idempotency-Key.
func roleRequestBound(r *http.Request, c stationkey.Claims) (audience string, bound bool) {
	audience, queryOK := StationAudience(r)
	idem, idemOK := stationIdempotencyKey(r)
	return audience, queryOK && idemOK && c.BindsKey(idem)
}

// refuseOldKey refuses a call signed with the key the replica left, whatever else it holds, and records the first one after the
// rotation, only when the signature is the old key's own, so no one who does not hold the key can fill the trail.
func (s *Service) refuseOldKey(ctx context.Context, row roledb.GetRoleCallerRow, token, audience string, now time.Time) error {
	if _, err := stationkey.Verify(token, ed25519.PublicKey(row.PreviousPublicKey), audience, now, s.assertionLimits()); err != nil {
		return api.ErrUnauthenticated
	}
	return s.noteOldKeyUse(ctx, row)
}

// noteOldKeyUse records the first use of the key a replica left, and refuses the call. It returns api.ErrUnauthenticated, or an error
// of its own when the record could not be made (the call is then refused as unavailable and tried again).
func (s *Service) noteOldKeyUse(ctx context.Context, row roledb.GetRoleCallerRow) error {
	owner := uuid.Nil
	if row.OwnerOrgID != nil {
		owner = *row.OwnerOrgID
	}
	version := row.PreviousKeyVersion
	ctx = roleActorContext(ctx, row.ID, roleKeyRef(row.ID, version))
	err := s.inRole(ctx, owner, func(ctx context.Context, rt roleTx) ([]roleEntry, error) {
		n, err := roledb.New(rt.tx).MarkRolePreviousKeyUsed(ctx, roledb.MarkRolePreviousKeyUsedParams{ID: row.ID, PreviousKeyVersion: version, Now: s.clock.Now()})
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, errRoleNoChange
		}
		return []roleEntry{{kind: KindRoleOldKeyUsed, target: entry.Ref{Kind: "replica", ID: row.ID}, facts: map[string]any{"server": row.ServerID, "key_version": int64(version)}}}, nil
	})
	if err != nil && !isRefusal(gone(err)) && !isTenancyState(err) {
		return err
	}
	return api.ErrUnauthenticated
}

// roleActorContext is the context of what the identity part records in a replica's name.
func roleActorContext(ctx context.Context, replica, keyRef uuid.UUID) context.Context {
	return actor.Role(ctx, replica, keyRef)
}

// noteRoleSeen stores the time a replica was seen, at most once a period on this server. A failure is logged: the call was allowed.
func (s *Service) noteRoleSeen(ctx context.Context, replica uuid.UUID, now time.Time) {
	if !s.roleSeen.due(replica, now) {
		return
	}
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		return roledb.New(tx).SeeRole(ctx, roledb.SeeRoleParams{ReplicaID: replica, Now: now, StaleBefore: now.Add(-roleSeenEvery)})
	})
	if err != nil {
		s.log.WarnContext(ctx, "access: the time a replica was seen could not be stored", "error", err)
	}
}

// checkRoleBody is CheckStationBody for a replica: the assertion that was accepted must have been signed for the digest of exactly
// these bytes; only then is it admitted: its single use is spent in this server's memory. Whatever is wrong, the same
// api.ErrUnauthenticated.
func (s *Service) checkRoleBody(r *http.Request, who api.Principal, body []byte) error {
	token, ok := roleAssertion(r)
	if !ok {
		return api.ErrUnauthenticated
	}
	c, _, replica, err := stationkey.Peek(token)
	if err != nil || replica != who.ID || roleKeyRef(replica, c.KeyVersion) != who.TokenRef || !c.BindsBody(body) {
		return api.ErrUnauthenticated
	}
	if s.beforeAdmission != nil {
		s.beforeAdmission("verified")
	}
	if s.expired(c) {
		return api.ErrUnauthenticated
	}
	if !s.replays.take("role/"+replica.String()+"/"+c.ID+"/"+strconv.Itoa(int(c.KeyVersion)), stationkey.KeepUntil(c, s.assertionLimits()), s.clock.Now()) {
		return api.ErrUnauthenticated
	}
	return nil
}

// authorizeRole decides for a replica, when the principal is one: only the operations that name PermissionRoleReplica, which are
// outside any Organization. replica is false for a principal of another kind, which the caller decides for.
func authorizeRole(p api.Principal, req api.AuthzRequest) (replica bool, err error) {
	if p.Kind != entry.ActorRole || p.Via != entry.ViaRole || p.TokenRef == uuid.Nil {
		return false, nil
	}
	if !req.Organization.IsZero() || p.Organization != "" || req.Permission != PermissionRoleReplica {
		return true, api.ErrDenied
	}
	return true, nil
}

// authenticateSigned is the check of the credentials that are signed requests: a Station's and a replica's, by the kind of credential
// the route accepts. signed is false for a route that accepts neither, which the caller authenticates as it does any other.
func (s *Service) authenticateSigned(ctx context.Context, r *http.Request) (who api.Principal, signed bool, err error) {
	switch api.Credential(ctx) {
	case api.CredentialStation:
		who, err = s.authenticateStation(ctx, r)
		return who, true, err
	case api.CredentialRole:
		who, err = s.authenticateRole(ctx, r)
		return who, true, err
	}
	return api.Principal{}, false, nil
}

// RoleSelf is what a replica reads of itself: its own state, its server's and the life of its key. It holds nothing of any other
// replica.
type RoleSelf struct {
	Replica      uuid.UUID `json:"replica"`
	Server       uuid.UUID `json:"server"`
	Role         string    `json:"role"`
	State        string    `json:"state"`
	ServerState  string    `json:"server_state"`
	KeyVersion   int32     `json:"key_version"`
	KeyExpiresAt time.Time `json:"key_expires_at"`
	// RotateUntil is the last instant the replica may still rotate its key, when it is past the end of the key's life: the end plus
	// RoleRotateGrace.
	RotateUntil time.Time `json:"rotate_until"`
	Versions    []string  `json:"versions"`
}

// RoleKeyVersion is the answer of a rotation: the version of the key the replica is on now.
type RoleKeyVersion struct {
	KeyVersion int32 `json:"key_version"`
}

// SelfRole reads the calling replica: it works for a replica that is pending, and for one whose key is past its end and within the
// grace; a replica that is revoked is not let in at all.
func (s *Service) SelfRole(ctx context.Context, p api.Principal) (RoleSelf, error) {
	var out RoleSelf
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		row, err := roledb.New(tx).GetRoleSelf(ctx, p.ID)
		if tenancy.IsNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		out = RoleSelf{Replica: row.ID, Server: row.ServerID, Role: row.Role, State: row.State, ServerState: row.ServerState, KeyVersion: row.KeyVersion,
			KeyExpiresAt: row.KeyExpiresAt.UTC(), RotateUntil: row.KeyExpiresAt.Add(RoleRotateGrace).UTC(), Versions: row.Versions}
		if out.Versions == nil {
			out.Versions = []string{}
		}
		return nil
	})
	return out, err
}

// RotateRoleKey moves the calling replica to a new public key. The request's assertion, signed by the current key, names the new key
// (new_key), and proof is stationkey.RotateProof of that assertion by the new key, so each key vouches for the other. The key
// version grows and the key's life starts again: assertions signed under the old key are refused from the commit on, and the first
// use of it is recorded. Only an active replica rotates, within the grace after its key ended; a pending one waits to be confirmed.
func (s *Service) RotateRoleKey(ctx context.Context, p api.Principal, assertion, proof string) (int32, error) {
	c, server, replica, err := stationkey.Peek(assertion)
	if err != nil || replica != p.ID || c.NewKey == "" || roleKeyRef(replica, c.KeyVersion) != p.TokenRef {
		return 0, errRefused
	}
	key, err := stationkey.DecodeKey(c.NewKey)
	if err != nil || !stationkey.VerifyRotateProof(key, assertion, proof) {
		return 0, errRefused
	}
	row, found, err := s.readRoleCaller(ctx, replica)
	if err != nil {
		return 0, err
	}
	if !found || row.ServerID != server {
		return 0, errRefused
	}
	owner := uuid.Nil
	if row.OwnerOrgID != nil {
		owner = *row.OwnerOrgID
	}
	var version int32
	err = s.inRole(roleActorContext(ctx, replica, p.TokenRef), owner, func(ctx context.Context, rt roleTx) ([]roleEntry, error) {
		var rerr error
		var e roleEntry
		if version, e, rerr = s.rotateIn(ctx, rt, replica, key, c.KeyVersion); rerr != nil {
			return nil, rerr
		}
		return []roleEntry{e}, nil
	})
	return version, err
}

// rotateIn moves the replica to the key in the transaction given: the version it is on now and the entry to record. errRefused for a
// replica that is not there, is not on the version the assertion was signed for, whose key ended before the grace, or that already
// holds the key; ErrRoleState for one that is not active.
func (s *Service) rotateIn(ctx context.Context, rt roleTx, replica uuid.UUID, key []byte, signedFor int32) (int32, roleEntry, error) {
	q := roledb.New(rt.tx)
	cur, err := q.LockRoleReplica(ctx, replica)
	if tenancy.IsNoRows(err) {
		return 0, roleEntry{}, errRefused
	}
	if err != nil {
		return 0, roleEntry{}, err
	}
	if cur.State != RoleReplicaActive {
		return 0, roleEntry{}, ErrRoleState
	}
	now := s.clock.Now()
	n, err := q.RotateRoleKey(ctx, roledb.RotateRoleKeyParams{ID: replica, PublicKey: key, KeyExpiresAt: now.Add(RoleKeyLife), KeyVersion: signedFor,
		GraceFloor: now.Add(-RoleRotateGrace), Now: now})
	if tenancy.IsDuplicate(err) || err == nil && n == 0 {
		return 0, roleEntry{}, errRefused
	}
	if err != nil {
		return 0, roleEntry{}, err
	}
	version := cur.KeyVersion + 1
	return version, roleEntry{kind: KindRoleKeyRotated, target: entry.Ref{Kind: "replica", ID: replica}, facts: map[string]any{"server": cur.ServerID, "key_version": int64(version)}}, nil
}

// RoleSeenAt is the time stored for a replica: when it was last seen, to the minute, as a call of it stored it; found is false when it
// never was. It is for the operator's tools.
func (s *Service) RoleSeenAt(ctx context.Context, replica uuid.UUID) (at time.Time, found bool, err error) {
	err = s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		row, gerr := roledb.New(tx).GetRoleSeen(ctx, replica)
		if tenancy.IsNoRows(gerr) {
			return nil
		}
		at, found = row.SeenAt, gerr == nil
		return gerr
	})
	return at, found, err
}
