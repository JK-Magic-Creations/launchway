package core

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

func TestInOrgInsideInOrgIsRefusedForTheSameAndForAnotherOrganization(t *testing.T) {
	w := newWorld(t)
	for name, inner := range map[string]Organization{"same": w.a, "other": w.b} {
		var innerErr error
		err := InOrg(t.Context(), OrgScope(w.a), Options{}, func(ctx context.Context, _ Tx) error {
			innerErr = InOrg(ctx, OrgScope(inner), Options{ReadOnly: true}, func(context.Context, Tx) error {
				t.Errorf("%s: the inner function ran", name)
				return nil
			})
			return nil
		})
		if err != nil || !errors.Is(innerErr, ErrNested) {
			t.Errorf("%s: outer %v, inner %v: want the inner call refused with ErrNested", name, err, innerErr)
		}
	}
}

func TestGlobalWorkInsideInOrgAndInOrgInsideGlobalWorkAreRefused(t *testing.T) {
	w := newWorld(t)
	var got error
	outerErr := InOrg(t.Context(), OrgScope(w.a), Options{}, func(ctx context.Context, _ Tx) error {
		got = Global(ctx, w.cell, "test.nested", func(context.Context, data.DBTX) error { return nil })
		return nil
	})
	if outerErr != nil || !errors.Is(got, ErrNested) {
		t.Errorf("global work inside the door: %v, %v", outerErr, got)
	}
	got = Global(t.Context(), w.cell, "test.nested", func(ctx context.Context, _ data.DBTX) error {
		return InOrg(ctx, OrgScope(w.a), Options{ReadOnly: true}, func(context.Context, Tx) error { return nil })
	})
	if !errors.Is(got, ErrNested) {
		t.Errorf("the door inside global work: %v", got)
	}
}

// With a pool of four connections, four callers that each hold one and ask for a second used to wait on each other for
// ever. Now the second ask is refused at once, so all four finish.
func TestAPoolOfFourWithFourNestedCallersDoesNotHang(t *testing.T) {
	url := testlib.DatabaseURL(t, fixture.Source())
	pool, err := data.Open(t.Context(), data.Config{URL: url, MaxConns: 4, LockTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cell := cellOn(t, pool, "c1")
	org := mustCreate(t, cell, "pooled")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	errs, outer := make([]error, 4), make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outer[i] = InOrg(ctx, OrgScope(org), Options{}, func(ctx context.Context, _ Tx) error {
				errs[i] = InOrg(ctx, OrgScope(org), Options{}, func(ctx context.Context, tx Tx) error {
					_, e := fixturedb.New(tx).CountVisibleWidgets(ctx)
					return e
				})
				return nil
			})
		}()
	}
	wg.Wait()
	for i, e := range errs {
		if outer[i] != nil || !errors.Is(e, ErrNested) {
			t.Errorf("caller %d: %v, %v", i, outer[i], e)
		}
	}
	if ctx.Err() != nil {
		t.Fatal("the callers did not finish in time")
	}
}

// A nested call that uses the caller's own context (captured by the closure) is not marked as nested: it asks for a second
// connection. With every connection held that wait would last for ever; it now ends with a clear error after the bound.
func TestAPoolOfFourWithFourCallersUsingTheOuterContextFailsFastNotForEver(t *testing.T) {
	url := testlib.DatabaseURL(t, fixture.Source())
	pool, err := data.Open(t.Context(), data.Config{URL: url, MaxConns: 4, AcquireTimeout: 500 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cell := cellOn(t, pool, "c1")
	org := mustCreate(t, cell, "pooled-outer")
	outerCtx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var holding, asked sync.WaitGroup
	holding.Add(4)
	asked.Add(4)
	errs, outer := make([]error, 4), make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outer[i] = InOrg(outerCtx, OrgScope(org), Options{}, func(context.Context, Tx) error {
				holding.Done()
				holding.Wait() // every connection is held before anyone asks for a second
				errs[i] = InOrg(outerCtx, OrgScope(org), Options{}, func(context.Context, Tx) error { return nil })
				// Nobody lets go of its connection until every second ask has been answered, so the pool stays exhausted for
				// the whole of every ask however late a caller starts: no ask can be served by a connection another released.
				asked.Done()
				asked.Wait()
				return nil
			})
		}()
	}
	wg.Wait()
	for i, e := range errs {
		if outer[i] != nil || !errors.Is(e, data.ErrPoolExhausted) {
			t.Errorf("caller %d: %v, %v: want the second ask refused with ErrPoolExhausted", i, outer[i], e)
		}
	}
	if outerCtx.Err() != nil {
		t.Fatal("the callers did not finish in time")
	}
}

