package crypt

import (
	"context"
	"log/slog"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ParticipantName is the name the key service takes in a cell's list of participants of a deletion: the name the cell holds to the
// first place, so that a wrapper around the participant, which hides its marker, keeps its place by the name it must keep.
const ParticipantName = tenancy.FirstName

// Participant is the part's share of deleting an Organization: it destroys the Organization's keys. It is a tenancy.First: the
// cell refuses a list of participants where it is not the first, so the keys go before anything else is erased: once they are
// gone nothing the Organization sealed can be read by anyone, and a deletion that stops half way leaves nothing readable behind.
// It runs under the Organization's exclusive state (the sweep's door), it refuses nothing, and it is safe to call again:
// destroying destroyed keys is not an error.
func (s *Service) Participant() tenancy.First { return participant{s} }

type participant struct{ s *Service }

// ErasesFirst says the keys are destroyed before anything else of the Organization is erased.
func (participant) ErasesFirst() {}

func (participant) Name() string { return ParticipantName }

func (participant) Refuse(context.Context, tenancy.Scope) error { return nil }

func (p participant) Erase(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	org := e.Organization()
	err := e.InOrg(ctx, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return p.s.store.Destroy(ctx, tx, org)
	})
	if err != nil {
		return false, err
	}
	p.s.cache.bury(org)
	p.s.log.LogAttrs(ctx, slog.LevelWarn, "crypt: keys destroyed with the Organization", slog.String("org", org.String()))
	return true, nil
}
