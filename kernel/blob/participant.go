package blob

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ParticipantName is the name the cell knows this part's participant by.
const ParticipantName = part

// part is the name of the blob storage part: the prefix of its kinds of entry and of job, and the module its jobs belong to.
const part = "blob"

// DeletionParticipant is what the program lists in the cell's participants (tenancy Config.Participants), after the key service's
// participant (crypt.Service.Participant, which the cell holds to the first place),
// so that deleting an Organization cannot leave its bytes in the stores or take a legal hold with it: the deletion is refused while
// a hold is active, and no row of the Organization is deleted until the bytes are gone.
func (s *Service) DeletionParticipant() tenancy.Participant { return participant{s: s} }

type participant struct{ s *Service }

func (participant) Name() string { return ParticipantName }

// Refuse is the question asked while the start of the deletion holds the Organization's lock: an active hold of any kind refuses it.
func (p participant) Refuse(ctx context.Context, scope tenancy.Scope) error {
	var held int64
	err := p.s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		var qerr error
		held, qerr = q.AnyActiveHold(ctx, scope.Organization().ID())
		return qerr
	})
	if err != nil {
		return err
	}
	if held > 0 {
		return tenancy.Refused(ErrOrganizationHeld)
	}
	return nil
}

// Erase is one bounded step of the erasure of the bytes; see erase.
func (p participant) Erase(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	return p.s.erase(ctx, e)
}
