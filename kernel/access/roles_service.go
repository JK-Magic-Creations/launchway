package access

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/actor"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/roledb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationrule"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
)

// RoleServer is a role server as the control plane records it. Owner is the Organization that owns a customer-run server and the
// zero id for a platform-run one.
type RoleServer struct {
	ID           uuid.UUID  `json:"id"`
	Role         string     `json:"role"`
	Name         string     `json:"name"`
	RunBy        string     `json:"run_by"`
	Owner        uuid.UUID  `json:"owner,omitempty"`
	State        string     `json:"state"`
	GrantVersion int64      `json:"grant_version"`
	Version      int64      `json:"version"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
	RevokeReason string     `json:"revoke_reason,omitempty"`
}

// RoleReplica is a replica of a role server. The fingerprint is of its public key, which is never returned.
type RoleReplica struct {
	ID              uuid.UUID  `json:"id"`
	Server          uuid.UUID  `json:"server"`
	Fingerprint     string     `json:"fingerprint"`
	KeyVersion      int32      `json:"key_version"`
	KeyExpiresAt    time.Time  `json:"key_expires_at"`
	State           string     `json:"state"`
	Versions        []string   `json:"versions"`
	Version         int64      `json:"version"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	ConfirmedAt     *time.Time `json:"confirmed_at,omitempty"`
	ConfirmedByKind string     `json:"confirmed_by_kind,omitempty"`
	ConfirmedBy     uuid.UUID  `json:"confirmed_by,omitempty"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty"`
	RevokeReason    string     `json:"revoke_reason,omitempty"`
}

// RoleJoinCode is a join code that was issued: its text, shown once, and when it expires.
type RoleJoinCode struct {
	ID        uuid.UUID `json:"id"`
	Server    uuid.UUID `json:"server"`
	Code      string    `json:"code"`
	Uses      int       `json:"uses"`
	ExpiresAt time.Time `json:"expires_at"`
}

// RoleJoined is what a replica receives when it joins: its id, its server and role, its state (pending) and the fingerprint of its
// key, which its host shows to the person who confirms it.
type RoleJoined struct {
	Replica      uuid.UUID `json:"replica"`
	Server       uuid.UUID `json:"server"`
	Role         string    `json:"role"`
	State        string    `json:"state"`
	KeyVersion   int32     `json:"key_version"`
	KeyExpiresAt time.Time `json:"key_expires_at"`
	Fingerprint  string    `json:"fingerprint"`
}

// roleEntry is one change a role operation records: in the ledger of the owning Organization, or in the installation's trail.
type roleEntry struct {
	kind   entry.Kind
	target entry.Ref
	facts  map[string]any
}

// roleTx is the transaction a role operation runs in, and what seals in it: the directory's, for a platform-run server, and the
// owning Organization's, for a customer-run one.
type roleTx struct {
	tx    tenancy.Tx
	svc   *Service
	scope *tenancy.Scope
}

func (r roleTx) seal(ctx context.Context, col crypt.Column, row uuid.UUID, plain []byte) (crypt.Sealed, error) {
	if r.scope == nil {
		return r.svc.seal(ctx, r.tx, col, row, plain)
	}
	return r.svc.keys.Seal(ctx, r.tx, *r.scope, col, row, plain)
}

func (r roleTx) open(ctx context.Context, col crypt.Column, row uuid.UUID, sealed crypt.Sealed) ([]byte, error) {
	if r.scope == nil {
		return r.svc.open(ctx, r.tx, col, row, sealed)
	}
	return r.svc.keys.Open(ctx, r.tx, *r.scope, col, row, sealed)
}

// inRole runs fn in one transaction: the directory's for a platform-run server (owner is the zero id), recorded in the installation's
// trail, or the owning Organization's (an Organization being deleted refuses it), recorded in its ledger. fn returns what it records,
// at least one entry; errRoleNoChange from it ends the transaction, rolled back, without an error.
func (s *Service) inRole(ctx context.Context, owner uuid.UUID, fn func(ctx context.Context, rt roleTx) ([]roleEntry, error)) error {
	var err error
	if owner == uuid.Nil {
		err = s.byOperator(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
			entries, ferr := fn(ctx, roleTx{tx: tx, svc: s})
			if ferr != nil {
				return nil, ferr
			}
			out := make([]directory.Entry, 0, len(entries))
			for _, e := range entries {
				out = append(out, directory.Entry{Kind: string(e.kind), Facts: trailFacts(e.target, e.facts)})
			}
			return out, nil
		})
	} else {
		if s.rec == nil {
			return ErrConfig
		}
		err = s.door.Org(ctx, owner, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
			entries, ferr := fn(ctx, roleTx{tx: tx, svc: s, scope: &scope})
			if ferr != nil {
				return ferr
			}
			if len(entries) == 0 {
				return errUnrecorded
			}
			for _, e := range entries {
				if rerr := s.rec.Record(ctx, tx, scope, entry.Entry{Kind: e.kind, Target: e.target, Facts: e.facts}); rerr != nil {
					return rerr
				}
			}
			return nil
		})
	}
	if errors.Is(err, errRoleNoChange) {
		return nil
	}
	return err
}

