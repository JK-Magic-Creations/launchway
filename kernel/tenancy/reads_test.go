package tenancy_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// within runs fn in a transaction of a fresh Organization, and fails the test when the transaction does.
func within(t *testing.T, fn func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, q *fixturedb.Queries)) {
	t.Helper()
	_, org := world(t)
	scope := admin.OrgScope(org)
	if err := tenancy.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		fn(ctx, tx, scope, fixturedb.New(tx))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func widget(ctx context.Context, q *fixturedb.Queries, scope tenancy.Scope, name string) error {
	_, err := q.CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: scope.Organization().ID(), ID: uuid.New(), Name: name})
	return err
}

func widgets(t *testing.T, ctx context.Context, q *fixturedb.Queries) int64 {
	t.Helper()
	n, err := q.CountVisibleWidgets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// What a kernel part answers when it was passed by a concurrent unit is the conflict a module already knows, with the reason,
// and nothing else: not a repeat, a refused value or a timeout.
func TestRunAgainIsTheConflictAndSaysWhy(t *testing.T) {
	_, org := world(t)
	err := tenancy.InOrg(t.Context(), admin.OrgScope(org), tenancy.Options{}, func(context.Context, tenancy.Tx) error {
		return tenancy.RunAgain("the node was passed")
	})
	if !tenancy.IsConflicting(err) || !strings.Contains(err.Error(), "the node was passed") {
		t.Fatalf("run again: %v", err)
	}
	if tenancy.IsTimeout(err) || tenancy.IsDuplicate(err) || tenancy.IsRefusedValue(err) || tenancy.IsWallViolation(err) || tenancy.IsNoRows(err) {
		t.Errorf("a conflict taken for something else: %v", err)
	}
}

// A lent transaction works for the call and refuses every kind of statement once the call is over.
func TestALentTransactionRefusesEveryStatementAfterItsCall(t *testing.T) {
	within(t, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, q *fixturedb.Queries) {
		var kept *fixturedb.Queries
		if err := tenancy.Lend(ctx, tx, 0, func(ctx context.Context, lent tenancy.Tx) error {
			kept = fixturedb.New(lent)
			return widget(ctx, kept, scope, "during")
		}); err != nil {
			t.Fatal(err)
		}
		if err := widget(ctx, kept, scope, "after"); !errors.Is(err, tenancy.ErrLentClosed) {
			t.Errorf("a query of one row: %v", err)
		}
		if _, err := kept.ListWidgets(ctx, scope.Organization().ID()); !errors.Is(err, tenancy.ErrLentClosed) {
			t.Errorf("a query: %v", err)
		}
		if err := kept.Sleep(ctx, 0); !errors.Is(err, tenancy.ErrLentClosed) {
			t.Errorf("a statement: %v", err)
		}
		if n := widgets(t, ctx, q); n != 1 {
			t.Errorf("%d widgets: the write of the call stays and no later one is made", n)
		}
	})
}

// A lent call that fails, or whose statement runs too long, keeps nothing it wrote and leaves the transaction alive; one that
// succeeds leaves the transaction its own statement timeout.
func TestALentCallThatFailsKeepsNothingAndLeavesTheTransactionAlive(t *testing.T) {
	within(t, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, q *fixturedb.Queries) {
		refused := errors.New("the hook refuses")
		err := tenancy.Lend(ctx, tx, time.Second, func(ctx context.Context, lent tenancy.Tx) error {
			if err := widget(ctx, fixturedb.New(lent), scope, "lost"); err != nil {
				return err
			}
			return refused
		})
		if !errors.Is(err, refused) || widgets(t, ctx, q) != 0 {
			t.Errorf("a failed call: %v, %d widgets", err, widgets(t, ctx, q))
		}
		err = tenancy.Lend(ctx, tx, 50*time.Millisecond, func(ctx context.Context, lent tenancy.Tx) error {
			return fixturedb.New(lent).Sleep(ctx, 10)
		})
		if !tenancy.StatementTimedOut(err) || tenancy.StatementTimedOut(refused) {
			t.Errorf("a statement over the time of the call: %v", err)
		}
		if err = tenancy.Lend(ctx, tx, 50*time.Millisecond, func(context.Context, tenancy.Tx) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if err = q.Sleep(ctx, 0.2); err != nil {
			t.Errorf("the transaction's own timeout after a lent call: %v", err)
		}
	})
}

