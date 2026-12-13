package entry

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// MemoryRecorder is a Recorder for the tests of other parts. It checks what the real one checks (the kinds and facts, the actor,
// the transaction and its Organization, and the refusals of what is not built yet), keeps entries in memory per transaction,
// and drops those of a transaction that did not commit. A test reads what was recorded with Entries, and makes Record fail
// with FailWith to see its own code roll back.
//
// The Recorder cannot see a commit or a rollback from inside the transaction, so a test says how the transaction ended:
// run the work through InOrg, which does it, or call Settle.
type MemoryRecorder struct {
	maker Maker

	mu        sync.Mutex
	committed []Row
	pending   map[tenancy.Tx][]Row
	failure   error
}

// Memory makes a MemoryRecorder. With no WithRegistry it has a registry of its own (see Registry), which the test declares the
// kinds of the part under test in, and with no WithClock a fake clock that stands still.
func Memory(opts ...Option) *MemoryRecorder {
	s := Resolve(opts...)
	if s.Clock == nil {
		s.Clock = clock.NewFake(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC))
	}
	return &MemoryRecorder{maker: s.Maker(), pending: map[tenancy.Tx][]Row{}}
}

// Registry is the catalogue the Recorder checks against.
func (m *MemoryRecorder) Registry() *Registry { return m.maker.Registry }

// FailWith makes every Record and EndCall from now on return err, until it is called with nil.
func (m *MemoryRecorder) FailWith(err error) {
	m.mu.Lock()
	m.failure = err
	m.mu.Unlock()
}

// Record checks the entry and keeps it with its transaction.
func (m *MemoryRecorder) Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e Entry) error {
	if err := m.failed(); err != nil {
		return err
	}
	if err := InTransaction(ctx, tx, scope); err != nil {
		return err
	}
	row, err := m.maker.Row(ctx, scope.Organization().ID(), e)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.pending[tx] = append(m.pending[tx], row)
	m.mu.Unlock()
	return nil
}

// EndCall keeps one api.call entry when changed is true and nothing when it is false.
func (m *MemoryRecorder) EndCall(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, changed bool) error {
	if err := m.failed(); err != nil {
		return err
	}
	if !changed {
		return nil
	}
	if c, ok := CallFrom(ctx); !ok || c.Operation == "" {
		return ErrNoCall
	}
	return m.Record(ctx, tx, scope, Entry{Kind: CallKind, Target: TargetOfCall(scope.Organization().ID())})
}

func (m *MemoryRecorder) failed() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.failure
}

// Settle says how the transaction ended: its entries are kept when committed is true and dropped when not.
func (m *MemoryRecorder) Settle(tx tenancy.Tx, committed bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if committed {
		m.committed = append(m.committed, m.pending[tx]...)
	}
	delete(m.pending, tx)
}

// Entries are the entries of the transactions that committed, in the order they were recorded.
func (m *MemoryRecorder) Entries() []Row {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.committed)
}

// Pending are the entries a transaction has recorded and not yet settled.
func (m *MemoryRecorder) Pending(tx tenancy.Tx) []Row {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.pending[tx])
}

// InOrg runs fn through tenancy.InOrg and settles its transaction: the entries it recorded are kept when InOrg returns nil and
// dropped when it returns an error. A run that is tried again (Options.RerunUpTo) starts with none.
func (m *MemoryRecorder) InOrg(ctx context.Context, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	return m.Around(ctx, tenancy.InOrg, scope, opts, fn)
}

// Opener opens a transaction of an Organization: tenancy.InOrg, or another door of the kernel with the same shape.
type Opener func(ctx context.Context, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error

// Around is InOrg through another door: it runs fn through open and settles its transaction the same way.
func (m *MemoryRecorder) Around(ctx context.Context, open Opener, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	var seen []tenancy.Tx
	err := open(ctx, scope, opts, func(ctx context.Context, tx tenancy.Tx) error {
		m.Settle(tx, false)
		seen = append(seen, tx)
		return fn(ctx, tx)
	})
	for i, tx := range seen {
		m.Settle(tx, err == nil && i == len(seen)-1)
	}
	return err
}

// InTransaction refuses a call that has no transaction, or whose transaction is not the scope's Organization's. Both Recorders
// call it first.
func InTransaction(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
	if tx == nil {
		return ErrNotInTx
	}
	if err := tenancy.BoundTo(ctx, tx, scope); err != nil {
		if errors.Is(err, tenancy.ErrWrongOrganization) || errors.Is(err, tenancy.ErrNoScope) {
			return ErrWrongOrganization
		}
		return err
	}
	return nil
}
