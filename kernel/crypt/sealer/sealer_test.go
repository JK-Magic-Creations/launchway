package sealer_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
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
	// A second column of the same table, and the same column of a second table: both declared, so that a value sealed for one is
	// tried against the other.
	otherColumn = "other_sealed"
	otherTable  = "ping.keys"
)

// marker is a plaintext no log line of the key service may ever contain.
const marker = "PLAINTEXT-MARKER-4f1c9d"

// unitsWorld is a key service, two Organizations, and the forms of a module (ping) that declared one sealed column.
type unitsWorld struct {
	t    *testing.T
	svc  *crypt.Service
	a, b tenancy.Scope
	run  worktest.Units
	ring *crypt.Keyring
	cols []crypt.Column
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
		if err = svc.Provision(t.Context(), scope); err != nil {
			t.Fatal(err)
		}
	}
	u.ring = ring
	for _, c := range [][2]string{{hookTable, hookColumn}, {hookTable, otherColumn}, {otherTable, hookColumn}} {
		col, cerr := crypt.SealedColumn(c[0], c[1])
		if cerr != nil {
			t.Fatal(cerr)
		}
		u.cols = append(u.cols, col)
	}
	return u, sealer.For(svc, u.cols...)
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
		"a column it did not declare":   {forms, hookTable, "third_sealed"},
		"a table it did not declare":    {forms, "ping.nothing", hookColumn},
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

// seals one value for the Organization of the scope, in the column, and returns the bytes to store.
func (u *unitsWorld) seal(scope tenancy.Scope, forms *sealer.Units, table, column string, row uuid.UUID, text string) []byte {
	u.t.Helper()
	var out []byte
	err := u.do(scope, func(ctx context.Context, wu *work.Unit) (err error) {
		out, err = forms.SealIn(ctx, wu, table, column, row, []byte(text))
		return err
	})
	if err != nil {
		u.t.Fatal(err)
	}
	return out
}

func (u *unitsWorld) open(scope tenancy.Scope, forms *sealer.Units, table, column string, row uuid.UUID, stored []byte) ([]byte, error) {
	var out []byte
	err := u.do(scope, func(ctx context.Context, wu *work.Unit) (err error) {
		out, err = forms.OpenIn(ctx, wu, table, column, row, stored)
		return err
	})
	return out, err
}

// A forms value that is nil (a module that declared nothing has Kit.Sealer() == nil) refuses, and does not panic.
func TestNilFormsRefuseInsteadOfPanicking(t *testing.T) {
	u, _ := newUnitsWorld(t, "ping")
	var none *sealer.Units
	err := u.do(u.a, func(ctx context.Context, wu *work.Unit) error {
		if _, err := none.SealIn(ctx, wu, hookTable, hookColumn, uuid.New(), []byte("test-only-not-a-secret")); !errors.Is(err, sealer.ErrNotDeclared) {
			t.Errorf("SealIn on nil forms: %v", err)
		}
		if _, err := none.OpenIn(ctx, wu, hookTable, hookColumn, uuid.New(), []byte("x")); !errors.Is(err, sealer.ErrNotDeclared) {
			t.Errorf("OpenIn on nil forms: %v", err)
		}
		return none.OpenWith(ctx, wu, hookTable, hookColumn, uuid.New(), []byte("x"), func([]byte) error { return nil })
	})
	if !errors.Is(err, sealer.ErrNotDeclared) {
		t.Fatalf("OpenWith on nil forms: %v", err)
	}
}

// A value sealed for one declared column does not open from another declared column, of the same table or of another table.
func TestAValueDoesNotOpenFromAnotherDeclaredColumnOrTable(t *testing.T) {
	u, forms := newUnitsWorld(t, "ping")
	row := uuid.New()
	stored := u.seal(u.a, forms, hookTable, hookColumn, row, "test-only-not-a-secret")
	for name, c := range map[string][2]string{"another column": {hookTable, otherColumn}, "another table": {otherTable, hookColumn}} {
		if _, err := u.open(u.a, forms, c[0], c[1], row, stored); !errors.Is(err, sealer.ErrCannotOpen) {
			t.Errorf("%s: err = %v, want ErrCannotOpen", name, err)
		}
	}
	if plain, err := u.open(u.a, forms, hookTable, hookColumn, row, stored); err != nil || string(plain) != "test-only-not-a-secret" {
		t.Fatalf("its own column: %q, %v", plain, err)
	}
}

