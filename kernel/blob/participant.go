package blob

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ParticipantName is the name the cell knows this part's participant by.
const ParticipantName = "blob"

// KeysParticipantName is the name of the participant that destroys the keys of an Organization.
const KeysParticipantName = "blob-keys"

// DeletionParticipant is what the program lists in the cell's participants (tenancy Config.Participants), after KeysParticipant,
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

// KeysParticipant is the participant that destroys every key of an Organization with the Sealer, the first thing that happens to a
// deleted Organization's bytes: list it before DeletionParticipant. It is safe to call again and again.
func KeysParticipant(sealer Sealer) tenancy.Participant { return keysParticipant{sealer: sealer} }

type keysParticipant struct{ sealer Sealer }

func (keysParticipant) Name() string { return KeysParticipantName }

func (keysParticipant) Refuse(context.Context, tenancy.Scope) error { return nil }

func (k keysParticipant) Erase(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	if err := k.sealer.DestroyOrganizationKeys(ctx, e.Organization()); err != nil {
		return false, err
	}
	return true, nil
}
