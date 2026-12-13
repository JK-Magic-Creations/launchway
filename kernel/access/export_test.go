package access

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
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

// EndSessionHeld ends a session in a transaction that writes its row of the feed and then waits, not committed, until the
// returned commit is called: a writer whose commit becomes visible long after it began. It returns once the row is written.
func (s *Service) EndSessionHeld(ctx context.Context, operator, session uuid.UUID) (commit func() error) {
	written, hold, result := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		result <- s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
			defer func() {
				select {
				case <-written:
				default:
					close(written)
				}
			}()
			if err := s.endOne(ctx, tx, operator, session, endRevoked); err != nil {
				return nil, err
			}
			close(written)
			<-hold
			return []directory.Entry{{Kind: KindSessionRevoked, Operator: operator, Facts: map[string]any{"session": session.String()}}}, nil
		})
	}()
	<-written
	var once sync.Once
	var err error
	return func() error {
		once.Do(func() {
			close(hold)
			err = <-result
		})
		return err
	}
}

// EndSessionUnfed ends a session and writes no row of the feed, as a writer that bypassed the identity part would.
func (s *Service) EndSessionUnfed(ctx context.Context, operator, session uuid.UUID) error {
	return s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := accessdb.New(tx).EndSession(ctx, accessdb.EndSessionParams{ID: session, OperatorID: operator, Now: s.clock.Now(), Reason: endRevoked})
		return err
	})
}