// A key rotated after a value was sealed still opens it, and values sealed after the rotation open too.
func TestARotatedKeyStillOpensOldValues(t *testing.T) {
	u, forms := newUnitsWorld(t, "ping")
	row := uuid.New()
	old := u.seal(u.a, forms, hookTable, hookColumn, row, "test-only-old")
	if err := u.svc.Rotate(t.Context(), u.a, crypt.PurposeData); err != nil {
		t.Fatal(err)
	}
	fresh := u.seal(u.a, forms, hookTable, hookColumn, row, "test-only-new")
	for name, c := range map[string]struct {
		stored []byte
		want   string
	}{"old": {old, "test-only-old"}, "new": {fresh, "test-only-new"}} {
		if plain, err := u.open(u.a, forms, hookTable, hookColumn, row, c.stored); err != nil || string(plain) != c.want {
			t.Errorf("%s value after the rotation: %q, %v", name, plain, err)
		}
	}
}

// After the Organization's keys were destroyed (crypto-shred) its values are unreadable, and sealing fails the same way.
func TestAShreddedOrganizationsValuesAreUnreadable(t *testing.T) {
	u, forms := newUnitsWorld(t, "ping")
	row := uuid.New()
	stored := u.seal(u.a, forms, hookTable, hookColumn, row, "test-only-not-a-secret")
	if err := u.svc.Shred(t.Context(), u.a); err != nil {
		t.Fatal(err)
	}
	if _, err := u.open(u.a, forms, hookTable, hookColumn, row, stored); !errors.Is(err, sealer.ErrCannotOpen) {
		t.Errorf("open after the shred: %v, want ErrCannotOpen", err)
	}
	err := u.do(u.a, func(ctx context.Context, wu *work.Unit) error {
		_, err := forms.SealIn(ctx, wu, hookTable, hookColumn, uuid.New(), []byte("test-only-not-a-secret"))
		return err
	})
	if !errors.Is(err, sealer.ErrCannotOpen) {
		t.Errorf("seal after the shred: %v, want ErrCannotOpen", err)
	}
}

// downProvider is a key provider that fails to unwrap while it is down (the key service is unreachable), and counts what it was asked.
type downProvider struct {
	crypt.KeyProvider
	down  *atomic.Bool
	asked *atomic.Int32
}

func (d downProvider) Unwrap(ctx context.Context, ref crypt.KeyRef, wrapped, bound []byte) ([]byte, error) {
	if d.asked != nil {
		d.asked.Add(1)
	}
	if d.down.Load() {
		return nil, errors.New("test: the key service is down")
	}
	return d.KeyProvider.Unwrap(ctx, ref, wrapped, bound)
}

// A key service that cannot be reached is ErrKeyUnavailable, which a module may retry; a malformed stored value is ErrCannotOpen.
func TestAKeyServiceThatCannotBeReachedIsRetryableAndAMalformedValueIsNot(t *testing.T) {
	u, forms := newUnitsWorld(t, "ping")
	row := uuid.New()
	stored := u.seal(u.a, forms, hookTable, hookColumn, row, "test-only-not-a-secret")
	var down atomic.Bool
	down.Store(true)
	cold, err := crypt.New(crypt.Config{Provider: downProvider{KeyProvider: u.ring, down: &down}, Store: keystore.New(), Refs: crypt.FixedRef("kek-1"),
		Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))})
	if err != nil {
		t.Fatal(err)
	}
	coldForms := sealer.For(cold, u.cols...)
	if _, err = u.open(u.a, coldForms, hookTable, hookColumn, row, stored); !errors.Is(err, sealer.ErrKeyUnavailable) {
		t.Errorf("a key service that is down: %v, want ErrKeyUnavailable", err)
	}
	down.Store(false)
	if plain, oerr := u.open(u.a, coldForms, hookTable, hookColumn, row, stored); oerr != nil || string(plain) != "test-only-not-a-secret" {
		t.Errorf("the key service back: %q, %v", plain, oerr)
	}
	if _, err = u.open(u.a, forms, hookTable, hookColumn, row, []byte("not a sealed value")); !errors.Is(err, sealer.ErrCannotOpen) {
		t.Errorf("a malformed value: %v, want ErrCannotOpen", err)
	}
	if err = u.do(u.a, func(ctx context.Context, wu *work.Unit) error {
		_, serr := forms.SealIn(ctx, wu, hookTable, hookColumn, uuid.Nil, []byte("x"))
		return serr
	}); !errors.Is(err, sealer.ErrInvalid) {
		t.Errorf("a nil row: %v, want ErrInvalid", err)
	}
}