// trailFacts is the facts of a trail entry: strings, numbers and booleans only, the target named by its kind.
func trailFacts(target entry.Ref, facts map[string]any) map[string]any {
	out := map[string]any{target.Kind: target.ID.String()}
	for k, v := range facts {
		switch x := v.(type) {
		case uuid.UUID:
			out[k] = x.String()
		case time.Time:
			out[k] = x.UTC().Format(time.RFC3339)
		default:
			out[k] = v
		}
	}
	return out
}

// sameOwner says whether a record's owner is the one the caller acts for: an id of another owner answers as a missing one.
func sameOwner(row *uuid.UUID, owner uuid.UUID) bool {
	if row == nil {
		return owner == uuid.Nil
	}
	return *row == owner
}

func serverOf(r roledb.KernelRoleServer) RoleServer {
	s := RoleServer{ID: r.ID, Role: r.Role, Name: r.Name, RunBy: r.RunBy, State: r.State, GrantVersion: r.GrantVersion, Version: r.Version,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, RevokedAt: r.RevokedAt}
	if r.OwnerOrgID != nil {
		s.Owner = *r.OwnerOrgID
	}
	if r.RevokeReason != nil {
		s.RevokeReason = *r.RevokeReason
	}
	return s
}

func replicaOf(r roledb.KernelRoleReplica) RoleReplica {
	out := RoleReplica{ID: r.ID, Server: r.ServerID, Fingerprint: RoleKeyFingerprint(r.PublicKey), KeyVersion: r.KeyVersion, KeyExpiresAt: r.KeyExpiresAt, State: r.State,
		Versions: r.Versions, Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ConfirmedAt: r.ConfirmedAt, RevokedAt: r.RevokedAt}
	if r.ConfirmedByKind != nil {
		out.ConfirmedByKind = *r.ConfirmedByKind
	}
	if r.ConfirmedBy != nil {
		out.ConfirmedBy = *r.ConfirmedBy
	}
	if r.RevokeReason != nil {
		out.RevokeReason = *r.RevokeReason
	}
	return out
}

// lockedServer takes the server's row for the rest of the transaction; ErrNotFound when there is none, or when it is of another
// owner.
func lockedServer(ctx context.Context, q *roledb.Queries, owner, id uuid.UUID) (RoleServer, error) {
	row, err := q.LockRoleServer(ctx, id)
	if tenancy.IsNoRows(err) {
		return RoleServer{}, ErrNotFound
	}
	if err != nil {
		return RoleServer{}, err
	}
	if !sameOwner(row.OwnerOrgID, owner) {
		return RoleServer{}, ErrNotFound
	}
	return serverOf(row), nil
}

// RegisterRoleServer registers a role server, pending: by an operator for a platform-run one (owner is the zero id), or for an
// Organization's own (runBy RunByCustomer, owner its id). The owner may have MaxRoleServers servers that are not revoked, and
// no two that are not revoked share a role and a name. The count is taken without a lock on the owner, so registrations made at the
// very same moment by one owner may pass the limit by as many as were in flight; the name is held exactly, by the table's unique index.
func (o roleOps) register(ctx context.Context, role, name, runBy string) (RoleServer, error) {
	s, owner := o.s, o.owner
	if !stationrule.Pool(role) || !stationrule.Pool(name) || (runBy != RunByPlatform && runBy != RunByCustomer) || (runBy == RunByPlatform) != (owner == uuid.Nil) {
		return RoleServer{}, ErrRoleRequest
	}
	id, err := uuid.NewV7()
	if err != nil {
		return RoleServer{}, err
	}
	var out RoleServer
	ierr := o.run(ctx, func(ctx context.Context, rt roleTx) ([]roleEntry, error) {
		q := roledb.New(rt.tx)
		n, err := countOwnerServers(ctx, q, owner)
		if err != nil {
			return nil, err
		}
		held, err := countHeldServers(ctx, q, owner)
		if err != nil {
			return nil, err
		}
		if n >= MaxRoleServers || held >= MaxRoleServersHeld {
			return nil, ErrRoleLimit
		}
		var ownerRef *uuid.UUID
		if owner != uuid.Nil {
			ownerRef = &owner
		}
		err = q.InsertRoleServer(ctx, roledb.InsertRoleServerParams{ID: id, Role: role, Name: name, RunBy: runBy, OwnerOrgID: ownerRef, Now: s.clock.Now()})
		if tenancy.IsDuplicate(err) {
			return nil, ErrRoleExists
		}
		if err != nil {
			return nil, err
		}
		row, err := q.GetRoleServer(ctx, id)
		if err != nil {
			return nil, err
		}
		out = serverOf(row)
		return []roleEntry{{kind: KindRoleServerRegistered, target: entry.Ref{Kind: "server", ID: id}, facts: map[string]any{"server": id, "role": role, "name": name, "run_by": runBy}}}, nil
	})
	return out, ierr
}

// countOwnerServers counts the owner's servers that are not revoked, no further than MaxRoleServers.
func countOwnerServers(ctx context.Context, q *roledb.Queries, owner uuid.UUID) (int64, error) {
	if owner == uuid.Nil {
		return q.CountPlatformRoleServers(ctx, MaxRoleServers)
	}
	return q.CountOwnerRoleServers(ctx, roledb.CountOwnerRoleServersParams{OwnerOrgID: &owner, RowLimit: MaxRoleServers})
}

