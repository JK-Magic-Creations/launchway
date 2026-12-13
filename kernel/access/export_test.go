package access

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// HoldReads takes every place to read sessions from the database, as a flood of requests would, and returns their release.
func (s *Service) HoldReads() func() {
	n := cap(s.fallback.places)
	for range n {
		s.fallback.places <- struct{}{}
	}
	return func() {
		for range n {
			<-s.fallback.places
		}
	}
}

// AddOperatorUnrecorded tries to add an operator in a transaction that records nothing, as a change that bypassed the trail would.
func (s *Service) AddOperatorUnrecorded(ctx context.Context) error {
	return s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		id := uuid.New()
		handle, err := s.seal(ctx, tx, s.cols.handle, id, make([]byte, handleBytes))
		if err != nil {
			return err
		}
		return accessdb.New(tx).InsertOperator(ctx, accessdb.InsertOperatorParams{ID: id, Origin: purposeFirst, HandleSealed: handle})
	})
}