const blindColumn = "signing_bidx"

func blindForms(t *testing.T, u *unitsWorld) *sealer.Units {
	t.Helper()
	col, err := crypt.BlindColumn(hookTable, blindColumn)
	if err != nil {
		t.Fatal(err)
	}
	return sealer.For(u.svc, col)
}

func (u *unitsWorld) blind(forms *sealer.Units, scope tenancy.Scope, table, column string, value []byte) ([]byte, error) {
	var index []byte
	err := u.do(scope, func(ctx context.Context, wu *work.Unit) (err error) {
		index, err = forms.BlindIn(ctx, wu, table, column, value)
		return err
	})
	return index, err
}

func TestAModuleMakesTheBlindIndexOfADeclaredColumnAndEqualValuesOfOneOrganizationGiveEqualIndexes(t *testing.T) {
	u, _ := newUnitsWorld(t, "ping")
	forms := blindForms(t, u)
	first, err := u.blind(forms, u.a, hookTable, blindColumn, []byte("sha256:aaaa"))
	if err != nil || len(first) != crypt.BlindLen {
		t.Fatalf("index %d bytes, %v, want %d bytes", len(first), err, crypt.BlindLen)
	}
	again, err := u.blind(forms, u.a, hookTable, blindColumn, []byte("sha256:aaaa"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := u.blind(forms, u.a, hookTable, blindColumn, []byte("sha256:bbbb"))
	if err != nil {
		t.Fatal(err)
	}
	if !crypt.EqualBlind(first, again) || crypt.EqualBlind(first, other) {
		t.Errorf("equal values gave equal indexes: %v; different values gave different ones: %v", crypt.EqualBlind(first, again), !crypt.EqualBlind(first, other))
	}
}

func TestTheSameValueHasADifferentBlindIndexInAnotherOrganization(t *testing.T) {
	u, _ := newUnitsWorld(t, "ping")
	forms := blindForms(t, u)
	a, errA := u.blind(forms, u.a, hookTable, blindColumn, []byte("sha256:aaaa"))
	b, errB := u.blind(forms, u.b, hookTable, blindColumn, []byte("sha256:aaaa"))
	if errA != nil || errB != nil || crypt.EqualBlind(a, b) {
		t.Fatalf("the same value gave the same index to two Organizations (%v, %v)", errA, errB)
	}
}

func TestAModuleCannotMakeABlindIndexOfAColumnItDidNotDeclare(t *testing.T) {
	u, sealed := newUnitsWorld(t, "ping")
	forms := blindForms(t, u)
	for name, try := range map[string]struct {
		forms         *sealer.Units
		table, column string
	}{
		"another column":         {forms, hookTable, "other_bidx"},
		"another table":          {forms, otherTable, blindColumn},
		"a sealed column's name": {forms, hookTable, hookColumn},
		"a module of no blinds":  {sealed, hookTable, blindColumn},
		"a nil set of forms":     {nil, hookTable, blindColumn},
		"another module":         {forms, "notes.hooks", blindColumn},
	} {
		if _, err := u.blind(try.forms, u.a, try.table, try.column, []byte("v")); !errors.Is(err, sealer.ErrNotDeclared) {
			t.Errorf("%s: err = %v, want ErrNotDeclared", name, err)
		}
	}
	if _, err := u.blind(forms, u.a, hookTable, blindColumn, nil); !errors.Is(err, sealer.ErrInvalid) {
		t.Errorf("an empty value: %v, want ErrInvalid", err)
	}
}

func TestTheSealedFormsRefuseABlindColumnAndTheBlindFormRefusesASealedOne(t *testing.T) {
	u, _ := newUnitsWorld(t, "ping")
	col, err := crypt.BlindColumn(hookTable, blindColumn)
	if err != nil {
		t.Fatal(err)
	}
	mixed := sealer.For(u.svc, append(u.cols, col)...)
	if _, err = u.blind(mixed, u.a, hookTable, hookColumn, []byte("v")); !errors.Is(err, sealer.ErrNotDeclared) {
		t.Errorf("a blind index of a sealed column: %v, want ErrNotDeclared", err)
	}
	err = u.do(u.a, func(ctx context.Context, wu *work.Unit) error {
		_, serr := mixed.SealIn(ctx, wu, hookTable, blindColumn, uuid.New(), []byte("v"))
		return serr
	})
	if !errors.Is(err, sealer.ErrNotDeclared) {
		t.Errorf("sealing into a blind column: %v, want ErrNotDeclared", err)
	}
}

func TestALookupFindsTheIndexMadeUnderTheKeyBeforeARotationAndTheNewOne(t *testing.T) {
	u, _ := newUnitsWorld(t, "ping")
	forms := blindForms(t, u)
	before, err := u.blind(forms, u.a, hookTable, blindColumn, []byte("sha256:aaaa"))
	if err != nil {
		t.Fatal(err)
	}
	var found [][]byte
	err = u.do(u.a, func(ctx context.Context, wu *work.Unit) (err error) {
		found, err = forms.BlindCandidatesIn(ctx, wu, hookTable, blindColumn, []byte("sha256:aaaa"))
		return err
	})
	if err != nil || len(found) == 0 || !crypt.EqualBlind(found[0], before) {
		t.Fatalf("candidates %d, %v: the first is not the index the module stored", len(found), err)
	}
	for name, forms := range map[string]*sealer.Units{"a column not declared": sealer.For(u.svc), "nil forms": nil} {
		err = u.do(u.a, func(ctx context.Context, wu *work.Unit) error {
			_, cerr := forms.BlindCandidatesIn(ctx, wu, hookTable, blindColumn, []byte("v"))
			return cerr
		})
		if !errors.Is(err, sealer.ErrNotDeclared) {
			t.Errorf("%s: %v, want ErrNotDeclared", name, err)
		}
	}
	err = u.do(u.a, func(ctx context.Context, wu *work.Unit) error {
		_, cerr := forms.BlindCandidatesIn(ctx, wu, hookTable, blindColumn, nil)
		return cerr
	})
	if !errors.Is(err, sealer.ErrInvalid) {
		t.Errorf("an empty value: %v, want ErrInvalid", err)
	}
}

func TestTheSameValueHasADifferentBlindIndexInTwoColumnsOfOneOrganizationAndOfTwoTables(t *testing.T) {
	u, _ := newUnitsWorld(t, "ping")
	var cols []crypt.Column
	for _, c := range [][2]string{{hookTable, blindColumn}, {hookTable, "other_bidx"}, {otherTable, blindColumn}} {
		col, err := crypt.BlindColumn(c[0], c[1])
		if err != nil {
			t.Fatal(err)
		}
		cols = append(cols, col)
	}
	forms := sealer.For(u.svc, cols...)
	var got [][]byte
	for _, c := range [][2]string{{hookTable, blindColumn}, {hookTable, "other_bidx"}, {otherTable, blindColumn}} {
		index, err := u.blind(forms, u.a, c[0], c[1], []byte("sha256:aaaa"))
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, index)
	}
	for i := range got {
		for j := i + 1; j < len(got); j++ {
			if crypt.EqualBlind(got[i], got[j]) {
				t.Errorf("columns %d and %d of one Organization gave the same index for one value: a lookup in one finds the other's rows", i, j)
			}
		}
	}
}

// cold makes the forms over a key service that has no key in memory, with the switch that takes its provider down and the count of what the
// provider was asked.
func (u *unitsWorld) cold() (forms *sealer.Units, down *atomic.Bool, asked *atomic.Int32) {
	u.t.Helper()
	down, asked = new(atomic.Bool), new(atomic.Int32)
	svc, err := crypt.New(crypt.Config{Provider: downProvider{KeyProvider: u.ring, down: down, asked: asked}, Store: keystore.New(), Refs: crypt.FixedRef("kek-1"),
		Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))})
	if err != nil {
		u.t.Fatal(err)
	}
	return sealer.For(svc, u.cols...), down, asked
}

