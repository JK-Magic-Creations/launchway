package operate

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// The table of the round is global, so the wall cannot keep an Organization out of another's row. The table itself does: a
// transaction bound to one Organization writes only that Organization's row, whatever the statement names.
func TestEveryStatementThatWritesTheRoundRefusesAnotherOrganizationsRowInABoundTransaction(t *testing.T) {
	w := newWorld(t, nil, nil)
	a, b := w.org("round-a"), w.org("round-b")
	w.enqueue(b, "note", nil, Delay(time.Hour)) // b has a row that is waiting; a has none
	bID, now := b.Organization().ID(), w.q.now()
	writes := map[string]func(ctx context.Context, tx tenancy.Tx) error{
		"apply a wake to the row": func(ctx context.Context, tx tenancy.Tx) error {
			_, err := jobsdb.New(tx).ApplyWake(ctx, jobsdb.ApplyWakeParams{OrgID: bID, Ready: true, DueAt: now})
			return err
		},
		"settle the row": func(ctx context.Context, tx tenancy.Tx) error {
			_, err := jobsdb.New(tx).SettleOrganization(ctx, jobsdb.SettleOrganizationParams{OrgID: bID, IsReady: true, Weight: 20, RecheckMs: 1000, LookMs: 1000, Now: now})
			return err
		},
		"put needs in the row": func(ctx context.Context, tx tenancy.Tx) error {
			_, err := jobsdb.New(tx).ApplyNeeds(ctx, jobsdb.ApplyNeedsParams{OrgID: bID, Needs: []int32{7}, LookMs: 1000, Now: now})
			return err
		},
		"drop the row": func(ctx context.Context, tx tenancy.Tx) error {
			return jobsdb.New(tx).DropIdleOrganization(ctx, bID)
		},
		"hold the row": func(ctx context.Context, tx tenancy.Tx) error {
			return claimdb.New(tx).HoldOrganization(ctx, claimdb.HoldOrganizationParams{OrganizationID: bID, DelayMs: 1000, Now: now})
		},
		"forget the row": func(ctx context.Context, tx tenancy.Tx) error {
			return claimdb.New(tx).ForgetOrganization(ctx, bID)
		},
	}
	for name, write := range writes {
		err := tenancy.InOrg(t.Context(), a, tenancy.Options{}, write)
		if err == nil || !strings.Contains(testlib.ErrorText(err), "writes only that Organization's row") {
			t.Errorf("%s of another Organization's row from a bound transaction: %v", name, err)
		}
	}
	if n := jobOrgRows(t, w); n != 1 {
		t.Errorf("%d rows in the round after the refused writes, want b's one", n)
	}
	// The work bound to no Organization may write any row.
	if err := admin.Global(t.Context(), w.cell, "jobs.test", func(ctx context.Context, tx tenancy.Tx) error {
		return claimdb.New(tx).ForgetOrganization(ctx, bID)
	}); err != nil {
		t.Errorf("global work was refused: %v", err)
	}
	if n := jobOrgRows(t, w); n != 0 {
		t.Errorf("%d rows after global work forgot it", n)
	}
}

func TestAScopeForAnotherOrganizationIsRefusedAndNothingIsKept(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) {
		register(t, w, "note", noteHandler(&runs), KindOptions{})
		if err := w.reg.EveryOrganization("note", time.Minute); err != nil {
			t.Fatal(err)
		}
	}, nil)
	a, b := w.org("bound-a"), w.org("bound-b")
	for name, try := range map[string]func(ctx context.Context, tx tenancy.Tx) error{
		"enqueue": func(ctx context.Context, tx tenancy.Tx) error { _, e := w.q.Enqueue(ctx, tx, b, "note", nil); return e },
		"enqueue many": func(ctx context.Context, tx tenancy.Tx) error {
			_, e := w.q.EnqueueMany(ctx, tx, b, "note", []any{1, 2})
			return e
		},
		"subscribe":   func(ctx context.Context, tx tenancy.Tx) error { return w.q.Subscribe(ctx, tx, b, "note") },
		"retry":       func(ctx context.Context, tx tenancy.Tx) error { _, e := w.q.Retry(ctx, tx, b, uuid.New()); return e },
		"cancel":      func(ctx context.Context, tx tenancy.Tx) error { _, e := w.q.Cancel(ctx, tx, b, uuid.New()); return e },
		"stats":       func(ctx context.Context, tx tenancy.Tx) error { _, e := w.q.Stats(ctx, tx, b); return e },
		"stuck":       func(ctx context.Context, tx tenancy.Tx) error { _, e := w.q.Stuck(ctx, tx, b, uuid.Nil, 10); return e },
		"unsubscribe": func(ctx context.Context, tx tenancy.Tx) error { return w.q.Unsubscribe(ctx, tx, b, "note") },
	} {
		e := tenancy.InOrg(t.Context(), a, tenancy.Options{}, try)
		if !errors.Is(e, ErrWrongOrganization) {
			t.Errorf("%s with another Organization's scope: %v", name, e)
		}
	}
	for name, try := range map[string]func(ctx context.Context, tx tenancy.Tx) error{
		"stats": func(ctx context.Context, tx tenancy.Tx) error { _, e := w.q.Stats(ctx, tx, tenancy.Scope{}); return e },
		"stuck": func(ctx context.Context, tx tenancy.Tx) error {
			_, e := w.q.Stuck(ctx, tx, tenancy.Scope{}, uuid.Nil, 10)
			return e
		},
	} {
		if e := tenancy.InOrg(t.Context(), a, tenancy.Options{}, try); !errors.Is(e, tenancy.ErrNoScope) {
			t.Errorf("%s with no scope: %v", name, e)
		}
	}
	if n := jobOrgRows(t, w); n != 0 || w.stats(a) != (Stats{}) || w.stats(b) != (Stats{}) {
		t.Errorf("something was kept: %d rows in the round, %+v, %+v", n, w.stats(a), w.stats(b))
	}
}