// countHeldServers counts the owner's rows of servers, revoked ones included, no further than MaxRoleServersHeld.
func countHeldServers(ctx context.Context, q *roledb.Queries, owner uuid.UUID) (int64, error) {
	if owner == uuid.Nil {
		return q.CountHeldPlatformRoleServers(ctx, MaxRoleServersHeld)
	}
	return q.CountHeldOwnerRoleServers(ctx, roledb.CountHeldOwnerRoleServersParams{OwnerOrgID: &owner, RowLimit: MaxRoleServersHeld})
}

// GetRoleServer reads a server of the owner; ErrNotFound for one that is not there or is another owner's.
func (o roleOps) get(ctx context.Context, id uuid.UUID) (RoleServer, error) {
	owner := o.owner
	var out RoleServer
	err := o.read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		row, err := roledb.New(tx).GetRoleServer(ctx, id)
		if tenancy.IsNoRows(err) || (err == nil && !sameOwner(row.OwnerOrgID, owner)) {
			return ErrNotFound
		}
		out = serverOf(row)
		return err
	})
	return out, err
}

// ListRoleServers lists the owner's servers after a server id, in id order, at most limit (1 to MaxRolePage+1: a page and one more, to know whether another follows).
func (o roleOps) list(ctx context.Context, after uuid.UUID, limit int32) ([]RoleServer, error) {
	owner := o.owner
	if limit < 1 || limit > MaxRolePage+1 {
		return nil, ErrRoleRequest
	}
	var out []RoleServer
	err := o.read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		rows, err := listOwnerServers(ctx, roledb.New(tx), owner, after, limit)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, serverOf(r))
		}
		return nil
	})
	return out, err
}

// listOwnerServers is a page of the owner's servers.
func listOwnerServers(ctx context.Context, q *roledb.Queries, owner, after uuid.UUID, limit int32) ([]roledb.KernelRoleServer, error) {
	if owner == uuid.Nil {
		return q.ListPlatformRoleServers(ctx, roledb.ListPlatformRoleServersParams{After: after, RowLimit: limit})
	}
	return q.ListOwnerRoleServers(ctx, roledb.ListOwnerRoleServersParams{OwnerOrgID: &owner, After: after, RowLimit: limit})
}

// GetRoleReplica reads a replica of a server of the owner; ErrNotFound for one that is not there or is of another owner's server.
func (o roleOps) getReplica(ctx context.Context, id uuid.UUID) (RoleReplica, error) {
	owner := o.owner
	var out RoleReplica
	err := o.read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := roledb.New(tx)
		row, err := q.GetRoleReplica(ctx, id)
		if tenancy.IsNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err = ownedServer(ctx, q, owner, row.ServerID); err != nil {
			return err
		}
		out = replicaOf(row)
		return nil
	})
	return out, err
}

// ListRoleReplicas lists the replicas of a server of the owner after a replica id, in id order, at most limit (1 to MaxRolePage+1: a page and one more, to know whether another follows).
func (o roleOps) listReplicas(ctx context.Context, server, after uuid.UUID, limit int32) ([]RoleReplica, error) {
	owner := o.owner
	if limit < 1 || limit > MaxRolePage+1 {
		return nil, ErrRoleRequest
	}
	var out []RoleReplica
	err := o.read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := roledb.New(tx)
		if _, err := ownedServer(ctx, q, owner, server); err != nil {
			return err
		}
		rows, err := q.ListRoleReplicas(ctx, roledb.ListRoleReplicasParams{ServerID: server, After: after, RowLimit: limit})
		for _, r := range rows {
			out = append(out, replicaOf(r))
		}
		return err
	})
	return out, err
}

// ownedServer reads a server without locking it; ErrNotFound when it is not there or is another owner's.
func ownedServer(ctx context.Context, q *roledb.Queries, owner, id uuid.UUID) (RoleServer, error) {
	row, err := q.GetRoleServer(ctx, id)
	if tenancy.IsNoRows(err) || (err == nil && !sameOwner(row.OwnerOrgID, owner)) {
		return RoleServer{}, ErrNotFound
	}
	if err != nil {
		return RoleServer{}, err
	}
	return serverOf(row), nil
}

