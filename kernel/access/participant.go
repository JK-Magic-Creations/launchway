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
// Organization's own rows and go with them. It refuses no deletion. A person whose last membership goes keeps their passkeys: the
// erasure of a person is a step of its own, not yet built. It is listed after the key service, so the keys are gone first. It is
// made before the identity part, because the cell it is given to is made first.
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
		row, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if err = q.InsertPersonFeedRow(ctx, accessdb.InsertPersonFeedRowParams{ID: row, Kind: feedOrganization, OrganizationID: &org}); err != nil {
			return err
		}
		if ended > 0 {
			return nil
		}
		removed, err := q.DeleteOrganizationMemberships(ctx, accessdb.DeleteOrganizationMembershipsParams{OrganizationID: org, RowLimit: eraseBatch})
		done = err == nil && removed == 0
		return err
	})
	return done, err
}

// OrganizationGone tells every server, through the feed, that an Organization's deletion has begun: within two seconds no server
// answers from memory for a session bound to it or a right in it, and the database then refuses them (its door serves no
// Organization being deleted). The deletion's participant ends the sessions for good. The operators' part calls it once a
// deletion has begun; calling it again is not an error.
func (s *Service) OrganizationGone(ctx context.Context, org uuid.UUID) error {
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		return writeFeed(ctx, tx, accessdb.InsertPersonFeedRowParams{Kind: feedOrganization, OrganizationID: &org})
	})
	if err == nil {
		s.cache.dropOrg(org)
	}
	return err
}
