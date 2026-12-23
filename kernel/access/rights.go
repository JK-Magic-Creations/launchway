package access

import (
	"container/list"
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// RightsBudget is the most memory, in bytes, a server keeps members' rights in. Past it the rights used least recently are
// forgotten first, and read again from the database when they are needed.
const RightsBudget = 4 << 20

// rightSize is what one kept right costs, counted generously: the key, the role, the times and the list's links.
const rightSize = 192

// memberKey names a holder of rights in an Organization: a member, or (service set) one of its service accounts, which holds a role
// of its own. A member's id and a service account's are never the same, but the kind keeps the two apart without relying on it.
type memberKey struct {
	org, member uuid.UUID
	service     bool
}

// right is the role a member held when it was read, and when the server read it.
type right struct {
	key    memberKey
	role   string
	readAt time.Time
}

// rights are the members' rights a server keeps: a list from the most to the least recently used, within a budget of bytes. It is
// guarded by the cache's lock. The feed of people tells it when a member's role or an Organization changed: what it held is
// dropped, and a read of the database that began before the drop is not kept (the epoch), because it may predate the change.
type rights struct {
	budget int
	order  *list.List
	byKey  map[memberKey]*list.Element
	epoch  uint64
}

func newRights(budget int) *rights {
	return &rights{budget: budget, order: list.New(), byKey: map[memberKey]*list.Element{}}
}

// empty forgets every right, and every read under way.
func (r *rights) empty() {
	r.order.Init()
	r.byKey = map[memberKey]*list.Element{}
	r.epoch++
}

// dropMember forgets a member's right, and every read under way.
func (r *rights) dropMember(k memberKey) {
	if e, ok := r.byKey[k]; ok {
		r.order.Remove(e)
		delete(r.byKey, k)
	}
	r.epoch++
}

// dropOrg forgets the rights of every member of an Organization, and every read under way.
func (r *rights) dropOrg(org uuid.UUID) {
	for k, e := range r.byKey {
		if k.org == org {
			r.order.Remove(e)
			delete(r.byKey, k)
		}
	}
	r.epoch++
}

// get returns a right kept for the member that was read less than maxAge ago, and marks it used.
func (r *rights) get(k memberKey, now time.Time) (string, bool) {
	e, ok := r.byKey[k]
	if !ok {
		return "", false
	}
	v, isRight := e.Value.(*right)
	if !isRight || now.Before(v.readAt) || now.Sub(v.readAt) >= maxAge {
		return "", false
	}
	r.order.MoveToFront(e)
	return v.role, true
}

// put keeps a right read in the epoch given, unless something was dropped since, and forgets the least used past the budget.
func (r *rights) put(v *right, epoch uint64) {
	if epoch != r.epoch {
		return
	}
	if e, ok := r.byKey[v.key]; ok {
		e.Value = v
		r.order.MoveToFront(e)
		return
	}
	r.byKey[v.key] = r.order.PushFront(v)
	for r.order.Len()*rightSize > r.budget {
		last := r.order.Back()
		if lv, ok := last.Value.(*right); ok {
			delete(r.byKey, lv.key)
		}
		r.order.Remove(last)
	}
}

// role returns the right the memory holds for the member, while the memory is trusted.
func (c *cache) role(k memberKey) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.clock.Now()
	if !c.trustedLocked(now) {
		return "", false
	}
	return c.rights.get(k, now)
}

// rightsEpoch returns the epoch a read of a member's right starts in.
func (c *cache) rightsEpoch() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rights.epoch
}

// putRole keeps a right read from the database in the epoch given.
func (c *cache) putRole(v *right, epoch uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rights.put(v, epoch)
}

// errNotMember is a principal that is no active member of the Organization.
var errNotMember = errors.New("access: not a member")

// roleOf finds the role of a member of an Organization: in memory while it is trusted and young, else in the database through the
// capped reads.
func (s *Service) roleOf(ctx context.Context, org, member uuid.UUID) (string, error) {
	return s.holderRole(ctx, memberKey{org: org, member: member})
}

// serviceRoleOf finds the role of an active service account of an Organization, as roleOf does for a member.
func (s *Service) serviceRoleOf(ctx context.Context, org, account uuid.UUID) (string, error) {
	return s.holderRole(ctx, memberKey{org: org, member: account, service: true})
}