// IssueRoleJoinCode issues a join code for a server of the owner: at most uses replicas may join with it (1 to MaxRoleCodeUses),
// until life has passed (RoleCodeLife when zero; a minute to MaxRoleCodeLife). The text is returned once: only the sealed verifier
// of its secret is kept, under the installation's key for a platform-run server and the Organization's for its own. A revoked
// server takes no code, and a server may hold MaxRoleCodes codes that can still join and MaxRoleCodesHeld rows that the sweep has not removed.
func (o roleOps) issue(ctx context.Context, server uuid.UUID, uses int32, life time.Duration) (RoleJoinCode, error) {
	s, owner := o.s, o.owner
	if life == 0 {
		life = RoleCodeLife
	}
	if uses < 1 || uses > MaxRoleCodeUses || life < time.Minute || life > MaxRoleCodeLife {
		return RoleJoinCode{}, ErrRoleRequest
	}
	who, ok := entry.ActorFrom(ctx)
	if !ok || !roleManagerKind(owner, who.Kind) {
		return RoleJoinCode{}, ErrRoleActor
	}
	id, secret, err := newRoleSecret()
	if err != nil {
		return RoleJoinCode{}, err
	}
	defer clear(secret)
	var out RoleJoinCode
	ierr := o.run(ctx, func(ctx context.Context, rt roleTx) ([]roleEntry, error) {
		q := roledb.New(rt.tx)
		srv, lerr := lockedServer(ctx, q, owner, server)
		if lerr != nil {
			return nil, lerr
		}
		if !RoleServerMoveAllowed(srv.State, RoleServerRevoked) {
			return nil, ErrRoleState
		}
		if rerr := s.roleCodeRoom(ctx, q, server); rerr != nil {
			return nil, rerr
		}
		code, serr := s.storeRoleCode(ctx, rt, roleCodeNew{server: server, id: id, secret: secret, uses: uses, life: life, who: who})
		out = code
		if serr != nil {
			return nil, serr
		}
		return []roleEntry{{kind: KindRoleCodeIssued, target: entry.Ref{Kind: "code", ID: id}, facts: map[string]any{"code": id, "server": server, "uses": int64(uses), "expires_at": code.ExpiresAt}}}, nil
	})
	if ierr != nil {
		return RoleJoinCode{}, ierr
	}
	return out, nil
}

// roleCodeRoom says whether the server may be issued one more code: ErrRoleLimit when it holds as many codes that can still join, or as
// many rows of codes, as it may.
func (s *Service) roleCodeRoom(ctx context.Context, q *roledb.Queries, server uuid.UUID) error {
	n, err := q.CountRoleJoinCodes(ctx, roledb.CountRoleJoinCodesParams{OfServer: server, Now: s.clock.Now(), LiveLimit: MaxRoleCodes, HeldLimit: MaxRoleCodesHeld})
	if err != nil {
		return err
	}
	if n.Live >= MaxRoleCodes || n.Held >= MaxRoleCodesHeld {
		return ErrRoleLimit
	}
	return nil
}

// roleCodeNew is a code to be stored: for the server, with the id and secret of its text, how many uses and how long, by whom.
type roleCodeNew struct {
	server, id uuid.UUID
	secret     []byte
	uses       int32
	life       time.Duration
	who        entry.Actor
}

// storeRoleCode seals the verifier of the code's secret, stores it and returns the code with its text.
func (s *Service) storeRoleCode(ctx context.Context, rt roleTx, c roleCodeNew) (RoleJoinCode, error) {
	sealed, err := rt.seal(ctx, s.cols.roleCode, c.id, verifier(purposeRoleJoin, c.secret))
	if err != nil {
		return RoleJoinCode{}, err
	}
	now := s.clock.Now()
	expires := now.Add(c.life)
	if err = roledb.New(rt.tx).InsertRoleJoinCode(ctx, roledb.InsertRoleJoinCodeParams{ID: c.id, ServerID: c.server, VerifierSealed: sealed, Uses: c.uses, Now: now, ExpiresAt: expires,
		IssuedByKind: string(c.who.Kind), IssuedBy: c.who.Ref}); err != nil {
		return RoleJoinCode{}, err
	}
	text, ok := roleJoinCodeText(c.server, c.id, c.secret)
	if !ok {
		return RoleJoinCode{}, errors.New("access: a join code does not fit its text")
	}
	return RoleJoinCode{ID: c.id, Server: c.server, Code: text, Uses: int(c.uses), ExpiresAt: expires}, nil
}

// newRoleSecret makes the id and the secret of a code.
func newRoleSecret() (uuid.UUID, []byte, error) {
	id, err := newRowID()
	if err != nil {
		return uuid.Nil, nil, err
	}
	secret, err := newSecret(secretBytes)
	return id, secret, err
}

// VoidRoleJoinCode voids a code of a server of the owner: the code is refused from the commit on. A code that is voided is left as
// it is, and nothing is recorded again.
func (o roleOps) void(ctx context.Context, code uuid.UUID) error {
	s, owner := o.s, o.owner
	if !roleManager(ctx, owner) {
		return ErrRoleActor
	}
	return o.run(ctx, func(ctx context.Context, rt roleTx) ([]roleEntry, error) {
		q := roledb.New(rt.tx)
		row, err := q.GetRoleJoinCode(ctx, code)
		if tenancy.IsNoRows(err) || (err == nil && !sameOwner(row.OwnerOrgID, owner)) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		n, err := q.VoidRoleJoinCode(ctx, roledb.VoidRoleJoinCodeParams{ID: code, Now: s.clock.Now()})
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, errRoleNoChange
		}
		return []roleEntry{{kind: KindRoleCodeVoided, target: entry.Ref{Kind: "code", ID: code}, facts: map[string]any{"code": code, "server": row.ServerID}}}, nil
	})
}

