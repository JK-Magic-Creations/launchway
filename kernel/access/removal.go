package access

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/roledb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/stationdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The kinds of the entries about members who leave. Neither holds a name: the entry names the member's id, which stays when the name goes.
const (
	KindMemberRemoved       entry.Kind = "access.member.removed"
	KindFormerNameForgotten entry.Kind = "access.member.name_forgotten"
)

const invitationMemberRemoved = "inviter_removed"

// ErrHostMade refuses a change of a member who was made by the host's command: only the host changes or removes them. The database holds this too.
var ErrHostMade = errors.New("access: the member was made by the host's command")

func removalSpecs() []entry.Spec {
	count := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldInt} }
	return []entry.Spec{
		{Kind: KindMemberRemoved, Explain: "A member was removed from the Organization: their sessions, API tokens, links to accounts at identity providers and open invitations and join codes in it ended.", Fields: []entry.Field{
			{Name: "role", Type: entry.FieldString, Max: 40}, count("sessions_ended"), count("tokens_ended"), count("accounts_unlinked"), count("invitations_withdrawn"), count("join_codes_voided"),
		}},
		{Kind: KindFormerNameForgotten, Explain: "The name of a member who had left was removed at an Owner's request."},
	}
}

// mayChange refuses a change of a member, or of the role they have, by a member who does not hold every right the roles hold: the
// permission to manage members alone does not let anyone make, demote or remove an Owner. The Owners are locked first, as every change
// of a member does, so what is read here stays true until the change is made. It returns the Owners and the member, locked.
func (s *Service) mayChange(ctx context.Context, tx tenancy.Tx, org, by, member uuid.UUID, roles ...string) ([]uuid.UUID, memberdb.LockLeavingMemberRow, error) {
	q := memberdb.New(tx)
	owners, err := lockOwners(ctx, q, org)
	if err != nil {
		return nil, memberdb.LockLeavingMemberRow{}, err
	}
	caller, err := q.GetMember(ctx, memberdb.GetMemberParams{OrgID: org, ID: by})
	if tenancy.IsNoRows(err) || err == nil && caller.State != "active" {
		return nil, memberdb.LockLeavingMemberRow{}, ErrNotFound
	}
	if err != nil {
		return nil, memberdb.LockLeavingMemberRow{}, err
	}
	row, err := q.LockLeavingMember(ctx, memberdb.LockLeavingMemberParams{OrgID: org, ID: member})
	if tenancy.IsNoRows(err) {
		return nil, row, ErrNotFound
	}
	if err != nil {
		return nil, row, err
	}
	for _, role := range append(roles, row.Role) {
		if !s.roleWithin(role, caller.Role) {
			return nil, row, ErrBeyondOwnRole
		}
	}
	if row.Origin == originHost {
		return nil, row, ErrHostMade
	}
	return owners, row, nil
}

// mayLeave refuses the removal of the last Owner, and of one without whom no Owner could sign in.
func mayLeave(ctx context.Context, tx tenancy.Tx, org uuid.UUID, owners []uuid.UUID, member uuid.UUID, role string) error {
	if role == RoleOwner && len(owners) <= 1 {
		return ErrLastOwner
	}
	// Asked while the member can still sign in: afterward nobody could tell an Owner who had a way in from one who had none.
	return ownersKeepWayIn(ctx, tx, org, owners, member, role)
}