func TestSequentialCallsAndTheContextMarkOfAFinishedCallAreFine(t *testing.T) {
	w := newWorld(t)
	var kept context.Context
	if err := InOrg(t.Context(), OrgScope(w.a), Options{}, func(ctx context.Context, _ Tx) error {
		kept = ctx
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A context taken out of a finished call still says "inside": reusing it for a new call is refused, which is the safe side.
	if err := InOrg(kept, OrgScope(w.a), Options{ReadOnly: true}, func(context.Context, Tx) error { return nil }); !errors.Is(err, ErrNested) {
		t.Errorf("a context kept from inside a call: %v", err)
	}
	if err := InOrg(t.Context(), OrgScope(w.a), Options{}, func(context.Context, Tx) error { return nil }); err != nil {
		t.Errorf("a second call after the first: %v", err)
	}
}

func TestReadGlobalWorkRecordsNothingAndIsRefusedInsideOtherWork(t *testing.T) {
	w := newWorld(t)
	before, err := w.cell.Pending(t.Context(), uuid.Nil, MaxPageSize)
	if err != nil {
		t.Fatal(err)
	}
	var ran int
	if err = ReadGlobal(t.Context(), w.cell, func(context.Context, data.DBTX) error { ran++; return nil }); err != nil || ran != 1 {
		t.Fatalf("read-only global work: ran %d times, %v", ran, err)
	}
	after, err := w.cell.Pending(t.Context(), uuid.Nil, MaxPageSize)
	if err != nil || len(after) != len(before) {
		t.Errorf("a read left %d events, had %d: %v", len(after), len(before), err)
	}
	if err = ReadGlobal(t.Context(), nil, func(context.Context, data.DBTX) error { return nil }); !errors.Is(err, ErrNoCell) {
		t.Errorf("no cell: %v", err)
	}
	var inner error
	err = ReadGlobal(t.Context(), w.cell, func(ctx context.Context, _ data.DBTX) error {
		inner = ReadGlobal(ctx, w.cell, func(context.Context, data.DBTX) error { return nil })
		return nil
	})
	if err != nil || !errors.Is(inner, ErrNested) {
		t.Errorf("read-only work inside read-only work: %v, %v", err, inner)
	}
	err = InOrg(t.Context(), OrgScope(w.a), Options{ReadOnly: true}, func(ctx context.Context, _ Tx) error {
		inner = ReadGlobal(ctx, w.cell, func(context.Context, data.DBTX) error { return nil })
		return nil
	})
	if err != nil || !errors.Is(inner, ErrNested) {
		t.Errorf("read-only global work inside the door: %v, %v", err, inner)
	}
}

// The door tells a function whether each of its statements sees what was committed before it began: at ReadCommitted only. A
// context the door did not give says no.
func TestTheDoorSaysWhetherItsTransactionReadsWhatIsCommitted(t *testing.T) {
	w := newWorld(t)
	for level, want := range map[Isolation]bool{ReadCommitted: true, RepeatableRead: false, Serializable: false} {
		var got bool
		if err := InOrg(t.Context(), OrgScope(w.a), Options{ReadOnly: true, Isolation: level}, func(ctx context.Context, _ Tx) error {
			got = ReadsCommitted(ctx)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("isolation %d: ReadsCommitted is %v", level, got)
		}
	}
	if ReadsCommitted(t.Context()) {
		t.Error("a context the door did not give says it reads what is committed")
	}
}