// holderRole is the role of the member or the service account the key names, if it is active.
func (s *Service) holderRole(ctx context.Context, k memberKey) (string, error) {
	org, member := k.org, k.member
	if role, ok := s.cache.role(k); ok {
		return role, nil
	}
	release, ok := s.fallback.takeKnown(ctx)
	if !ok {
		return "", ErrBusy
	}
	defer release()
	epoch := s.cache.rightsEpoch()
	readAt := s.clock.Now()
	var role string
	err := s.door.Org(ctx, org, true, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (err error) {
		if k.service {
			role, err = readServiceRole(ctx, tx, org, member)
		} else {
			role, err = readMemberRole(ctx, tx, org, member)
		}
		return err
	})
	if errors.Is(err, tenancy.ErrNotFound) || errors.Is(err, tenancy.ErrGone) {
		return "", errNotMember
	}
	if err != nil {
		return "", err
	}
	s.cache.putRole(&right{key: k, role: role, readAt: readAt}, epoch)
	return role, nil
}

// readMemberRole is the role of an active member, in the transaction given: errNotMember for one that is not there or not active.
func readMemberRole(ctx context.Context, tx tenancy.Tx, org, member uuid.UUID) (string, error) {
	row, err := memberdb.New(tx).GetMember(ctx, memberdb.GetMemberParams{OrgID: org, ID: member})
	switch {
	case tenancy.IsNoRows(err):
		return "", errNotMember
	case err != nil:
		return "", err
	case row.State != "active":
		return "", errNotMember
	}
	return row.Role, nil
}

// readServiceRole is the role of an active service account, in the transaction given: errNotMember for one that is not there or
// disabled.
func readServiceRole(ctx context.Context, tx tenancy.Tx, org, account uuid.UUID) (string, error) {
	row, err := tokendb.New(tx).GetServiceAccount(ctx, tokendb.GetServiceAccountParams{OrgID: org, ID: account})
	switch {
	case tenancy.IsNoRows(err):
		return "", errNotMember
	case err != nil:
		return "", err
	case row.State != "active":
		return "", errNotMember
	}
	return row.Role, nil
}

// Authorize is the API's Authorizer. Its rules, closed:
//   - An operator, signed in with a session, may call the operators' routes outside any Organization, each of which names a
//     permission held in the installation; never a route of an Organization: an operator does not reach into an Organization's
//     data.
//   - A person, signed in with a session bound to an Organization, may call that Organization's routes whose permission their
//     member's role holds (the contract's catalogue), and the routes of their own account outside any Organization, which name no
//     permission.
//   - A Station, by a request it signed, may call the routes of its own Organization that name PermissionStationWork, and nothing
//     else.
//   - An API token (Via token) may call the routes of its own Organization whose permission both its grant (the role it was made with)
//     and its holder's role now hold: a member's token the member's current role, a service account's token the account's, which
//     must still be active. Never a route outside an Organization.
//   - A replica of a role server, by a request it signed, may call the routes outside any Organization that name a permission of
//     replicas: roles.replica for the routes every replica calls and roles.replica.<kind> for those of its server's kind. A
//     replica that is pending may read itself and nothing else, and one whose key ended within the grace may read itself and rotate;
//     every other route needs an active replica with a key within its life.
//   - Asked inside a unit of work (AuthorizeIn), the same rules are answered in the unit's transaction, and only for members and
//     service accounts, by session or token (roleInUnit).
//   - Nothing else is allowed. A member's role is read from the database, or from memory while the feed is fresh; when neither
//     can answer, the request is refused as unavailable, never allowed.
func (s *Service) Authorize(ctx context.Context, req api.AuthzRequest) error {
	return s.decide(ctx, nil, req)
}

// errFollows is the answer to a question inside a unit on a copy of the database.
var errFollows = errors.New("access: a permission is asked inside a unit of work on a copy that follows the database, where what has ended may still stand")

