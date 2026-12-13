// Package recordtest holds the test double of the ledger's recorder: it checks what the real one checks and keeps the entries
// in memory. It opens transactions through the raw door to see how they end, so it lives with the test helpers, out of reach of
// product code.
package recordtest

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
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
	maker entry.Maker

	mu        sync.Mutex
	committed []entry.Row
	pending   map[tenancy.Tx][]entry.Row
	failure   error
}

// Memory makes a MemoryRecorder. With no WithRegistry it has a registry of its own (see Registry), which the test declares the
// kinds of the part under test in, and with no WithClock a fake clock that stands still.
func Memory(opts ...entry.Option) *MemoryRecorder {
	s := entry.Resolve(opts...)
	if s.Clock == nil {
		s.Clock = clock.NewFake(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC))
	}
	return &MemoryRecorder{maker: s.Maker(), pending: map[tenancy.Tx][]entry.Row{}}
}

// Registry is the catalogue the Recorder checks against.
func (m *MemoryRecorder) Registry() *entry.Registry { return m.maker.Registry }

// FailWith makes every Record and EndCall from now on return err, until it is called with nil.
func (m *MemoryRecorder) FailWith(err error) {
	m.mu.Lock()
	m.failure = err
	m.mu.Unlock()
}

// Record checks the entry and keeps it with its transaction, and marks the transaction as the row of a real entry does (an entry
// that ends a call aside, as for the real one): the database refuses at commit a transaction that wrote and recorded nothing.
func (m *MemoryRecorder) Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error {
	if err := m.failed(); err != nil {
		return err
	}
	if err := entry.InTransaction(ctx, tx, scope); err != nil {
		return err
	}
	row, err := m.maker.Row(ctx, scope.Organization().ID(), e)
	if err != nil {
		return err
	}
	if e.Kind != entry.CallKind {
		if err := fixturedb.New(tx).MarkRecorded(ctx); err != nil {
			return err
		}
	}
	m.mu.Lock()
	m.pending[tx] = append(m.pending[tx], row)
	m.mu.Unlock()
	entry.Tallied(ctx, m, tx, row.OrgID, row.Kind)
	return nil
}

// EndCall keeps one api.call entry.
func (m *MemoryRecorder) EndCall(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
	if err := m.failed(); err != nil {
		return err
	}
	if c, ok := entry.CallFrom(ctx); !ok || c.Operation == "" {
		return entry.ErrNoCall
	}
	return m.Record(ctx, tx, scope, entry.Entry{Kind: entry.CallKind, Target: entry.TargetOfCall(scope.Organization().ID())})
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
func (m *MemoryRecorder) Entries() []entry.Row {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.committed)
}

// Pending are the entries a transaction has recorded and not yet settled.
func (m *MemoryRecorder) Pending(tx tenancy.Tx) []entry.Row {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.pending[tx])
}

// InOrg runs fn through tenancy.InOrg and settles its transaction: the entries it recorded are kept when InOrg returns nil and
// dropped when it returns an error. A run that is tried again (Options.RerunUpTo) starts with none.
func (m *MemoryRecorder) InOrg(ctx context.Context, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	return m.Around(ctx, tenancy.InOrg, scope, opts, fn)
}

// Around is InOrg through another door of the kernel with the same shape (the API part's door opens the record of a denial
// through the kernel's own): it runs fn through open and settles its transaction the same way.
func (m *MemoryRecorder) Around(ctx context.Context, open func(ctx context.Context, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error {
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