// JoinRole is the join of a replica: the code, the public key it made, the proof that it holds the private key (stationkey.JoinProof
// over the code), the role it does and the versions it speaks. One use of the code is taken under its row's lock, the proof is
// verified, the role must be the server's, and the replica is recorded pending. Whatever is wrong (the text, the proof, the code, its
// secret, its uses, its time, the role, the server's state, the replica's bounds) it is refused the same way, after the same
// comparison; each address has CodeTriesFree tries, then one each CodeAddressEvery. The answers are the same; the time is not promised
// to be, and two things show in it. A code id that exists costs more work than one that does not, which tells only that the id
// exists. An Organization that is suspended is refused before the secret is compared, so it answers faster than an active one with a
// wrong secret: someone who holds a code's id and its server's id, but not its secret, can learn from the time whether the Organization
// is suspended. What protects the code is its secret of 32 random bytes, which no timing reveals.
func (s *Service) JoinRole(ctx context.Context, address, code, publicKey, proof, role string, versions []string) (RoleJoined, error) {
	parsed, ok := parseRoleJoinCode(code)
	of := ""
	if ok {
		of = parsed.id.String()
	}
	if !s.roleJoinTries.take(address, of, s.clock.Now()) {
		s.refuse(ctx, "role_join")
		return RoleJoined{}, errRefused
	}
	key, kerr := stationkey.DecodeKey(publicKey)
	if !ok || kerr != nil || !stationkey.VerifyJoinProof(key, code, proof) || !stationrule.Pool(role) || !validRoleVersions(versions) {
		sameVerifier(verifier(purposeRoleJoin, make([]byte, secretBytes)), s.dummyVerifier)
		s.refuse(ctx, "role_join")
		return RoleJoined{}, errRefused
	}
	owner, err := s.roleCodeOwner(ctx, parsed)
	if err == nil && owner != uuid.Nil {
		err = s.ownerActive(ctx, owner)
	}
	if err == nil {
		var out RoleJoined
		out, err = s.joinRole(actor.Enrollment(ctx), owner, parsed, key, role, versions)
		if err == nil {
			s.roleJoinTries.give(address, of, s.clock.Now())
			return out, nil
		}
	}
	if !isRefusal(gone(err)) && !isTenancyState(err) {
		return RoleJoined{}, err
	}
	// An Organization that is suspended, being deleted or not here is a code that is not there: the answer is the same, and the work
	// of comparing a secret is done, so the one who asks learns nothing of the Organization.
	sameVerifier(verifier(purposeRoleJoin, parsed.secret), s.dummyVerifier)
	s.refuse(ctx, "role_join")
	return RoleJoined{}, errRefused
}

// isTenancyState says whether the error is the tenancy part refusing to open an Organization for its state: suspended, ending,
// gone, not on this cell, not the one asked for, or in a state that does not allow the work.
func isTenancyState(err error) bool {
	return errors.Is(err, tenancy.ErrSuspended) || errors.Is(err, tenancy.ErrInvalidState) || errors.Is(err, tenancy.ErrNotHere) ||
		errors.Is(err, tenancy.ErrWrongOrganization) || errors.Is(err, tenancy.ErrGone) || errors.Is(err, tenancy.ErrNotFound) || errors.Is(err, tenancy.ErrNoScope)
}

// ownerActive says, with nil, that the Organization that owns a server is active. A join grants access, and a suspension stops new
// grants, so an Organization that is suspended (or ending) is refused like any other failure; so is one the service cannot look up,
// for a service without the means to look it up grants nothing.
func (s *Service) ownerActive(ctx context.Context, owner uuid.UUID) error {
	if s.orgByID == nil {
		return errRefused
	}
	org, err := s.orgByID(ctx, owner)
	if err != nil {
		return gone(err)
	}
	if org.State() != tenancy.Active {
		return errRefused
	}
	return nil
}

// roleCodeOwner finds who owns the server a code names, which says in which transaction the code is tried. A code that is not there,
// or names another server than its text does, is refused after the work a code that is there costs.
func (s *Service) roleCodeOwner(ctx context.Context, parsed parsedToken) (uuid.UUID, error) {
	var owner uuid.UUID
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		row, err := roledb.New(tx).GetRoleJoinTarget(ctx, parsed.id)
		if tenancy.IsNoRows(err) || (err == nil && row.ServerID != parsed.org) {
			sameVerifier(verifier(purposeRoleJoin, parsed.secret), s.dummyVerifier)
			return errRefused
		}
		if err == nil && row.OwnerOrgID != nil {
			owner = *row.OwnerOrgID
		}
		return err
	})
	return owner, err
}

// joinRole takes the code's use and records the replica pending, in the transaction of the server's owner.
func (s *Service) joinRole(ctx context.Context, owner uuid.UUID, parsed parsedToken, key []byte, role string, versions []string) (RoleJoined, error) {
	replica, err := uuid.NewV7()
	if err != nil {
		return RoleJoined{}, err
	}
	var out RoleJoined
	ierr := s.inRole(ctx, owner, func(ctx context.Context, rt roleTx) ([]roleEntry, error) {
		q := roledb.New(rt.tx)
		srv, lerr := lockedServer(ctx, q, owner, parsed.org)
		if lerr != nil {
			return nil, errRefused
		}
		if err := s.takeRoleCodeUse(ctx, rt, srv, parsed, role); err != nil {
			return nil, err
		}
		now := s.clock.Now()
		expires := now.Add(RoleKeyLife)
		ierr := q.InsertRoleReplica(ctx, roledb.InsertRoleReplicaParams{ID: replica, ServerID: srv.ID, PublicKey: key, KeyExpiresAt: expires, Versions: versions, Now: now})
		if tenancy.IsDuplicate(ierr) {
			return nil, errRefused
		}
		if ierr != nil {
			return nil, ierr
		}
		out = RoleJoined{Replica: replica, Server: srv.ID, Role: srv.Role, State: RoleReplicaPending, KeyVersion: 1, KeyExpiresAt: expires, Fingerprint: RoleKeyFingerprint(key)}
		return []roleEntry{{kind: KindRoleReplicaJoined, target: entry.Ref{Kind: "replica", ID: replica},
			facts: map[string]any{"server": srv.ID, "replica": replica, "key_version": int64(1), "versions": int64(len(versions))}}}, nil
	})
	return out, ierr
}