// RemoveMember removes a member from the Organization the transaction is bound to, by another member or by themselves, and is the one
// place that does. In that transaction their sessions in the Organization, their API tokens, their links to accounts at its identity
// providers the invitations they made and the join codes they issued end, and they are untied from the person, whose passkeys and SSH keys are their own and stay.
// Every server lets them do nothing more within two seconds. The last Owner is never removed (ErrLastOwner), nor one without whom no
// Owner could sign in (ErrLastWayIn). What they made for the Organization stays (MadeBy lists it), and so does their name for
// FormerNameKept, so that the audit trail can say who they were.
func (s *Service) RemoveMember(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, by, member uuid.UUID) error {
	org := scope.Organization().ID()
	owners, row, err := s.mayChange(ctx, tx, org, by, member)
	if err != nil {
		return err
	}
	if err = mayLeave(ctx, tx, org, owners, member, row.Role); err != nil {
		return err
	}
	facts := map[string]any{"role": row.Role}
	if facts["tokens_ended"], err = s.EndHolderTokens(ctx, tx, scope, TokenHolder{Kind: HolderMember, ID: member}, RevokedHolderGone); err != nil {
		return err
	}
	if facts["invitations_withdrawn"], err = s.withdrawInvitationsBy(ctx, tx, scope, member, invitationMemberRemoved); err != nil {
		return err
	}
	if facts["join_codes_voided"], err = s.voidJoinCodesBy(ctx, tx, scope, member); err != nil {
		return err
	}
	if err = s.endDelegationsAndRecord(ctx, tx, scope, member); err != nil {
		return err
	}
	q := memberdb.New(tx)
	unlinked, err := q.DeleteMemberIdentities(ctx, memberdb.DeleteMemberIdentitiesParams{OrgID: org, MemberID: member})
	if err != nil {
		return err
	}
	facts["accounts_unlinked"] = int64(len(unlinked))
	if facts["sessions_ended"], err = s.untie(ctx, tx, org, member); err != nil {
		return err
	}
	n, err := q.DeleteMember(ctx, memberdb.DeleteMemberParams{OrgID: org, ID: member})
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	if err = q.MarkFormerName(ctx, memberdb.MarkFormerNameParams{OrgID: org, ID: member, LeftAt: s.clock.Now()}); err != nil {
		return err
	}
	if s.jobs != nil {
		if err = s.jobs.Subscribe(ctx, tx, scope, SweepMembersKind); err != nil {
			return err
		}
	}
	return s.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindMemberRemoved, Target: memberRef(member), Facts: facts})
}

// untie ends the sessions a member's person has in the Organization, unties the two, and tells every server through the feed. A person
// left with no Organization is marked, and removed with their passkeys and SSH keys after UnattachedFor unless they join one.
func (s *Service) untie(ctx context.Context, tx tenancy.Tx, org, member uuid.UUID) (int64, error) {
	q := accessdb.New(tx)
	// Before the member's row goes: the database unties only a member it can see.
	person, err := q.DeleteMembership(ctx, accessdb.DeleteMembershipParams{OrganizationID: org, MemberID: member})
	if err != nil {
		return 0, err
	}
	// The person before their sessions: a sign-in that is under way, which ends the session the browser had, takes them in that order.
	if _, err = q.LockPerson(ctx, person); err != nil {
		return 0, err
	}
	ended, err := q.EndMemberSessions(ctx, accessdb.EndMemberSessionsParams{PersonID: person, OrganizationID: org, Now: s.clock.Now()})
	if err != nil {
		return 0, err
	}
	if _, err = q.MarkUnattached(ctx, accessdb.MarkUnattachedParams{Ids: []uuid.UUID{person}, Now: s.clock.Now()}); err != nil {
		return 0, err
	}
	if err = writeFeed(ctx, tx, accessdb.InsertPersonFeedRowParams{Kind: feedPerson, PersonID: &person}); err != nil {
		return 0, err
	}
	if err = writeFeed(ctx, tx, accessdb.InsertPersonFeedRowParams{Kind: feedMember, OrganizationID: &org, MemberID: &member}); err != nil {
		return 0, err
	}
	s.cache.dropOperator(person)
	s.cache.dropMember(memberKey{org: org, member: member})
	return ended, nil
}

// FormerMember is a member who left and whose name is still kept.
type FormerMember struct {
	ID     uuid.UUID
	Name   string
	LeftAt time.Time
}

