package keystore_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/organizationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

func record(version uint32, ref string) crypt.KeyRecord {
	return crypt.KeyRecord{ID: uuid.New(), Purpose: crypt.PurposeData, Version: version, State: crypt.StateActive, Ref: crypt.KeyRef(ref), Wrapped: crypt.NewWrapped([]byte("wrapped-" + ref))}
}

func TestTheStoreKeepsRetiresRewrapsAndDestroysKeys(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "keys-org")
	org := scope.Organization().ID()
	store := keystore.New()
	run := func(fn func(ctx context.Context, tx tenancy.Tx) error) {
		t.Helper()
		if err := tenancy.InOrg(t.Context(), scope, tenancy.Options{}, fn); err != nil {
			t.Fatal(err)
		}
	}
	first := record(1, "k1")
	run(func(ctx context.Context, tx tenancy.Tx) error {
		made, err := store.Insert(ctx, tx, org, first)
		if err != nil || !made {
			return fmt.Errorf("the first insert: %v, %w", made, err)
		}
		if made, err = store.Insert(ctx, tx, org, record(1, "k1")); err != nil || made {
			return fmt.Errorf("a second version 1 was made: %v, %w", made, err)
		}
		if err = store.Retire(ctx, tx, org, crypt.PurposeData); err != nil {
			return err
		}
		if made, err = store.Insert(ctx, tx, org, record(2, "k1")); err != nil || !made {
			return fmt.Errorf("version 2 after the retirement: %v, %w", made, err)
		}
		if err = store.Rewrap(ctx, tx, org, first.ID, "k2", crypt.NewWrapped([]byte("rewrapped"))); err != nil {
			return err
		}
		if err = store.Rewrap(ctx, tx, org, uuid.New(), "k2", crypt.NewWrapped([]byte("x"))); !errors.Is(err, crypt.ErrNoKey) {
			return fmt.Errorf("a rewrap of a key that is not there: %w", err)
		}
		return nil
	})
	run(func(ctx context.Context, tx tenancy.Tx) error {
		recs, err := store.List(ctx, tx, org)
		if err != nil || len(recs) != 2 {
			return fmt.Errorf("%d keys, %w", len(recs), err)
		}
		if recs[0].Version != 1 || recs[0].State != crypt.StateRetired || recs[0].Ref != "k2" || string(recs[0].Wrapped.Bytes()) != "rewrapped" ||
			recs[1].Version != 2 || recs[1].State != crypt.StateActive {
			return fmt.Errorf("the keys are not as they were left: %v", recs)
		}
		return store.Destroy(ctx, tx, org)
	})
	run(func(ctx context.Context, tx tenancy.Tx) error {
		recs, err := store.List(ctx, tx, org)
		if err != nil || len(recs) != 2 {
			return fmt.Errorf("%d keys after the destruction, %w", len(recs), err)
		}
		for _, r := range recs {
			if r.State != crypt.StateDestroyed || !r.Wrapped.IsZero() {
				return fmt.Errorf("a key survived: %v", r)
			}
		}
		return nil
	})
}

const planOrgs = 4000

func planOrgID(n int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("00000000-0000-7000-8000-%012x", n))
}

// Reading an Organization's keys is one indexed read however many Organizations there are: no table scan, and nothing thrown away.
func TestReadingKeysUsesTheIndexWithManyOrganizations(t *testing.T) {
	w, url := wall.NewCellAt(t)
	if err := organizationsfix.New(testlib.OwnerHandle(t, url)).SeedOrganizations(t.Context(), organizationsfix.SeedOrganizationsParams{HomeCell: w.Name(), Count: planOrgs}); err != nil {
		t.Fatal(err)
	}
	svc, err := crypt.New(crypt.Config{Provider: mustRing(t), Store: keystore.New(), Refs: crypt.FixedRef("k"), Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))})
	if err != nil {
		t.Fatal(err)
	}
	const workers = 8
	var tasks []*spawn.Task
	for worker := range workers {
		tasks = append(tasks, spawn.Go(t.Context(), "seed-keys", func(ctx context.Context) error {
			for n := worker + 1; n <= planOrgs; n += workers {
				org, gerr := w.GetByID(ctx, planOrgID(n))
				if gerr != nil {
					return gerr
				}
				if perr := svc.Provision(ctx, admin.OrgScope(org)); perr != nil {
					return perr
				}
			}
			return nil
		}))
	}
	for _, task := range tasks {
		if err = task.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	testlib.Analyze(t, url, "kernel.org_keys")
	dir := "kernel/crypt/keystore/internal/keysdb"
	org := planOrgID(planOrgs / 2).String()
	cases := []struct {
		name, query string
		args        []string
	}{
		{"list the keys", "listKeys", []string{"'" + org + "'::uuid"}},
		{"retire the active key", "retireKey", []string{"'" + org + "'::uuid", "'data'"}},
		{"destroy the keys", "destroyKeys", []string{"'" + org + "'::uuid"}},
	}
	for _, c := range cases {
		plan := testlib.ExplainGenericBound(t, url, org, dir, c.query, c.args...)
		if len(plan.SeqScans) > 0 {
			t.Errorf("%s reads %v from beginning to end", c.name, plan.SeqScans)
		}
		if plan.Discarded > 10*plan.Returned+10 {
			t.Errorf("%s reads and throws away %d rows to return %d", c.name, plan.Discarded, plan.Returned)
		}
	}
}

func mustRing(t *testing.T) *crypt.Keyring {
	t.Helper()
	ring, err := crypt.NewKeyring(map[crypt.KeyRef][]byte{"k": make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	return ring
}

func TestEveryMethodReportsAFailingDatabase(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "keys-fail")
	org := scope.Organization().ID()
	store := keystore.New()
	err := tenancy.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		gone, cancel := context.WithCancel(ctx)
		cancel()
		if _, lerr := store.List(gone, tx, org); lerr == nil {
			t.Error("List on a context that ended succeeded")
		}
		if _, ierr := store.Insert(gone, tx, org, record(1, "k")); ierr == nil {
			t.Error("Insert on a context that ended succeeded")
		}
		if rerr := store.Retire(gone, tx, org, crypt.PurposeData); rerr == nil {
			t.Error("Retire on a context that ended succeeded")
		}
		if rerr := store.Rewrap(gone, tx, org, uuid.New(), "k", crypt.NewWrapped(nil)); rerr == nil {
			t.Error("Rewrap on a context that ended succeeded")
		}
		if derr := store.Destroy(gone, tx, org); derr == nil {
			t.Error("Destroy on a context that ended succeeded")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
