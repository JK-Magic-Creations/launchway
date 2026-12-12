package operate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

const (
	payloadMarker = "Zephyr-Payload-Marker-91"
	errorMarker   = "Zephyr-Error-Marker-17"
)

// What a job carries is the customer's content: the arguments and the text of an error are stored sealed under the Organization's
// key, the handler is given the arguments whole, and the operator's view of a failure reads the error back.
func TestTheArgumentsAndTheErrorOfAJobAreStoredSealedAndReadBack(t *testing.T) {
	var seen atomic.Value
	w := newWorld(t, func(w *world) {
		register(t, w, "carry", func(_ context.Context, _ tenancy.Tx, _ Lease, payload []byte) error {
			seen.Store(string(payload))
			return errors.New("could not use " + errorMarker)
		}, KindOptions{})
	}, nil)
	testlib.Guard(t, w.url, payloadMarker, errorMarker)
	a := w.org("sealed-a")
	w.enqueue(a, "carry", `{"secret":"`+payloadMarker+`"}`, MaxAttempts(1))
	if n := w.drain(w.q); n != 1 {
		t.Fatalf("ran %d jobs, want 1", n)
	}
	if got := fmt.Sprint(seen.Load()); !strings.Contains(got, payloadMarker) {
		t.Errorf("the handler was given %q", got)
	}
	st := w.stuck(a)
	if len(st) != 1 || !strings.Contains(st[0].Reason, errorMarker) {
		t.Errorf("the operator's view of the failure: %+v", st)
	}
}

// An Organization that was never given keys cannot enqueue: nothing is stored in the clear to make up for it.
func TestAnOrganizationWithoutKeysCannotEnqueue(t *testing.T) {
	w := newWorld(t, func(w *world) {
		register(t, w, "carry", func(context.Context, tenancy.Tx, Lease, []byte) error { return nil }, KindOptions{})
	}, nil)
	o, err := w.cell.Create(t.Context(), admin.CreateParams{Slug: "no-keys"})
	if err != nil {
		t.Fatal(err)
	}
	scope := admin.OrgScope(o)
	err = tenancy.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, eerr := w.q.Enqueue(ctx, tx, scope, "carry", nil)
		return eerr
	})
	if !errors.Is(err, crypt.ErrNoKey) {
		t.Errorf("enqueue without keys: %v", err)
	}
}