// After WarmIn a unit seals and opens with no call to the key service: it works while the provider is down, and the provider is asked nothing.
func TestAUnitThatWarmedItsKeysSealsAndOpensWithNoCallToTheKeyService(t *testing.T) {
	u, _ := newUnitsWorld(t, "ping")
	forms, down, asked := u.cold()
	row := uuid.New()
	err := u.do(u.a, func(ctx context.Context, wu *work.Unit) error {
		if err := forms.WarmIn(ctx, wu); err != nil {
			return err
		}
		warmed := asked.Load()
		if warmed == 0 {
			t.Error("the warming of a service with no key in memory asked the provider nothing")
		}
		down.Store(true)
		sealed, err := forms.SealIn(ctx, wu, hookTable, hookColumn, row, []byte("test-only-not-a-secret"))
		if err != nil {
			return err
		}
		plain, err := forms.OpenIn(ctx, wu, hookTable, hookColumn, row, sealed)
		if err == nil && string(plain) != "test-only-not-a-secret" {
			t.Errorf("opened %q", plain)
		}
		if n := asked.Load(); n != warmed {
			t.Errorf("the provider was asked %d times after the keys were warmed", n-warmed)
		}
		return err
	})
	if err != nil {
		t.Fatalf("with the key service down after the warming: %v", err)
	}
	// The keys of another Organization were not warmed: its first seal does need the provider.
	if err = u.do(u.b, func(ctx context.Context, wu *work.Unit) error {
		_, serr := forms.SealIn(ctx, wu, hookTable, hookColumn, row, []byte("test-only-not-a-secret"))
		return serr
	}); !errors.Is(err, sealer.ErrKeyUnavailable) {
		t.Errorf("a seal for an Organization whose keys were not warmed: %v, want ErrKeyUnavailable", err)
	}
}

