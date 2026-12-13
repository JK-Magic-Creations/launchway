package access

import (
	"context"
	"sync"
	"testing"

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

// HoldWrite runs fn in a transaction of the directory's door and then waits, not committed, until the returned commit is
// called: a writer whose commit becomes visible long after it began, or one that holds its locks while another waits. It returns
// once fn has run.
func (s *Service) HoldWrite(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error)) (commit func() error) {
	ran, hold, result := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		var once sync.Once
		done := func() { once.Do(func() { close(ran) }) }
		defer done()
		result <- s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
			entries, err := fn(ctx, tx)
			done()
			if err != nil {
				return nil, err
			}
			<-hold
			return entries, nil
		})
	}()
	<-ran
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

// EndSessionHeld ends a session in a transaction held open by HoldWrite.
func (s *Service) EndSessionHeld(ctx context.Context, operator, session uuid.UUID) (commit func() error) {
	return s.HoldWrite(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		if err := s.endOne(ctx, tx, operator, session, endRevoked); err != nil {
			return nil, err
		}
		return []directory.Entry{{Kind: KindSessionRevoked, Operator: operator, Facts: map[string]any{"session": session.String()}}}, nil
	})
}

// RemovePasskeyHeld removes a passkey in a transaction held open by HoldWrite.
func (s *Service) RemovePasskeyHeld(ctx context.Context, operator, passkey uuid.UUID) (commit func() error) {
	return s.HoldWrite(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		return removePasskey(ctx, tx, operator, passkey)
	})
}

// AddPasskeyHeld registers a passkey for the operator, from a registration of the challenge, in a transaction held open by
// HoldWrite.
func (s *Service) AddPasskeyHeld(ctx context.Context, operator uuid.UUID, challenge []byte, reg RegistrationJSON) (commit func() error) {
	return s.HoldWrite(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		cred, err := s.verifyRegistration(challenge, reg)
		if err != nil {
			return nil, err
		}
		_, added, err := addPasskey(ctx, tx, operator, cred)
		if err != nil {
			return nil, err
		}
		return []directory.Entry{added}, nil
	})
}

// EndSessionUnfed ends a session and writes no row of the feed, as a writer that bypassed the identity part would.
func (s *Service) EndSessionUnfed(ctx context.Context, operator, session uuid.UUID) error {
	return s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := accessdb.New(tx).EndSession(ctx, accessdb.EndSessionParams{ID: session, OperatorID: operator, Now: s.clock.Now(), Reason: endRevoked})
		return err
	})
}

// ErrRefused is the refusal of a ceremony's step.
var ErrRefused = errRefused

// AssertFor verifies an assertion of the challenge as a step-up of the operator of would, and records the use.
func (s *Service) AssertFor(ctx context.Context, challenge []byte, a AssertionJSON, of uuid.UUID) error {
	return s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		_, used, err := s.assert(ctx, tx, challenge, a, of)
		if err != nil {
			return nil, err
		}
		return []directory.Entry{used}, nil
	})
}

// ParseCode reads a host code as a person typed it.
var ParseCode = parseCode

// NewTokenText is the text of a session cookie that names no session.
func NewTokenText(t *testing.T) string {
	t.Helper()
	_, _, text, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// SignInHeld signs in with an assertion of the challenge, as FinishSignIn does after its ceremony, in a transaction held open by
// HoldWrite: a sign-in in flight. token is the session's cookie once commit has returned.
func (s *Service) SignInHeld(ctx context.Context, challenge []byte, a AssertionJSON) (commit func() error, token func() string) {
	var out string
	commit = s.HoldWrite(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		operator, used, err := s.assert(ctx, tx, challenge, a, uuid.Nil)
		if err != nil {
			return nil, err
		}
		st, err := s.startSession(ctx, tx, operator, s.clock.Now(), "")
		if err != nil {
			return nil, err
		}
		out = st.token
		return append([]directory.Entry{used}, st.entries...), nil
	})
	return commit, func() string { return out }
}
