package recordtest_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// memoryWorld is a memory recorder with the blob kind declared, and two Organizations to use it in.
type memoryWorld struct {
	mem  *recordtest.MemoryRecorder
	a, b tenancy.Scope
}

func newMemoryWorld(t *testing.T) *memoryWorld {
	t.Helper()
	cell := wall.NewCell(t)
	mem := recordtest.Memory(entry.WithClock(clock.NewFake(start)))
	if err := mem.Registry().Declare("blob", entry.Spec{Kind: "blob.object.tombstoned", Explain: "An object was marked for removal.", Fields: []entry.Field{{Name: "bytes", Type: entry.FieldInt}}}); err != nil {
		t.Fatal(err)
	}
	return &memoryWorld{mem: mem, a: wall.NewOrganization(t, cell, "memory-a"), b: wall.NewOrganization(t, cell, "memory-b")}
}

func (w *memoryWorld) record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, bytes int64) error {
	return w.mem.Record(ctx, tx, scope, tombstone(map[string]any{"bytes": bytes}))
}

func TestTheMemoryRecorderKeepsEntriesOfCommittedTransactionsOnly(t *testing.T) {
	w := newMemoryWorld(t)
	boom := errors.New("boom")
	if err := w.mem.InOrg(actorCtx(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error { return w.record(ctx, tx, w.a, 1) }); err != nil {
		t.Fatal(err)
	}
	err := w.mem.InOrg(actorCtx(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if rerr := w.record(ctx, tx, w.a, 2); rerr != nil {
			return rerr
		}
		if len(w.mem.Pending(tx)) != 1 || len(w.mem.Entries()) != 1 {
			t.Errorf("inside: %d pending, %d kept", len(w.mem.Pending(tx)), len(w.mem.Entries()))
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	got := w.mem.Entries()
	if len(got) != 1 || string(got[0].Facts) != `{"bytes":1}` || got[0].OrgID != w.a.Organization().ID() || got[0].Actor.Ref != person || got[0].Operation != "blob.object.delete" {
		t.Errorf("kept %+v", got)
	}
}

func TestTheMemoryRecorderRefusesWhatTheRealOneRefuses(t *testing.T) {
	w := newMemoryWorld(t)
	if err := w.mem.Record(actorCtx(), nil, w.a, tombstone(nil)); !errors.Is(err, entry.ErrNotInTx) {
		t.Errorf("no transaction: %v", err)
	}
	err := w.mem.InOrg(actorCtx(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return w.mem.Record(ctx, tx, w.b, tombstone(nil))
	})
	if !errors.Is(err, entry.ErrWrongOrganization) {
		t.Errorf("the scope of another Organization: %v", err)
	}
	err = w.mem.InOrg(actorCtx(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return w.mem.Record(ctx, tx, w.a, entry.Entry{Kind: "blob.unknown", Target: entry.Ref{Kind: "x", ID: thing}})
	})
	if !errors.Is(err, entry.ErrUndeclared) {
		t.Errorf("an undeclared kind: %v", err)
	}
	if n := len(w.mem.Entries()); n != 0 {
		t.Errorf("refusals left %d entries", n)
	}
}

func TestTheMemoryRecorderFailsOnRequestAndSettlesByHand(t *testing.T) {
	w := newMemoryWorld(t)
	boom := errors.New("the ledger is down")
	w.mem.FailWith(boom)
	err := w.mem.InOrg(actorCtx(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error { return w.record(ctx, tx, w.a, 1) })
	if !errors.Is(err, boom) {
		t.Fatalf("a failing recorder: %v", err)
	}
	if err = w.mem.EndCall(actorCtx(), nil, w.a); !errors.Is(err, boom) {
		t.Errorf("a failing EndCall: %v", err)
	}
	w.mem.FailWith(nil)
	err = tenancy.InOrg(actorCtx(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if rerr := w.record(ctx, tx, w.a, 3); rerr != nil {
			return rerr
		}
		w.mem.Settle(tx, true)
		return nil
	})
	if err != nil || len(w.mem.Entries()) != 1 {
		t.Errorf("settled by hand: %d, %v", len(w.mem.Entries()), err)
	}
}

func TestTheMemoryRecorderEndsACallWithOneEntry(t *testing.T) {
	w := newMemoryWorld(t)
	err := w.mem.InOrg(actorCtx(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return w.mem.EndCall(ctx, tx, w.a)
	})
	if err != nil {
		t.Fatal(err)
	}
	got := w.mem.Entries()
	if len(got) != 1 || got[0].Kind != entry.CallKind || got[0].Target != entry.TargetOfCall(w.a.Organization().ID()) || got[0].Request != "r-1" {
		t.Errorf("entries %+v", got)
	}
	noCall := entry.WithActor(context.Background(), entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob})
	err = w.mem.InOrg(noCall, w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error { return w.mem.EndCall(ctx, tx, w.a) })
	if !errors.Is(err, entry.ErrNoCall) {
		t.Errorf("a call that changed with no call in the context: %v", err)
	}
	unnamed := entry.WithCall(noCall, entry.Call{Method: "session", Request: "r-2"})
	err = w.mem.InOrg(unnamed, w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error { return w.mem.EndCall(ctx, tx, w.a) })
	if !errors.Is(err, entry.ErrNoCall) {
		t.Errorf("a call that changed with no operation: %v", err)
	}
}

var (
	person = uuid.MustParse("0192a3b4-3333-7000-8000-000000000004")
	thing  = uuid.MustParse("0192a3b4-4444-7000-8000-000000000005")
	start  = time.Date(2026, 12, 12, 1, 2, 3, 4000, time.UTC)
)

func actorCtx() context.Context {
	return entry.WithCall(entry.WithActor(context.Background(), entry.Actor{Kind: entry.ActorPerson, Ref: person, Via: entry.ViaSession}), entry.Call{Operation: "blob.object.delete", Method: "DELETE", Request: "r-1"})
}

func tombstone(facts map[string]any) entry.Entry {
	return entry.Entry{Kind: "blob.object.tombstoned", Target: entry.Ref{Kind: "blob.object", ID: thing}, Facts: facts}
}