// takeRoleCodeUse checks the code against the secret in its text and takes one of its uses, under the code's row lock. Whatever is
// wrong, the answer is errRefused, after the same comparison: the secret, a voided, used up or expired code, a revoked server, a role
// that is not the server's, and a server that holds as many replicas as it may.
func (s *Service) takeRoleCodeUse(ctx context.Context, rt roleTx, srv RoleServer, parsed parsedToken, role string) error {
	q := roledb.New(rt.tx)
	row, err := q.ReadRoleJoinCode(ctx, roledb.ReadRoleJoinCodeParams{ID: parsed.id, ServerID: srv.ID})
	if tenancy.IsNoRows(err) {
		sameVerifier(verifier(purposeRoleJoin, parsed.secret), s.dummyVerifier)
		return errRefused
	}
	if err != nil {
		return err
	}
	plain, err := rt.open(ctx, s.cols.roleCode, row.ID, row.VerifierSealed)
	if err != nil {
		return err
	}
	now := s.clock.Now()
	if !sameVerifier(verifier(purposeRoleJoin, parsed.secret), plain) || row.VoidedAt != nil || row.UsesLeft < 1 || !now.Before(row.ExpiresAt) ||
		srv.State == RoleServerRevoked || srv.Role != role {
		return errRefused
	}
	n, err := q.CountRoleReplicas(ctx, roledb.CountRoleReplicasParams{ServerID: srv.ID, PendingBefore: s.clock.Now().Add(-RolePendingLife), RowLimit: MaxRoleReplicas})
	if err != nil {
		return err
	}
	used, err := q.UseRoleJoinCode(ctx, roledb.UseRoleJoinCodeParams{ID: row.ID, Now: now})
	if n >= MaxRoleReplicas || err != nil || used != 1 {
		return errors.Join(errRefused, err)
	}
	return nil
}

// replicaChange is a change to one replica of a server of the owner, made under the replica's row lock.
type replicaChange struct {
	id uuid.UUID
	// to is the state the replica moves to, and kind the entry that records it.
	to   string
	kind entry.Kind
	// check refuses the change, under the lock, before anything is compared with the state: nil for none.
	check func(r roledb.KernelRoleReplica) error
	// already says whether the replica is already as the change would leave it: nothing is then changed or recorded.
	already func(r roledb.KernelRoleReplica) bool
	// apply makes the change and returns the facts of its entry besides the server and the replica.
	apply func(ctx context.Context, q *roledb.Queries, r roledb.KernelRoleReplica) (map[string]any, error)
}

// changeReplica applies the change to the replica's row, locked first so changes to it take their turns, and returns the replica as
// it stands after.
func (o roleOps) changeReplica(ctx context.Context, c replicaChange) (RoleReplica, error) {
	var out RoleReplica
	err := o.run(ctx, func(ctx context.Context, rt roleTx) ([]roleEntry, error) {
		q := roledb.New(rt.tx)
		row, err := q.LockRoleReplica(ctx, c.id)
		if tenancy.IsNoRows(err) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		if _, err = ownedServer(ctx, q, o.owner, row.ServerID); err != nil {
			return nil, err
		}
		if c.check != nil {
			if err = c.check(row); err != nil {
				return nil, err
			}
		}
		if c.already(row) {
			out = replicaOf(row)
			return nil, errRoleNoChange
		}
		if !RoleReplicaMoveAllowed(row.State, c.to) {
			return nil, ErrRoleState
		}
		facts, err := c.apply(ctx, q, row)
		if err != nil {
			return nil, err
		}
		after, err := q.GetRoleReplica(ctx, c.id)
		if err != nil {
			return nil, err
		}
		out = replicaOf(after)
		facts["server"], facts["replica"] = row.ServerID, c.id
		return []roleEntry{{kind: c.kind, target: entry.Ref{Kind: "replica", ID: c.id}, facts: facts}}, nil
	})
	return out, err
}

// roleManagerKind says whether an actor of the kind may issue or void a join code, or revoke or refuse what a server of the owner holds: an operator, or the system,
// for a platform-run server; a person, a service or an agent of the Organization for its own. A caller of another kind is refused
// in words, not by a database check.
func roleManagerKind(owner uuid.UUID, k entry.ActorKind) bool {
	if owner == uuid.Nil {
		return k == entry.ActorOperator || k == entry.ActorSystem
	}
	return k == entry.ActorPerson || k == entry.ActorService || k == entry.ActorAgent
}