// AuthorizeIn is Authorize for a question asked inside a unit of work. The unit must stand and be of the Organization of the request and of
// the principal. One that only reads may be on a copy that follows the database, where what has ended still stands, so the database it is on is
// asked first: a copy, and one that does not say, is an error and never an answer.
func (s *Service) AuthorizeIn(ctx context.Context, u *work.Unit, req api.AuthzRequest) error {
	if err := u.Err(); err != nil {
		return err
	}
	if u.ReadOnly() {
		if err := notACopy(accessdb.New(u.Tx()).FollowsAnother(ctx)); err != nil {
			return err
		}
	}
	org := u.Organization()
	if req.Organization.IsZero() || req.Organization.ID() != org || req.Principal.Organization != org.String() || req.OperationID == "gitTransport" {
		return api.ErrDenied
	}
	return s.decide(ctx, u, req)
}

// MemberHolds says whether an active member of the unit's Organization holds a permission by their role, whoever the unit's actor is
// (api.MemberAuthorizer). It is answered as AuthorizeIn is: in the unit's transaction, and never on a copy that follows the database.
func (s *Service) MemberHolds(ctx context.Context, u *work.Unit, member uuid.UUID, permission string) (bool, error) {
	if err := u.Err(); err != nil {
		return false, err
	}
	if u.ReadOnly() {
		if err := notACopy(accessdb.New(u.Tx()).FollowsAnother(ctx)); err != nil {
			return false, err
		}
	}
	err := s.roleInUnit(ctx, u, api.Principal{Kind: entry.ActorPerson, ID: member}, permission)
	if errors.Is(err, api.ErrDenied) {
		return false, nil
	}
	return err == nil, err
}

func notACopy(follows bool, err error) error {
	if err == nil && follows {
		return errFollows
	}
	return err
}

// decide is both answers: which callers may be asked about at all is one list, and only where the grant and the role are read differs. u is
// nil outside a unit. Inside one, what AuthorizeIn refused leaves a deploy key and a replica nothing they hold, so neither is read.
func (s *Service) decide(ctx context.Context, u *work.Unit, req api.AuthzRequest) error {
	p := req.Principal
	if p.Kind == entry.ActorDeployKey {
		return s.authorizeDeployKey(ctx, p, req)
	}
	if p.Kind == entry.ActorItem {
		return authorizeItem(p, req)
	}
	if role, err := s.authorizeRole(ctx, p, req); role {
		return err
	}
	if p.TokenRef == uuid.Nil {
		return api.ErrDenied
	}
	switch p.Via {
	case entry.ViaStation:
		if p.Kind != entry.ActorStation {
			return api.ErrDenied
		}
		return authorizeStation(p, req)
	case entry.ViaToken:
		return s.authorizeToken(ctx, u, p, req)
	case entry.ViaSession:
		return s.authorizeSession(ctx, u, p, req)
	}
	return api.ErrDenied
}

// authorizeSession decides for a caller that came in with a session.
func (s *Service) authorizeSession(ctx context.Context, u *work.Unit, p api.Principal, req api.AuthzRequest) error {
	switch {
	case p.Operator():
		if !req.Organization.IsZero() || p.Organization != "" || req.Permission == "" {
			return api.ErrDenied
		}
		return nil
	case p.Kind == entry.ActorPerson && req.Organization.IsZero():
		if req.Permission != "" {
			return api.ErrDenied
		}
		return nil
	case p.Kind == entry.ActorPerson:
		return s.authorizeMember(ctx, u, p, req)
	}
	return api.ErrDenied
}

// authorizeMember decides for a person on a route of an Organization: their session is bound to it, and their member's role holds
// the route's permission.
func (s *Service) authorizeMember(ctx context.Context, u *work.Unit, p api.Principal, req api.AuthzRequest) error {
	org := req.Organization.ID()
	if p.Organization != org.String() || req.Permission == "" {
		return api.ErrDenied
	}
	if u != nil {
		return s.roleInUnit(ctx, u, p, req.Permission)
	}
	role, err := s.roleOf(ctx, org, p.ID)
	if errors.Is(err, errNotMember) {
		return api.ErrDenied
	}
	if err != nil {
		return err
	}
	if !s.holds[role][req.Permission] {
		return api.ErrDenied
	}
	if req.OperationID == "gitTransport" {
		return s.sshKeyStands(ctx, p.TokenRef)
	}
	return nil
}

