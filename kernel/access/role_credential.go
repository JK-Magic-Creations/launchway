package access

import (
	"container/list"
	"context"
	"crypto/ed25519"
	"maps"
	"net/http"
	"slices"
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
// canonical query, body digest and idempotency key of the one request it is for, and its typ claim says it is a replica's (a Station's
// has none): the one kind is refused at the routes of the other. It lives one assertion life (60 seconds, as a Station's does) and a
// server accepts it for about five minutes in all, from the skew before it was issued to the skew after it ended, and keeps its id that
// long to accept it once. A repeat of the one operation that changes anything of the replica's, the rotation, is refused on every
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
	// rotation, of the key the replica left (refused): a call signed after the rotation, so not the replica's own. Every later use is
	// counted, at most once a minute, in the count the operator reads (OldKeyUses).
	KindRoleKeyRotated entry.Kind = "access.role_replica.key_rotated"
	KindRoleOldKeyUsed entry.Kind = "access.role_replica.old_key_used"
	// roleSeenEvery is how often at most the time a replica was seen is stored, and roleSeenMemory how many replicas this server
	// remembers having stored: past it the one used least recently is forgotten, and its next call stores again.
	roleSeenEvery  = time.Minute
	roleSeenMemory = 4096
)

// roleSeen remembers, for the replicas most recently used, when this server last stored a note about each.
type roleSeen struct {
	mu    sync.Mutex
	order *list.List // most recently used first
	at    map[uuid.UUID]*list.Element
}

// seenAt is one replica of the memory and the time of its last stored note.
type seenAt struct {
	id uuid.UUID
	at time.Time
}