// FormerMembers lists the members who left the Organization and whose name is still kept, after a member id, in id order, at most limit.
func (s *Service) FormerMembers(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, after uuid.UUID, limit int32) ([]FormerMember, error) {
	rows, err := memberdb.New(tx).ListFormerNames(ctx, memberdb.ListFormerNamesParams{OrgID: scope.Organization().ID(), After: after, RowLimit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]FormerMember, 0, len(rows))
	for _, r := range rows {
		name, oerr := s.openName(ctx, tx, scope, s.cols.memberName, r.ID, r.NameSealed)
		if oerr != nil {
			return nil, oerr
		}
		out = append(out, FormerMember{ID: r.ID, Name: name, LeftAt: *r.LeftAt})
	}
	return out, nil
}

// ForgetFormerMember removes the name of a member who left, before its time is over. Only an Owner may, whoever else may manage members;
// what the audit trail says of the member's id stays.
func (s *Service) ForgetFormerMember(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, by, member uuid.UUID) error {
	org := scope.Organization().ID()
	if err := s.inviter(ctx, tx, org, by, RoleOwner); err != nil {
		return err
	}
	n, err := memberdb.New(tx).ForgetFormerName(ctx, memberdb.ForgetFormerNameParams{OrgID: org, ID: member})
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	return s.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindFormerNameForgotten, Target: memberRef(member)})
}

// The kinds of things MadeBy lists.
const (
	MadeServiceAccount = "service_account"
	MadeDeployKey      = "deploy_key"
	MadeStationPool    = "station_pool"
	MadeStation        = "station"
	MadeServiceToken   = "service_token"
	MadeConnection     = "identity_connection"
)

// Unrecorded says that the maker of some of what the Organization has was not recorded, which may be the member asked about.
type Unrecorded struct {
	// Things are service accounts, Station pools and Stations, OpenCodes the join codes a Station can still join with.
	Things, OpenCodes bool
}

// Made is a thing a member made for the Organization that goes on when they leave.
type Made struct {
	ID        uuid.UUID
	Kind      string
	Name      string
	CreatedAt time.Time
}

