package sealer_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/sealer"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

const (
	hookTable  = "ping.hooks"
	hookColumn = "signing_sealed"
)

// marker is a plaintext no log line of the key service may ever contain.
const marker = "PLAINTEXT-MARKER-4f1c9d"

// unitsWorld is a key service, two Organizations, and the forms of a module (ping) that declared one sealed column.
type unitsWorld struct {
	t    *testing.T
	svc  *crypt.Service
	a, b tenancy.Scope
	run  worktest.Units
}

func newUnitsWorld(t *testing.T, module string) (*unitsWorld, *sealer.Units) {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i*5 + 1)
	}
	ring, err := crypt.NewKeyring(map[crypt.KeyRef][]byte{"kek-1": key})
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	svc, err := crypt.New(crypt.Config{Provider: ring, Store: keystore.New(), Refs: crypt.FixedRef("kek-1"),
		Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	if err != nil {
		t.Fatal(err)
	}
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{svc.Participant()}})
	t.Cleanup(func() { testlib.ScanText(t, "the log of the service", logs.String(), marker) })
	u := &unitsWorld{t: t, svc: svc, a: wall.NewOrganization(t, cell, "org-a"), b: wall.NewOrganization(t, cell, "org-b"),
		run: worktest.Units{Module: module, Recorder: recordtest.Memory(), Checker: wall.Checker(t, cell)}}
	for _, scope := range []tenancy.Scope{u.a, u.b} {
		if err := svc.Provision(t.Context(), scope); err != nil {
			t.Fatal(err)
		}
	}
	col, err := crypt.SealedColumn(hookTable, hookColumn)
	if err != nil {
		t.Fatal(err)
	}
	return u, sealer.For(svc, col)
}

func (u *unitsWorld) do(scope tenancy.Scope, fn func(ctx context.Context, wu *work.Unit) error) error {
	return u.run.Do(u.t.Context(), scope, false, fn)
}

func TestAModuleSealsAndOpensItsDeclaredColumnInItsUnitOfWork(t *testing.T) {
	u, forms := newUnitsWorld(t, "ping")
	row := uuid.New()
	secret := []byte("test-only-not-a-secret")
	var sealed []byte
	err := u.do(u.a, func(ctx context.Context, wu *work.Unit) (err error) {
		sealed, err = forms.SealIn(ctx, wu, hookTable, hookColumn, row, secret)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(secret, []byte("test-only-not-a-secret")) {
		t.Fatal("sealing changed the caller's plaintext")
	}
	var plain []byte
	err = u.do(u.a, func(ctx context.Context, wu *work.Unit) (err error) {
		plain, err = forms.OpenIn(ctx, wu, hookTable, hookColumn, row, sealed)
		return err
	})
	if err != nil || string(plain) != "test-only-not-a-secret" {
		t.Fatalf("opened %q, %v", plain, err)
	}
}

func TestAnotherOrganizationRowOrColumnCannotOpenWhatWasSealed(t *testing.T) {
	u, forms := newUnitsWorld(t, "ping")
	row := uuid.New()
	var sealed []byte
	if err := u.do(u.a, func(ctx context.Context, wu *work.Unit) (err error) {
		sealed, err = forms.SealIn(ctx, wu, hookTable, hookColumn, row, []byte("test-only-not-a-secret"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for name, try := range map[string]struct {
		scope tenancy.Scope
		row   uuid.UUID
	}{"another Organization": {u.b, row}, "another row": {u.a, uuid.New()}} {
		err := u.do(try.scope, func(ctx context.Context, wu *work.Unit) error {
			_, err := forms.OpenIn(ctx, wu, hookTable, hookColumn, try.row, sealed)
			return err
		})
		if !errors.Is(err, sealer.ErrCannotOpen) {
			t.Errorf("%s: err = %v, want ErrCannotOpen", name, err)
		}
	}
}

func TestAModuleCannotSealIntoAColumnItDidNotDeclareOrAnotherModulesSchema(t *testing.T) {
	u, forms := newUnitsWorld(t, "ping")
	other := sealer.For(u.svc)
	for name, try := range map[string]struct {
		forms         *sealer.Units
		table, column string
	}{
		"a column it did not declare":   {forms, hookTable, "other_sealed"},
		"a table it did not declare":    {forms, "ping.other", hookColumn},
		"a name that is not sealed":     {forms, hookTable, "signing"},
		"a unit that declared nothing":  {other, hookTable, hookColumn},
		"a table that is not qualified": {forms, "hooks", hookColumn},
	} {
		err := u.do(u.a, func(ctx context.Context, wu *work.Unit) error {
			_, err := try.forms.SealIn(ctx, wu, try.table, try.column, uuid.New(), []byte("test-only-not-a-secret"))
			return err
		})
		if !errors.Is(err, sealer.ErrNotDeclared) {
			t.Errorf("%s: err = %v, want ErrNotDeclared", name, err)
		}
	}
}

func TestAModuleOfAnotherNameCannotUseTheFormsOfPing(t *testing.T) {
	u, forms := newUnitsWorld(t, "git")
	err := u.do(u.a, func(ctx context.Context, wu *work.Unit) error {
		_, err := forms.SealIn(ctx, wu, hookTable, hookColumn, uuid.New(), []byte("test-only-not-a-secret"))
		return err
	})
	if !errors.Is(err, sealer.ErrNotDeclared) {
		t.Fatalf("err = %v, want ErrNotDeclared: the table is in the schema of another module", err)
	}
}

func TestOpenWithClearsThePlaintextWhenItsFunctionReturns(t *testing.T) {
	u, forms := newUnitsWorld(t, "ping")
	row := uuid.New()
	var sealed []byte
	if err := u.do(u.a, func(ctx context.Context, wu *work.Unit) (err error) {
		sealed, err = forms.SealIn(ctx, wu, hookTable, hookColumn, row, []byte(marker))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	errStop := errors.New("test: the function failed")
	var kept []byte
	err := u.do(u.a, func(ctx context.Context, wu *work.Unit) error {
		return forms.OpenWith(ctx, wu, hookTable, hookColumn, row, sealed, func(plain []byte) error {
			if string(plain) != marker {
				t.Errorf("the function was given %q", plain)
			}
			kept = plain
			return errStop
		})
	})
	if !errors.Is(err, errStop) {
		t.Fatalf("err = %v, want the function's error", err)
	}
	if !bytes.Equal(kept, make([]byte, len(kept))) || len(kept) == 0 {
		t.Fatal("the plaintext was not cleared after the function returned")
	}
}

func TestAFailedOpenLeavesNoPlaintextInTheLog(t *testing.T) {
	u, forms := newUnitsWorld(t, "ping")
	err := u.do(u.b, func(ctx context.Context, wu *work.Unit) error {
		row := uuid.New()
		sealed, err := forms.SealIn(ctx, wu, hookTable, hookColumn, row, []byte(marker))
		if err != nil {
			return err
		}
		_, err = forms.OpenIn(ctx, wu, hookTable, hookColumn, uuid.New(), sealed)
		return err
	})
	if !errors.Is(err, sealer.ErrCannotOpen) {
		t.Fatalf("err = %v, want ErrCannotOpen", err)
	}
	// The log of the service is scanned for the marker when the test ends (newWorld).
}
