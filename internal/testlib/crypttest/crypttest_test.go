package crypttest_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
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