// MadeBy lists the active service accounts, the live tokens of service accounts, the deploy keys, the pools of Stations and the connections
// to identity providers a member made, after an id, in id order, at most limit. unrecorded says that the Organization has some whose maker was not recorded, which may be theirs.
func (s *Service) MadeBy(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, member, after uuid.UUID, limit int32) (made []Made, unrecorded Unrecorded, err error) {
	org, tq, sq := scope.Organization().ID(), tokendb.New(tx), stationdb.New(tx)
	for _, list := range []func() ([]Made, error){
		func() ([]Made, error) {
			rows, rerr := tq.ListServiceAccountsMadeBy(ctx, tokendb.ListServiceAccountsMadeByParams{OrgID: org, CreatedBy: member, After: after, RowLimit: limit})
			return madeOf(MadeServiceAccount, rows, func(r tokendb.ListServiceAccountsMadeByRow) Made {
				return Made{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt}
			}), rerr
		},
		func() ([]Made, error) {
			rows, rerr := tq.ListServiceAuthsMadeBy(ctx, tokendb.ListServiceAuthsMadeByParams{OrgID: org, CreatedBy: member, Now: s.clock.Now(), After: after, RowLimit: limit})
			return madeOf(MadeServiceToken, rows, func(r tokendb.ListServiceAuthsMadeByRow) Made {
				return Made{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt}
			}), rerr
		},
		func() ([]Made, error) {
			rows, rerr := accessdb.New(tx).ListDeployKeysMadeBy(ctx, accessdb.ListDeployKeysMadeByParams{OrganizationID: org, CreatedBy: member, After: after, RowLimit: limit})
			return madeOf(MadeDeployKey, rows, func(r accessdb.ListDeployKeysMadeByRow) Made {
				return Made{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt}
			}), rerr
		},
		func() ([]Made, error) {
			rows, rerr := sq.ListPoolsMadeBy(ctx, stationdb.ListPoolsMadeByParams{OrgID: org, CreatedBy: member, After: after, RowLimit: limit})
			return madeOf(MadeStationPool, rows, func(r stationdb.ListPoolsMadeByRow) Made { return Made{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt} }), rerr
		},
		func() ([]Made, error) {
			rows, rerr := sq.ListStationsMadeBy(ctx, stationdb.ListStationsMadeByParams{OrgID: org, CreatedBy: member, After: after, RowLimit: limit})
			return madeOf(MadeStation, rows, func(r stationdb.ListStationsMadeByRow) Made {
				return Made{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt}
			}), rerr
		},
		func() ([]Made, error) {
			rows, rerr := memberdb.New(tx).ListIdentityConnectionsMadeBy(ctx, memberdb.ListIdentityConnectionsMadeByParams{OrgID: org, CreatedBy: member, After: after, RowLimit: limit})
			return madeOf(MadeConnection, rows, func(r memberdb.ListIdentityConnectionsMadeByRow) Made {
				return Made{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt}
			}), rerr
		},
	} {
		some, lerr := list()
		if lerr != nil {
			return nil, Unrecorded{}, lerr
		}
		made = append(made, some...)
	}
	// Each list is the start of its own order, so the start of them all together is within them.
	slices.SortFunc(made, func(a, b Made) int { return cmp.Compare(a.ID.String(), b.ID.String()) })
	made = made[:min(len(made), int(limit))]
	accounts, err := tq.AnyServiceAccountWithoutMaker(ctx, org)
	if err != nil {
		return nil, Unrecorded{}, err
	}
	stations, err := sq.StationsWithoutMaker(ctx, stationdb.StationsWithoutMakerParams{OrgID: org, Now: s.clock.Now()})
	return made, Unrecorded{Things: accounts || stations.Things, OpenCodes: stations.Codes}, err
}

// madeOf is the rows of a list as things of the kind.
func madeOf[R any](kind string, rows []R, of func(R) Made) []Made {
	out := make([]Made, 0, len(rows))
	for _, r := range rows {
		m := of(r)
		m.Kind = kind
		out = append(out, m)
	}
	return out
}

// voidJoinCodesBy voids and records the open join codes a member issued, for Stations and for the Organization's own role servers, and says
// how many: who is no longer trusted knows their secrets.
func (s *Service) voidJoinCodesBy(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, member uuid.UUID) (int64, error) {
	org, now := scope.Organization().ID(), s.clock.Now()
	codes, err := stationdb.New(tx).VoidJoinCodesMadeBy(ctx, stationdb.VoidJoinCodesMadeByParams{OrgID: org, CreatedBy: member, Now: now})
	if err != nil {
		return 0, err
	}
	for _, id := range codes {
		if err = s.recordIn(ctx, tx, scope, stationCodeVoided(id)); err != nil {
			return 0, err
		}
	}
	ofServers, err := roledb.New(tx).VoidRoleJoinCodesMadeBy(ctx, roledb.VoidRoleJoinCodesMadeByParams{OfOrg: org, IssuedBy: member, Now: now})
	if err != nil {
		return 0, err
	}
	for _, c := range ofServers {
		if err = s.recordIn(ctx, tx, scope, entry.Entry{Kind: KindRoleCodeVoided, Target: entry.Ref{Kind: "code", ID: c.ID}, Facts: map[string]any{"code": c.ID, "server": c.ServerID}}); err != nil {
			return 0, err
		}
	}
	return int64(len(codes) + len(ofServers)), nil
}

// makerFrom is the member who acts in the context, for the record of who made a thing; nil when no member does.
func makerFrom(ctx context.Context) *uuid.UUID {
	a, ok := entry.ActorFrom(ctx)
	if !ok || a.Kind != entry.ActorPerson || a.Ref == uuid.Nil {
		return nil
	}
	return &a.Ref
}