// WarmIn refuses what it cannot warm with the errors a module tells apart: a key service that is down may be tried again and then works, keys
// that were destroyed can never be read.
func TestWarmingSaysWhyTheKeysCannotBeRead(t *testing.T) {
	u, _ := newUnitsWorld(t, "ping")
	forms, down, _ := u.cold()
	warm := func(scope tenancy.Scope) error {
		return u.do(scope, func(ctx context.Context, wu *work.Unit) error { return forms.WarmIn(ctx, wu) })
	}
	down.Store(true)
	if err := warm(u.a); !errors.Is(err, sealer.ErrKeyUnavailable) {
		t.Errorf("a key service that is down: %v, want ErrKeyUnavailable", err)
	}
	down.Store(false)
	if err := warm(u.a); err != nil {
		t.Errorf("the key service back: %v", err)
	}
	if err := u.svc.Shred(t.Context(), u.b); err != nil {
		t.Fatal(err)
	}
	if err := warm(u.b); !errors.Is(err, sealer.ErrCannotOpen) {
		t.Errorf("an Organization whose keys were destroyed: %v, want ErrCannotOpen", err)
	}
}

// Forms or a unit that are not there, and a unit that has ended, are refused by every form, and none asks the key service.
func TestTheFormsRefuseNoUnitAndAUnitThatEnded(t *testing.T) {
	u, _ := newUnitsWorld(t, "ping")
	forms, _, asked := u.cold()
	var none *sealer.Units
	var ended *work.Unit
	if err := u.do(u.a, func(ctx context.Context, wu *work.Unit) error {
		ended = wu
		if err := none.WarmIn(ctx, wu); !errors.Is(err, sealer.ErrNotDeclared) {
			t.Errorf("WarmIn on nil forms: %v, want ErrNotDeclared", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	calls := map[string]func(wu *work.Unit) error{
		"WarmIn": func(wu *work.Unit) error { return forms.WarmIn(t.Context(), wu) },
		"SealIn": func(wu *work.Unit) error {
			_, err := forms.SealIn(t.Context(), wu, hookTable, hookColumn, uuid.New(), []byte("x"))
			return err
		},
		"OpenIn": func(wu *work.Unit) error {
			_, err := forms.OpenIn(t.Context(), wu, hookTable, hookColumn, uuid.New(), []byte("x"))
			return err
		},
	}
	for name, call := range calls {
		if err := call(nil); !errors.Is(err, sealer.ErrNotDeclared) {
			t.Errorf("%s with no unit: %v, want ErrNotDeclared", name, err)
		}
		if err := call(ended); err == nil || !errors.Is(err, ended.Err()) {
			t.Errorf("%s with a unit that ended: %v, want %v", name, err, ended.Err())
		}
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("a refused call asked the key service %d times", n)
	}
}

// A value longer than a column may hold is refused as that, and not as a fault of the key service.
func TestAValueTooLargeForAColumnIsRefused(t *testing.T) {
	u, forms := newUnitsWorld(t, "ping")
	err := u.do(u.a, func(ctx context.Context, wu *work.Unit) error {
		_, err := forms.SealIn(ctx, wu, hookTable, hookColumn, uuid.New(), make([]byte, crypt.MaxPlaintext+1))
		return err
	})
	if !errors.Is(err, sealer.ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}
