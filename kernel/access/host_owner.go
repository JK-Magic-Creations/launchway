package access

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/actor"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
)

// originHost is the origin of a member the host's command made: the way in of an installation that has no browser yet.
const originHost = "host"

// CreateHostOwner makes the Organization's first Owner as a person with no sign-in method: no passkey, no invitation, no session.
// It is the host's command's way to an Organization that a script can use at once, with the token IssueOwnerToken makes; the Owner
// can add a passkey later. It is refused when the Organization has a member already (ErrHasMembers). The member is made in the
// Organization's transaction and recorded in its ledger as the system's work, with the origin host, and the installation's trail
// says who asked and why (KindHostOwnerAsked). The database takes a member of the origin host only from the owner login, so a
// service on the application's login fails here with a refusal of the database, whatever this code asks. It returns the member.
func (s *Service) CreateHostOwner(ctx context.Context, org uuid.UUID, reason string) (uuid.UUID, error) {
	if err := validReason(reason); err != nil {
		return uuid.Nil, err
	}
	person, member := uuid.New(), uuid.New()
	hostCtx := actor.Host(ctx)
	if err := s.door.Write(hostCtx, func(context.Context, tenancy.Tx) ([]directory.Entry, error) {
		return []directory.Entry{{Kind: KindHostOwnerAsked, Facts: map[string]any{"organization": org.String(), "member": member.String(), "reason": reason}}}, nil
	}); err != nil {
		return uuid.Nil, err
	}
	err := s.inOrg(hostCtx, org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		mq, q := memberdb.New(tx), accessdb.New(tx)
		n, err := mq.CountMembers(ctx, org)
		if err != nil {
			return ctx, nil, err
		}
		if n > 0 {
			return ctx, nil, ErrHasMembers
		}
		handle, err := newSecret(handleBytes)
		if err != nil {
			return ctx, nil, err
		}
		defer clear(handle)
		sealed, err := s.seal(ctx, tx, s.cols.personHandle, person, handle)
		if err != nil {
			return ctx, nil, err
		}
		if err = q.InsertPerson(ctx, accessdb.InsertPersonParams{ID: person, HandleSealed: sealed}); err != nil {
			return ctx, nil, err
		}
		if err = mq.InsertMember(ctx, memberdb.InsertMemberParams{OrgID: org, ID: member, Role: RoleOwner, Origin: originHost}); err != nil {
			return ctx, nil, err
		}
		if err = q.InsertMembership(ctx, accessdb.InsertMembershipParams{PersonID: person, OrganizationID: org, MemberID: member}); err != nil {
			return ctx, nil, err
		}
		return ctx, []entry.Entry{{Kind: KindMemberCreated, Target: memberRef(member), Facts: map[string]any{"role": RoleOwner, "origin": originHost}}}, nil
	})
	if err != nil {
		return uuid.Nil, gone(err)
	}
	return member, nil
}

// HostContext is the context of what the host's own command does, with no request and no person: the system acts. The command's
// steps that other parts take (the Organization's row) are run in it, so that the installation's trail names the host as the actor.
func HostContext(ctx context.Context) context.Context { return actor.Host(ctx) }