// sshKeyStands refuses (api.ErrDenied) a person's Git transfer over SSH whose key was removed since: over SSH the principal names the key
// where a session's names the session (SSHPrincipal), and no other transfer comes in as one. Each question is a read of the database.
func (s *Service) sshKeyStands(ctx context.Context, key uuid.UUID) error {
	release, ok := s.fallback.takeKnown(ctx)
	if !ok {
		return ErrBusy
	}
	defer release()
	return s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := accessdb.New(tx).GetSSHKeyPerson(ctx, key)
		if tenancy.IsNoRows(err) {
			return api.ErrDenied
		}
		return err
	})
}

// authorizeToken decides for an API token on a route of an Organization: the token is bound to it, is still live, and both the role
// it was made with (its grant) and the role its holder holds now have the route's permission. The holder's role is read here, on every
// request, because the check of the token itself (verifyToken) does not say whether the holder is still active or what its role is.
func (s *Service) authorizeToken(ctx context.Context, u *work.Unit, p api.Principal, req api.AuthzRequest) error {
	if req.Delegation != nil {
		return s.authorizeDelegated(ctx, req)
	}
	if req.Organization.IsZero() || req.Permission == "" {
		return api.ErrDenied
	}
	org := req.Organization.ID()
	if p.Organization != org.String() {
		return api.ErrDenied
	}
	if u != nil {
		return s.roleInUnit(ctx, u, p, req.Permission)
	}
	grant, err := s.grantOf(ctx, org, p.TokenRef)
	if errors.Is(err, errTokenRefused) {
		return api.ErrDenied
	}
	if err != nil {
		return err
	}
	var held string
	switch p.Kind {
	case entry.ActorPerson:
		held, err = s.roleOf(ctx, org, p.ID)
	case entry.ActorService, entry.ActorAgent:
		held, err = s.serviceRoleOf(ctx, org, p.ID)
	default:
		return api.ErrDenied
	}
	if errors.Is(err, errNotMember) {
		return api.ErrDenied
	}
	if err != nil {
		return err
	}
	if !s.holds[grant][req.Permission] || !s.holds[held][req.Permission] {
		return api.ErrDenied
	}
	return nil
}

// roleInUnit is the answer for a member or a service account when the question is asked inside a unit of work: the token's grant and the
// holder's role are read in the unit's own transaction, which is bound to the Organization, so no second connection is taken while the unit
// holds one. It is as strict as the answer outside: a token this server is ending or the feed told of is refused before the read, and a
// memory that is trusted and says the role holds less refuses too. What is read here is never kept: the unit may yet roll back the change
// that made it so.
func (s *Service) roleInUnit(ctx context.Context, u *work.Unit, p api.Principal, permission string) error {
	service := p.Kind == entry.ActorService || p.Kind == entry.ActorAgent
	if !service && p.Kind != entry.ActorPerson {
		return api.ErrDenied
	}
	org, tx := u.Organization(), u.Tx()
	if p.Via == entry.ViaToken {
		if s.cache.tokenEnded(p.TokenRef) {
			return api.ErrDenied
		}
		if err := s.liveGrant(ctx, tx, org, p.TokenRef, permission); err != nil {
			return deniedNotMember(err)
		}
	}
	k := memberKey{org: org, member: p.ID, service: service}
	if role, ok := s.cache.role(k); ok && !s.holds[role][permission] {
		return api.ErrDenied
	}
	read := readMemberRole
	if service {
		read = readServiceRole
	}
	role, err := read(ctx, tx, org, p.ID)
	if err != nil {
		return deniedNotMember(err)
	}
	if !s.holds[role][permission] {
		return api.ErrDenied
	}
	return nil
}

func deniedNotMember(err error) error {
	if errors.Is(err, errNotMember) {
		return api.ErrDenied
	}
	return err
}

// dropMember forgets what this server knew of a member's rights, after a change it made.
func (c *cache) dropMember(k memberKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rights.dropMember(k)
}

// DecidesPerOperation says that the server's own Authorizer reads the operation's id: a replica of limited standing is limited by an
// allow-list of operations, so the list of tools is asked about each tool, not about each group of permission and safety.
func (*Service) DecidesPerOperation() bool { return true }
