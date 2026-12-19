package crypt_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

const (
	hookTable  = "ping.hooks"
	hookColumn = "signing_sealed"
)

// unitsWorld is a key service, two Organizations, and the forms of a module (ping) that declared one sealed column.
type unitsWorld struct {
	*world
	units crypt.Units
	run   worktest.Units
}

func newUnitsWorld(t *testing.T, module string) (*unitsWorld, *crypt.Units) {
	t.Helper()
	w := newWorld(t, nil)
	w.provision(w.a)
	w.provision(w.b)
	col, err := crypt.SealedColumn(hookTable, hookColumn)
	if err != nil {
		t.Fatal(err)
	}
	u := &unitsWorld{world: w, run: worktest.Units{Module: module, Recorder: recordtest.Memory(), Checker: wall.Checker(t, w.cell)}}
	return u, w.svc.UnitsFor(col)
}

func (u *unitsWorld) do(scope tenancy.Scope, fn func(ctx context.Context, wu *work.Unit) error) error {
	return u.run.Do(u.t.Context(), scope, false, fn)
}

func TestAModuleSealsAndOpensItsDeclaredColumnInItsUnitOfWork(t *testing.T) {
	u, forms := newUnitsWorld(t, "ping")
	row := uuid.New()
	secret := []byte("test-only-not-a-secret")
	var sealed crypt.Sealed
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
	var sealed crypt.Sealed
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
		if !errors.Is(err, crypt.ErrCannotOpen) {
			t.Errorf("%s: err = %v, want ErrCannotOpen", name, err)
		}
	}
}

func TestAModuleCannotSealIntoAColumnItDidNotDeclareOrAnotherModulesSchema(t *testing.T) {
	u, forms := newUnitsWorld(t, "ping")
	other := u.svc.UnitsFor()
	for name, try := range map[string]struct {
		forms         *crypt.Units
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
		if !errors.Is(err, crypt.ErrNotDeclared) {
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
	if !errors.Is(err, crypt.ErrNotDeclared) {
		t.Fatalf("err = %v, want ErrNotDeclared: the table is in the schema of another module", err)
	}
}

func TestOpenWithClearsThePlaintextWhenItsFunctionReturns(t *testing.T) {
	u, forms := newUnitsWorld(t, "ping")
	row := uuid.New()
	var sealed crypt.Sealed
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
	if !errors.Is(err, crypt.ErrCannotOpen) {
		t.Fatalf("err = %v, want ErrCannotOpen", err)
	}
	// The log of the service is scanned for the marker when the test ends (newWorld).
}