// A brief hold bounds the reads made in it, and its release puts the transaction back: a read it ended does not abort the
// transaction, and later statements have their own time.
func TestABriefHoldIsReleasedAndTheTransactionLivesOn(t *testing.T) {
	within(t, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, q *fixturedb.Queries) {
		for _, timeout := range []time.Duration{0, 50 * time.Millisecond} {
			settled, release, err := tenancy.HoldToIndexesBriefly(ctx, tx, timeout)
			if err != nil {
				t.Fatal(err)
			}
			if age := time.Since(settled); age < tenancy.SettleAfter-time.Minute || age > tenancy.SettleAfter+time.Minute {
				t.Errorf("settled %v ago, want about %v", age, tenancy.SettleAfter)
			}
			if timeout > 0 {
				if err = q.Sleep(ctx, 10); !tenancy.StatementTimedOut(err) {
					t.Errorf("a read over its time: %v", err)
				}
			}
			// The caller has given up: the release happens all the same.
			gone, cancel := context.WithCancel(ctx)
			cancel()
			if err = release(gone); err != nil {
				t.Fatal(err)
			}
		}
		if err := q.Sleep(ctx, 0.2); err != nil {
			t.Errorf("after the hold: %v", err)
		}
		if err := widget(ctx, q, scope, "after"); err != nil {
			t.Errorf("a write after the hold: %v", err)
		}
		if _, err := tenancy.HoldToIndexes(ctx, tx); err != nil {
			t.Errorf("a hold to the end of the transaction: %v", err)
		}
	})
}

// The context of a clean-up outlives the caller's: it keeps the values, is not cancelled with it, and has a deadline of its own.
func TestTheContextOfACleanUpOutlivesItsCaller(t *testing.T) {
	type key struct{}
	caller, cancel := context.WithCancel(context.WithValue(t.Context(), key{}, "kept"))
	cancel()
	ctx, stop := tenancy.Cleanup(caller)
	defer stop()
	if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil || ctx.Value(key{}) != "kept" {
		t.Errorf("err %v, value %v, a deadline %t", ctx.Err(), ctx.Value(key{}), ok)
	}
}

// A setting is read only for a scope; one the operator gave no value answers so.
func TestAModuleSettingIsReadOnlyForAScope(t *testing.T) {
	within(t, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, _ *fixturedb.Queries) {
		if v, ok, err := tenancy.ModuleSetting(ctx, tx, scope, "notes", "size"); err != nil || ok || v != "" {
			t.Errorf("no value given: %q %t %v", v, ok, err)
		}
		if _, _, err := tenancy.ModuleSetting(ctx, tx, tenancy.Scope{}, "notes", "size"); !errors.Is(err, tenancy.ErrNoScope) {
			t.Errorf("a zero scope: %v", err)
		}
	})
}

// The digest the start-up check holds a trigger to does not depend on the table it is on, and does on what it does; every kind of
// entry of the installation's trail is explained.
func TestWhatTheStartUpCheckAndTheTrailAreHeldTo(t *testing.T) {
	trigger := func(table, when string) string {
		return tenancy.TriggerDigest("CREATE TRIGGER t "+when+" ON "+table+" FOR EACH ROW EXECUTE FUNCTION kernel.unit_commit('"+table+"')", table, table)
	}
	if trigger("a.one", "AFTER INSERT") != trigger("a.two", "AFTER INSERT") || trigger("a.one", "AFTER INSERT") == trigger("a.one", "AFTER DELETE") {
		t.Error("the digest of a trigger")
	}
	kinds := tenancy.TrailKinds()
	if len(kinds) == 0 {
		t.Fatal("no kinds of entry")
	}
	for _, k := range kinds {
		if k.Kind == "" || k.Explain == "" {
			t.Errorf("a kind with no name or no explanation: %+v", k)
		}
	}
}