// roleManager says whether the caller of the context may issue, void, revoke or refuse for the owner.
func roleManager(ctx context.Context, owner uuid.UUID) bool {
	who, ok := entry.ActorFrom(ctx)
	return ok && roleManagerKind(owner, who.Kind)
}

// roleConfirmerKind says whether an actor of the kind may confirm a replica of a server of the owner: a member of the owning
// Organization for a customer-run server; an operator or the system for a platform-run one. The system never confirms for a
// customer: the customer's own person compares the fingerprint.
func roleConfirmerKind(owner uuid.UUID, k entry.ActorKind) bool {
	if owner == uuid.Nil {
		return k == entry.ActorOperator || k == entry.ActorSystem
	}
	return k == entry.ActorPerson
}

// confirm confirms the fingerprint of a pending replica's key, as the person who compared it (a member of the owning
// Organization for a customer-run server, an operator for a platform-run one): the replica is active, and the entry names the
// person. The fingerprint given is the one the person read on the role server: it must be the replica's key's (ErrRoleFingerprint),
// and is compared before anything else, even for a replica that is active. A replica that is active is left as it is.
func (o roleOps) confirm(ctx context.Context, replica uuid.UUID, fingerprint string) (RoleReplica, error) {
	s, owner := o.s, o.owner
	who, ok := entry.ActorFrom(ctx)
	if !ok || !roleConfirmerKind(owner, who.Kind) {
		return RoleReplica{}, ErrRoleActor
	}
	kind := string(who.Kind)
	return o.changeReplica(ctx, replicaChange{
		id: replica, to: RoleReplicaActive, kind: KindRoleReplicaConfirmed,
		check: func(r roledb.KernelRoleReplica) error {
			if !sameFingerprint(fingerprint, RoleKeyFingerprint(r.PublicKey)) {
				return ErrRoleFingerprint
			}
			if r.State == RoleReplicaPending && r.CreatedAt.Before(s.clock.Now().Add(-RolePendingLife)) {
				return ErrRoleState
			}
			return nil
		},
		already: func(r roledb.KernelRoleReplica) bool { return r.State == RoleReplicaActive },
		apply: func(ctx context.Context, q *roledb.Queries, r roledb.KernelRoleReplica) (map[string]any, error) {
			n, err := q.ConfirmRoleReplica(ctx, roledb.ConfirmRoleReplicaParams{ID: r.ID, Now: s.clock.Now(), ByKind: &kind, By: &who.Ref})
			if err != nil || n != 1 {
				return nil, errors.Join(ErrRoleState, err)
			}
			return map[string]any{"key_version": int64(r.KeyVersion), "fingerprint": RoleKeyFingerprint(r.PublicKey)}, nil
		},
	})
}

// RejectRoleReplica refuses a pending replica: it is revoked and never active. A replica that is already refused is left as it is;
// one that is active is revoked, not rejected (ErrRoleState).
func (o roleOps) reject(ctx context.Context, replica uuid.UUID) (RoleReplica, error) {
	return o.revokeReplica(ctx, replica, KindRoleReplicaRejected, RoleRevokedRejected, func(r roledb.KernelRoleReplica) bool {
		return r.State == RoleReplicaRevoked && r.RevokeReason != nil && *r.RevokeReason == RoleRevokedRejected
	})
}

// RevokeRoleReplica revokes a replica: it is refused from the commit on. A replica that is revoked already is left as it is, and
// nothing is recorded again.
func (o roleOps) revoke(ctx context.Context, replica uuid.UUID) (RoleReplica, error) {
	return o.revokeReplica(ctx, replica, KindRoleReplicaRevoked, RoleRevokedByPerson, func(r roledb.KernelRoleReplica) bool { return r.State == RoleReplicaRevoked })
}

func (o roleOps) revokeReplica(ctx context.Context, replica uuid.UUID, kind entry.Kind, reason string, already func(roledb.KernelRoleReplica) bool) (RoleReplica, error) {
	s, owner := o.s, o.owner
	if !roleManager(ctx, owner) {
		return RoleReplica{}, ErrRoleActor
	}
	return o.changeReplica(ctx, replicaChange{
		id: replica, to: RoleReplicaRevoked, kind: kind, already: already,
		apply: func(ctx context.Context, q *roledb.Queries, r roledb.KernelRoleReplica) (map[string]any, error) {
			if kind == KindRoleReplicaRejected && r.State != RoleReplicaPending {
				return nil, ErrRoleState
			}
			n, err := q.RevokeRoleReplica(ctx, roledb.RevokeRoleReplicaParams{ID: r.ID, Now: s.clock.Now(), Reason: reason})
			if err != nil || n != 1 {
				return nil, errors.Join(ErrRoleState, err)
			}
			return map[string]any{}, nil
		},
	})
}

