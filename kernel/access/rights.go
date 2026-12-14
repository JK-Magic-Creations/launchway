package access

import (
	"container/list"
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// RightsBudget is the most memory, in bytes, a server keeps members' rights in. Past it the rights used least recently are
// forgotten first, and read again from the database when they are needed.
const RightsBudget = 4 << 20

// rightSize is what one kept right costs, counted generously: the key, the role, the times and the list's links.
const rightSize = 192

// memberKey names a member of an Organization.
type memberKey struct{ org, member uuid.UUID }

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
	k := memberKey{org: org, member: member}
	if role, ok := s.cache.role(k); ok {
		return role, nil
	}
	release, ok := s.fallback.take(ctx)
	if !ok {
		return "", ErrBusy
	}
	defer release()
	epoch := s.cache.rightsEpoch()
	readAt := s.clock.Now()
	var role string
	err := s.door.Org(ctx, org, true, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) error {
		row, err := memberdb.New(tx).GetMember(ctx, memberdb.GetMemberParams{OrgID: org, ID: member})
		switch {
		case tenancy.IsNoRows(err):
			return errNotMember
		case err != nil:
			return err
		case row.State != "active":
			return errNotMember
		}
		role = row.Role
		return nil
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

// Authorize is the API's Authorizer. Its rules, closed:
//   - An operator, signed in with a session, may call the operators' routes outside any Organization, each of which names a
//     permission held in the installation; never a route of an Organization: an operator does not reach into an Organization's
//     data.
//   - A person, signed in with a session bound to an Organization, may call that Organization's routes whose permission their
//     member's role holds (the contract's catalogue), and the routes of their own account outside any Organization, which name no
//     permission.
//   - A Station, by a request it signed, may call the routes of its own Organization that name PermissionStationWork, and nothing
//     else.
//   - Nothing else is allowed. A member's role is read from the database, or from memory while the feed is fresh; when neither
//     can answer, the request is refused as unavailable, never allowed.
func (s *Service) Authorize(ctx context.Context, req api.AuthzRequest) error {
	p := req.Principal
	if p.Kind == entry.ActorStation && p.Via == entry.ViaStation && p.TokenRef != uuid.Nil {
		return authorizeStation(p, req)
	}
	if p.Via != entry.ViaSession || p.TokenRef == uuid.Nil {
		return api.ErrDenied
	}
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
		return s.authorizeMember(ctx, p, req)
	}
	return api.ErrDenied
}

// authorizeMember decides for a person on a route of an Organization: their session is bound to it, and their member's role holds
// the route's permission.
func (s *Service) authorizeMember(ctx context.Context, p api.Principal, req api.AuthzRequest) error {
	org := req.Organization.ID()
	if p.Organization != org.String() || req.Permission == "" {
		return api.ErrDenied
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
	return nil
}

// dropMember forgets what this server knew of a member's rights, after a change it made.
func (c *cache) dropMember(k memberKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rights.dropMember(k)
}
