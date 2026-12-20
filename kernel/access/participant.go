package access

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ParticipantName is the identity part's name in a cell's list of participants of a deletion.
const ParticipantName = "access"

// eraseBatch is how many sessions or memberships one call of the erasure ends or removes.
const eraseBatch = 500

// Participant is the identity part's share of deleting an Organization: it ends every session bound to the Organization (the feed
// tells every server at once) and removes the memberships that tie people to its members. The members and invitations are the
// Organization's own rows and go with them. The role servers it owns are revoked, with their replicas, and their records stay. It refuses no deletion. A person left a member of no Organization is marked, and the
// sweep removes the person with their passkeys, sessions and codes UnattachedFor later, unless a membership arrives first. It is
// listed after the key service, so the keys are gone first. It is made before the identity part, because the cell it is given to
// is made first.
func Participant(clk clock.Clock) tenancy.Participant { return participant{clk} }

type participant struct{ clock clock.Clock }

func (participant) Name() string { return ParticipantName }

func (participant) Refuse(context.Context, tenancy.Scope) error { return nil }

// Erase ends a batch of the Organization's sessions, then removes a batch of its memberships; it is done when neither has any left.
// Ending writes a row of the feed for the Organization in the same transaction, so a session read by any server before is dropped.
func (p participant) Erase(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	org := e.Organization()
	done := false
	err := e.InOrg(ctx, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		q := accessdb.New(tx)
		ended, err := q.EndOrganizationSessions(ctx, accessdb.EndOrganizationSessionsParams{OrganizationID: org, Now: p.clock.Now(), RowLimit: eraseBatch})
		if err != nil {
			return err
		}
		if ended > 0 {
			return writeFeed(ctx, tx, accessdb.InsertPersonFeedRowParams{Kind: feedOrganization, OrganizationID: &org})
		}
		people, err := q.DeleteOrganizationMemberships(ctx, accessdb.DeleteOrganizationMembershipsParams{OrganizationID: org, RowLimit: eraseBatch})
		if err != nil {
			return err
		}
		if len(people) == 0 {
			// The deploy keys of the Organization go with it, in batches.
			keys, kerr := q.DeleteOrganizationDeployKeys(ctx, accessdb.DeleteOrganizationDeployKeysParams{OrganizationID: org, RowLimit: eraseBatch})
			if kerr != nil || len(keys) > 0 {
				return kerr
			}
			// The servers the Organization owns are revoked with every replica, and their records are kept: the erasure the Organization is
			// owed is asked of each server later, so the record must outlive the Organization.
			done, err = revokeOwnerRoleServers(ctx, tx, org, p.clock.Now())
			return err
		}
		_, err = q.MarkUnattached(ctx, accessdb.MarkUnattachedParams{Ids: people, Now: p.clock.Now()})
		return err
	})
	return done, err
}

// OrganizationGoneIn tells every server, through the feed, that an Organization's deletion has begun, in the transaction tx of
// that step: within two seconds of its commit no server answers from memory for a session bound to it or a right in it, and the
// database then refuses them (its door serves no Organization being deleted). The deletion's participant ends the sessions for
// good.
func (*Service) OrganizationGoneIn(ctx context.Context, tx tenancy.Tx, org uuid.UUID) error {
	return writeFeed(ctx, tx, accessdb.InsertPersonFeedRowParams{Kind: feedOrganization, OrganizationID: &org})
}