// rejectPending refuses every replica of a server of the owner that is pending, at most MaxRoleReplicas (all a server may hold),
// in one transaction and with one entry that says how many: one code that leaked cannot oblige the owner to refuse them one by one.
// It only takes access away, so it needs no step-up. A server with none pending is left as it is.
func (o roleOps) rejectPending(ctx context.Context, server uuid.UUID) (int64, error) {
	s, owner := o.s, o.owner
	if !roleManager(ctx, owner) {
		return 0, ErrRoleActor
	}
	var count int64
	err := o.run(ctx, func(ctx context.Context, rt roleTx) ([]roleEntry, error) {
		q := roledb.New(rt.tx)
		if _, err := lockedServer(ctx, q, owner, server); err != nil {
			return nil, err
		}
		n, err := q.RejectPendingRoleReplicas(ctx, roledb.RejectPendingRoleReplicasParams{ServerID: server, Now: s.clock.Now(), PendingBefore: s.clock.Now().Add(-RolePendingLife), RowLimit: MaxRoleReplicas})
		if err != nil {
			return nil, err
		}
		count = n
		if n == 0 {
			return nil, errRoleNoChange
		}
		return []roleEntry{{kind: KindRolePendingRejected, target: entry.Ref{Kind: "server", ID: server}, facts: map[string]any{"server": server, "replicas": n}}}, nil
	})
	return count, err
}

// RevokeRoleServer revokes a server of the owner and every replica of it, in one transaction: none of them is accepted from the
// commit on, and the server takes no code or replica. A server that is revoked already is left as it is.
func (o roleOps) revokeServer(ctx context.Context, server uuid.UUID) (RoleServer, error) {
	s, owner := o.s, o.owner
	if !roleManager(ctx, owner) {
		return RoleServer{}, ErrRoleActor
	}
	var out RoleServer
	err := o.run(ctx, func(ctx context.Context, rt roleTx) ([]roleEntry, error) {
		q := roledb.New(rt.tx)
		srv, err := lockedServer(ctx, q, owner, server)
		if err != nil {
			return nil, err
		}
		if srv.State == RoleServerRevoked {
			out = srv
			return nil, errRoleNoChange
		}
		if !RoleServerMoveAllowed(srv.State, RoleServerRevoked) {
			return nil, ErrRoleState
		}
		now := s.clock.Now()
		if n, rerr := q.RevokeRoleServer(ctx, roledb.RevokeRoleServerParams{ID: server, Now: now, Reason: RoleRevokedByPerson}); rerr != nil || n != 1 {
			return nil, errors.Join(ErrRoleState, rerr)
		}
		replicas, err := q.RevokeRoleServerReplicas(ctx, roledb.RevokeRoleServerReplicasParams{ServerID: server, Now: now, Reason: RoleRevokedWithServer})
		if err != nil {
			return nil, err
		}
		after, err := ownedServer(ctx, q, owner, server)
		if err != nil {
			return nil, err
		}
		out = after
		return []roleEntry{{kind: KindRoleServerRevoked, target: entry.Ref{Kind: "server", ID: server}, facts: map[string]any{"server": server, "replicas": replicas, "reason": RoleRevokedByPerson}}}, nil
	})
	return out, err
}

// SweepRoleCodes removes at most roleSweepBatch join codes that expired a day ago or more, as many replicas still pending after RolePendingLife,
// and as many replicas revoked roleReplicaKept ago or more, skipping a row another transaction holds.
// Sweep calls it; a code that waits for it is already refused, so nothing waits on correctness.
func (s *Service) SweepRoleCodes(ctx context.Context) error {
	return s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := roledb.New(tx)
		now := s.clock.Now()
		if _, err := q.SweepRoleJoinCodes(ctx, roledb.SweepRoleJoinCodesParams{Before: now.Add(-roleCodeKept), RowLimit: roleSweepBatch}); err != nil {
			return fmt.Errorf("remove the expired join codes of role servers: %w", err)
		}
		if _, err := q.SweepPendingRoleReplicas(ctx, roledb.SweepPendingRoleReplicasParams{Before: now.Add(-RolePendingLife), RowLimit: roleSweepBatch}); err != nil {
			return fmt.Errorf("remove the replicas of role servers that were never confirmed: %w", err)
		}
		if _, err := q.SweepRoleReplicas(ctx, roledb.SweepRoleReplicasParams{Before: now.Add(-roleReplicaKept), RowLimit: roleSweepBatch}); err != nil {
			return fmt.Errorf("remove the old revoked replicas of role servers: %w", err)
		}
		return nil
	})
}

// RevokeOwnerRoleServers revokes a batch of the servers an Organization owns, and every replica of them, in the transaction given
// (the Organization's deletion); it says whether none is left. A server's record is kept: the erasure the Organization is owed is
// asked of the server later.
func revokeOwnerRoleServers(ctx context.Context, tx tenancy.Tx, org uuid.UUID, now time.Time) (done bool, err error) {
	q := roledb.New(tx)
	ids, err := q.RevokeOwnerRoleServers(ctx, roledb.RevokeOwnerRoleServersParams{OwnerOrgID: &org, Now: now, RowLimit: roleServerBatch})
	if err != nil {
		return false, err
	}
	if len(ids) > 0 {
		if _, err = q.RevokeServersReplicas(ctx, roledb.RevokeServersReplicasParams{ServerIds: ids, Now: now, Reason: RoleRevokedWithOrg}); err != nil {
			return false, err
		}
		return false, nil
	}
	live, err := q.AnyLiveOwnerRoleServer(ctx, &org)
	return !live, err
}