// due says whether a note about the replica is to be stored now, and remembers it. A replica seen again within the period is not due
// and is used again, so a busy replica is not the one forgotten; a full memory forgets the replica used least recently.
func (r *roleSeen) due(id uuid.UUID, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.at == nil {
		r.order, r.at = list.New(), map[uuid.UUID]*list.Element{}
	}
	if e, ok := r.at[id]; ok {
		r.order.MoveToFront(e)
		if last, isSeen := e.Value.(*seenAt); isSeen {
			if now.Sub(last.at) < roleSeenEvery && !now.Before(last.at) {
				return false
			}
			last.at = now
		}
		return true
	}
	if len(r.at) >= roleSeenMemory {
		if oldest := r.order.Back(); oldest != nil {
			if last, isSeen := oldest.Value.(*seenAt); isSeen {
				delete(r.at, last.id)
			}
			r.order.Remove(oldest)
		}
	}
	r.at[id] = r.order.PushFront(&seenAt{id: id, at: now})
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
	release, ok := s.stationFallback.take(ctx, replica)
	if !ok {
		return row, false, ErrBusy
	}
	defer release()
	defer func() {
		if found {
			s.stationFallback.good(replica)
		}
	}()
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

// authenticateRole turns a replica's signed request into its principal: the assertion is a replica's (its typ claim) and verifies under
// the replica's current key, for this request's method, path, canonical query and Idempotency-Key, within its times; the replica and
// its server are not revoked and the replica's key has not been expired longer than the grace. A pending replica is let in too, and so
// is one whose key ended within the grace: the authorizer decides, for each operation, what such a replica may do. It spends nothing:
// the binding of the body and the single use are CheckStationBody's, made before any handler runs. A call signed with the key the
// replica left is refused; one signed after the rotation is recorded (the first, and the count of the rest). Every refusal is the same
// api.ErrUnauthenticated.
func (s *Service) authenticateRole(ctx context.Context, r *http.Request) (api.Principal, error) {
	token, ok := roleAssertion(r)
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	c, server, replica, err := stationkey.Peek(token)
	if err != nil || c.Type != stationkey.TypeRole {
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
	if err = s.checkRoleKey(ctx, token, c, row, audience); err != nil {
		return api.Principal{}, err
	}
	return api.Principal{ID: replica, Kind: entry.ActorRole, Via: entry.ViaRole, TokenRef: roleKeyRef(replica, row.KeyVersion)}, nil
}

// checkRoleKey judges the key a replica's assertion was signed with: the current key, within its life and the grace, passes; the key the
// replica left is refused (and recorded when it is a use after the rotation); an older one is refused; any other is not the replica's.
func (s *Service) checkRoleKey(ctx context.Context, token string, c stationkey.Claims, row roledb.GetRoleCallerRow, audience string) error {
	now := s.clock.Now()
	switch {
	case c.KeyVersion == row.KeyVersion:
		_, verr := stationkey.Verify(token, ed25519.PublicKey(row.PublicKey), audience, now, s.assertionLimits())
		if verr != nil || !now.Before(row.KeyExpiresAt.Add(RoleRotateGrace)) {
			return api.ErrUnauthenticated
		}
		return nil
	case row.PreviousKeyVersion > 0 && c.KeyVersion == row.PreviousKeyVersion:
		return s.refuseOldKey(ctx, row, token, audience, now)
	case row.PreviousKeyVersion > 0 && c.KeyVersion > 0 && c.KeyVersion < row.PreviousKeyVersion:
		return s.refuseStaleKey(ctx, row.ID, c.KeyVersion)
	default:
		return api.ErrUnauthenticated
	}
}

// roleRequestBound is the audience the request names and whether the assertion was signed for its query and its Idempotency-Key.
func roleRequestBound(r *http.Request, c stationkey.Claims) (audience string, bound bool) {
	audience, queryOK := StationAudience(r)
	idem, idemOK := stationIdempotencyKey(r)
	return audience, queryOK && idemOK && c.BindsKey(idem)
}

// refuseOldKey refuses a call signed with the key the replica left, whatever else it holds. Only a signature of the old key itself is
// looked at, so no one who does not hold the key can fill anything. A call the replica made before it rotated is not an alarm, and
// every one of them is one: the ones in flight at the rotation, a retry of the rotation itself, a captured rotation replayed to another
// server. They were issued no later than the rotation, with the skew a clock may have, so they are refused and nothing is recorded.
// A call issued after that is a use of a key the replica no longer holds, and is recorded.
func (s *Service) refuseOldKey(ctx context.Context, row roledb.GetRoleCallerRow, token, audience string, now time.Time) error {
	c, err := stationkey.Verify(token, ed25519.PublicKey(row.PreviousPublicKey), audience, now, s.assertionLimits())
	if err != nil || row.RotatedAt == nil || c.IssuedAt <= row.RotatedAt.Add(s.stationLimits.MaxSkew).Unix() {
		return api.ErrUnauthenticated
	}
	return s.noteOldKeyUse(ctx, row)
}

// noteOldKeyUse records a use of the key a replica left, and refuses the call. The first use after a rotation is an entry; every use,
// the first too, is counted, but at most once a minute for each replica on a server (and in the database across servers), so
// repeated use stays visible and a thief cannot flood the trail or the database. It returns api.ErrUnauthenticated, or an error of
// its own when the record could not be made (the call is then refused as unavailable and tried again).
func (s *Service) noteOldKeyUse(ctx context.Context, row roledb.GetRoleCallerRow) error {
	now := s.clock.Now()
	if !s.roleOldKey.due(row.ID, now) {
		return api.ErrUnauthenticated
	}
	owner := uuid.Nil
	if row.OwnerOrgID != nil {
		owner = *row.OwnerOrgID
	}
	version := row.PreviousKeyVersion
	if row.PreviousKeyUsedAt == nil && s.roleEntries {
		ctx2 := roleActorContext(ctx, row.ID, roleKeyRef(row.ID, version))
		err := s.inRole(ctx2, owner, func(ctx context.Context, rt roleTx) ([]roleEntry, error) {
			n, err := roledb.New(rt.tx).MarkRolePreviousKeyUsed(ctx, roledb.MarkRolePreviousKeyUsedParams{ID: row.ID, PreviousKeyVersion: version, Now: now})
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
	}
	return s.countOldKey(ctx, row.ID, version, now)
}

// countOldKey counts a use of a key version the replica left, in the count the operator reads, and refuses the call. A failure to count
// is an error of its own, so the call is refused as unavailable and tried again.
func (s *Service) countOldKey(ctx context.Context, replica uuid.UUID, version int32, now time.Time) error {
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := roledb.New(tx)
		p := roledb.CountRoleOldKeyUseParams{ReplicaID: replica, KeyVersion: version, Now: now, StaleBefore: now.Add(-roleSeenEvery)}
		_, cerr := q.CountRoleOldKeyUse(ctx, p)
		if tenancy.IsNoRows(cerr) {
			_, cerr = q.RestartRoleOldKeyUses(ctx, roledb.RestartRoleOldKeyUsesParams{ReplicaID: replica, KeyVersion: version, Now: now})
			if tenancy.IsNoRows(cerr) {
				return nil
			}
		}
		return cerr
	})
	if err != nil {
		return err
	}
	return api.ErrUnauthenticated
}

// refuseStaleKey refuses a call that names a key version older than the one the replica left. The replica holds no such key any more,
// so its signature cannot be checked: the call is refused as any other, and counted (at most once a minute for each replica, no entry),
// because a key two rotations old turning up is as much an alarm as the one just left.
func (s *Service) refuseStaleKey(ctx context.Context, replica uuid.UUID, version int32) error {
	now := s.clock.Now()
	if !s.roleOldKey.due(replica, now) {
		return api.ErrUnauthenticated
	}
	return s.countOldKey(ctx, replica, version, now)
}

// roleActorContext is the context of what the identity part records in a replica's name.
func roleActorContext(ctx context.Context, replica, keyRef uuid.UUID) context.Context {
	return actor.Role(ctx, replica, keyRef)
}

// noteRoleSeen stores the time a replica was seen, at most once a period on this server, and once a period in all in the database. It
// is called only for a call that is authenticated and whose body is the one its assertion was signed for, and only after that call's
// assertion was spent, so a call that is refused leaves nothing. With N servers a replica's calls are stored at most N times a minute
// (each server's memory asks once), and the row changes at most once a minute, whichever server wrote it. A failure is logged: the
// call was allowed.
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
// these bytes; only then is it admitted: its single use is spent in this server's memory, which holds a share for each replica, and
// the time the replica was seen is stored. Whatever is wrong with the assertion, the same api.ErrUnauthenticated; a server with no
// room to remember it says to try again (errReplaysFull).
func (s *Service) checkRoleBody(ctx context.Context, r *http.Request, who api.Principal, body []byte) error {
	token, ok := roleAssertion(r)
	if !ok {
		return api.ErrUnauthenticated
	}
	c, _, replica, err := stationkey.Peek(token)
	if err != nil || c.Type != stationkey.TypeRole || replica != who.ID || roleKeyRef(replica, c.KeyVersion) != who.TokenRef || !c.BindsBody(body) {
		return api.ErrUnauthenticated
	}
	if s.beforeAdmission != nil {
		s.beforeAdmission("verified")
	}
	if s.expired(c) {
		return api.ErrUnauthenticated
	}
	now := s.clock.Now()
	if err := s.roleReplays.admit(replica.String(), strconv.Itoa(int(c.KeyVersion))+"/"+c.ID, stationkey.KeepUntil(c, s.assertionLimits()), now); err != nil {
		return err
	}
	s.noteRoleSeen(ctx, replica, now)
	return nil
}

// roleStanding is how far a replica is let in for an operation: a pending replica may read itself; an active one whose key ended within
// the grace may read itself and rotate; every other operation needs a replica that is active with a key within its life.
type roleStanding int

const (
	standingFull roleStanding = iota
	standingRotate
	standingSelf
)

// roleLimited is the one list of the operations a replica that is limited may call, by operation id, and how far. An operation that is
// not in it needs a replica of full standing, so a route added for replicas is out of reach of a pending or an expired one until it is
// named here. A test holds the list to what the contract says (x-launchway-role-standing).
func roleLimited(operation string) roleStanding {
	if standing, ok := roleLimitedList()[operation]; ok {
		return standing
	}
	return standingFull
}

// roleLimitedList is the list itself: the operations a limited replica may call, and how far each.
func roleLimitedList() map[string]roleStanding {
	return map[string]roleStanding{"getRoleSelf": standingSelf, "rotateRoleKey": standingRotate}
}

// RoleLimitedOperations lists the operations a replica of limited standing may call, sorted: the keys of the one list roleLimited reads.
func RoleLimitedOperations() []string {
	return slices.Sorted(maps.Keys(roleLimitedList()))
}

// roleKindOf reads the kind a permission of replicas is for: "" for PermissionRoleReplica, which any replica holds, else the kind
// that follows the prefix of the permission of one kind. ok is false for any other permission.
func roleKindOf(permission string) (kind string, ok bool) {
	if permission == PermissionRoleReplica {
		return "", true
	}
	kind, ok = strings.CutPrefix(permission, PermissionRoleReplica+".")
	return kind, ok && kind != ""
}

// standingOf says whether a replica of this row may do the operation, by its state and the life of its key.
func standingOf(row roledb.GetRoleCallerRow, st roleStanding, now time.Time) bool {
	switch st {
	case standingSelf:
		return row.State == RoleReplicaPending || row.State == RoleReplicaActive
	case standingRotate:
		return row.State == RoleReplicaActive
	}
	return row.State == RoleReplicaActive && now.Before(row.KeyExpiresAt)
}

// authorizeRole decides for a replica, when the principal is one: only the operations that name a permission of replicas (for any
// replica, or for the kind of the replica's server), outside any Organization, and only as far as the replica's standing goes. The
// replica is read again, so a revocation, a rotation or the end of the key's life that came after the request was authenticated
// holds. replica is false for a principal of another kind, which the caller decides for.
func (s *Service) authorizeRole(ctx context.Context, p api.Principal, req api.AuthzRequest) (replica bool, err error) {
	if p.Kind != entry.ActorRole || p.Via != entry.ViaRole || p.TokenRef == uuid.Nil {
		return false, nil
	}
	kind, named := roleKindOf(req.Permission)
	if !req.Organization.IsZero() || p.Organization != "" || !named {
		return true, api.ErrDenied
	}
	row, found, err := s.readRoleCaller(ctx, p.ID)
	if err != nil {
		return true, err
	}
	if !found || roleKeyRef(row.ID, row.KeyVersion) != p.TokenRef || (kind != "" && row.Role != kind) {
		return true, api.ErrDenied
	}
	if !standingOf(row, roleLimited(req.OperationID), s.clock.Now()) {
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
// (new_key), and proof is stationkey.RoleRotateProof of that assertion by the new key, so each key vouches for the other. The key
// version grows and the key's life starts again: assertions signed under the old key are refused from the commit on, and the first
// use of it is recorded. Only an active replica rotates, within the grace after its key ended; a pending one waits to be confirmed.
func (s *Service) RotateRoleKey(ctx context.Context, p api.Principal, assertion, proof string) (int32, error) {
	if !s.roleEntries {
		return 0, ErrRoleEntriesOff
	}
	c, server, replica, err := stationkey.Peek(assertion)
	if err != nil || replica != p.ID || c.NewKey == "" || roleKeyRef(replica, c.KeyVersion) != p.TokenRef {
		return 0, errRefused
	}
	key, err := stationkey.DecodeKey(c.NewKey)
	if err != nil || !stationkey.VerifyRoleRotateProof(key, assertion, proof) {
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

// RoleOldKeyUses is how often the key a replica left was used since it moved, as it was counted: at most once a minute, so a count
// is not the number of calls. It is for the operator's tools.
type RoleOldKeyUses struct {
	KeyVersion int32
	Uses       int32
	LastUsedAt time.Time
}

// OldKeyUses reads the count for a replica; found is false when the key it left was never used after it moved.
func (s *Service) OldKeyUses(ctx context.Context, replica uuid.UUID) (out RoleOldKeyUses, found bool, err error) {
	err = s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		row, gerr := roledb.New(tx).GetRoleOldKeyUses(ctx, replica)
		if tenancy.IsNoRows(gerr) {
			return nil
		}
		out, found = RoleOldKeyUses{KeyVersion: row.KeyVersion, Uses: row.Uses, LastUsedAt: row.LastUsedAt}, gerr == nil
		return gerr
	})
	return out, found, err
}
