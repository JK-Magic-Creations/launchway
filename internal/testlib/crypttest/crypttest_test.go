package crypttest_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/sealer"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// A service made here, and an Organization provisioned with it, seal and open a value; the envelope the helper builds has the shape
// of a sealed value and opens under no key.
func TestTheHelpersMakeAServiceThatSealsAndAnEnvelopeThatDoesNotOpen(t *testing.T) {
	keys := crypttest.New(t)
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{keys.Participant()}})
	scope := wall.NewOrganization(t, cell, "org-a")
	crypttest.Provision(t, keys, scope)
	col, err := crypt.SealedColumn("kernel.things", "body_sealed")
	if err != nil {
		t.Fatal(err)
	}
	row := uuid.New()
	err = tenancy.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		sealed, serr := keys.Seal(ctx, tx, scope, col, row, []byte("plain"))
		if serr != nil {
			return serr
		}
		got, oerr := keys.Open(ctx, tx, scope, col, row, sealed)
		if oerr != nil || !bytes.Equal(got, []byte("plain")) {
			t.Errorf("open: %q, %v", got, oerr)
		}
		if _, oerr = keys.Open(ctx, tx, scope, col, row, crypttest.Envelope()); oerr == nil {
			t.Error("the helper's envelope opened")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if e := crypttest.Envelope(); e.Len() != crypt.MinSealedBytes {
		t.Fatalf("envelope of %d bytes", e.Len())
	}
}

// The provider of a held key service calls the hook of the test before each call, and the keys in memory are read again once the clock of
// the service has moved past their time to live.
func TestAHeldKeyServiceCallsItsHookForEveryCallToTheProviderAndTheCacheExpiresWithItsClock(t *testing.T) {
	calls := 0
	keys, clk := crypttest.NewHeld(t, func(context.Context) { calls++ })
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{keys.Participant()}})
	scope := wall.NewOrganization(t, cell, "org-held")
	crypttest.Provision(t, keys, scope)
	if calls == 0 {
		t.Fatal("the provision made no call to the provider")
	}
	warm := func() {
		if err := keys.Warm(t.Context(), scope); err != nil {
			t.Fatal(err)
		}
	}
	warm()
	before := calls
	warm()
	if calls != before {
		t.Errorf("keys that are in memory were read again: %d calls, had %d", calls, before)
	}
	clk.Advance(crypttest.CacheTTL)
	warm()
	if calls == before {
		t.Error("keys older than their time to live were not read again")
	}
}

// The sealer a module's tests are given seals the columns it declared, in the module's own schema, and no other.
func TestTheSealerOfAModulesTestsSealsOnlyWhatWasDeclared(t *testing.T) {
	keys := crypttest.New(t)
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{keys.Participant()}})
	scope := wall.NewOrganization(t, cell, "org-units")
	crypttest.Provision(t, keys, scope)
	units := crypttest.Sealer(t, keys, [2]string{"ping.things", "body_sealed"})
	checked := worktest.Units{Module: "ping", Recorder: &recordtest.MemoryRecorder{}, Checker: wall.Checker(t, cell)}
	row := uuid.New()
	err := checked.Do(actortest.User(t.Context(), uuid.New(), uuid.New()), scope, false, func(ctx context.Context, u *work.Unit) error {
		sealed, err := units.SealIn(ctx, u, "ping.things", "body_sealed", row, []byte("plain"))
		if err != nil {
			return err
		}
		if got, oerr := units.OpenIn(ctx, u, "ping.things", "body_sealed", row, sealed); oerr != nil || !bytes.Equal(got, []byte("plain")) {
			t.Errorf("open: %q, %v", got, oerr)
		}
		if _, serr := units.SealIn(ctx, u, "ping.things", "other_sealed", row, []byte("plain")); !errors.Is(serr, sealer.ErrNotDeclared) {
			t.Errorf("a column that was not declared: %v", serr)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
