package blob_test

import (
	"context"
	"encoding/binary"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ledger is the recorder of a world: the kernel's own, writing to the Organizations' ledgers in the database, in the transaction of
// each change, so a test reads back only what committed. Fail, when set, makes every Record refuse: the change must then not
// happen.
type ledger struct {
	rec *records.Recorder

	mu   sync.Mutex
	fail error
}

// newLedger makes the recorder of a world, with the part's kinds declared and entry ids that grow in the order they are made, so
// the trail of an Organization reads back in the order of its changes. It reads the catalogue (how far the ledger's partitions run)
// in a transaction of an Organization of the world.
func newLedger(t *testing.T, catalog tenancy.Scope, c clock.Clock) *ledger {
	t.Helper()
	reg := entry.NewRegistry()
	if err := blob.DeclareKinds(reg); err != nil {
		t.Fatal(err)
	}
	var seq atomic.Uint32
	ids := func() (uuid.UUID, error) {
		id := uuid.UUID{0: 0x01, 1: 0x92, 6: 0x70, 8: 0x80}
		binary.BigEndian.PutUint32(id[12:], seq.Add(1))
		return id, nil
	}
	rec, err := records.New(t.Context(), reg, func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
		return tenancy.InOrg(ctx, catalog, tenancy.Options{ReadOnly: true}, fn)
	}, entry.WithClock(c), entry.WithIDs(ids))
	if err != nil {
		t.Fatal(err)
	}
	return &ledger{rec: rec}
}

// Fail makes every Record from now on return err, until it is called with nil.
func (l *ledger) Fail(err error) {
	l.mu.Lock()
	l.fail = err
	l.mu.Unlock()
}

func (l *ledger) failure() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fail
}

// Record implements entry.Recorder.
func (l *ledger) Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error {
	if err := l.failure(); err != nil {
		return err
	}
	return l.rec.Record(ctx, tx, scope, e)
}

// EndCall implements entry.Recorder.
func (l *ledger) EndCall(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, changed bool) error {
	if err := l.failure(); err != nil {
		return err
	}
	return l.rec.EndCall(ctx, tx, scope, changed)
}

// Entries are the committed entries of an Organization, oldest first.
func (*ledger) Entries(t *testing.T, scope tenancy.Scope) []entry.Row {
	t.Helper()
	var out []entry.Row
	err := tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		from, until := records.SearchWindow(time.Now())
		var after *records.Position
		for {
			page, err := records.List(ctx, tx, scope, records.Query{From: from, Until: until, After: after, Limit: records.MaxPageSize})
			if err != nil || len(page) == 0 {
				return err
			}
			out = append(out, page...)
			after = &records.Position{At: page[len(page)-1].TxnAt, ID: page[len(page)-1].ID}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(out)
	return out
}

// Kinds are the kinds of the committed entries of an Organization, oldest first.
func (l *ledger) Kinds(t *testing.T, scope tenancy.Scope) []entry.Kind {
	t.Helper()
	var out []entry.Kind
	for _, r := range l.Entries(t, scope) {
		out = append(out, r.Kind)
	}
	return out
}

// Count is how many committed entries of a kind the Organizations have.
func (l *ledger) Count(t *testing.T, kind entry.Kind, scopes ...tenancy.Scope) int {
	t.Helper()
	n := 0
	for _, s := range scopes {
		for _, k := range l.Kinds(t, s) {
			if k == kind {
				n++
			}
		}
	}
	return n
}
