package api

import (
	"context"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// The door's own pin holds for a request that names no operation, as well: nothing is let through for want of a name.
func TestTheDoorRefusesAnInnerRequestThatNamesNoOperationOrAnother(t *testing.T) {
	p := &pipe{rt: &route{op: contract.Operation{ID: "listThings", Safety: contract.SafetyRead}}}
	for name, fact := range map[string]innerFact{"none": {}, "another": {operation: "createThing"}} {
		if !p.forbidden(context.WithValue(t.Context(), innerFactKey{}, fact)) {
			t.Errorf("a request that names %s was let through", name)
		}
	}
	if p.forbidden(context.WithValue(t.Context(), innerFactKey{}, innerFact{operation: "listThings"})) {
		t.Error("a request for the operation itself was refused")
	}
	if p.forbidden(t.Context()) {
		t.Error("a request that was not made by the endpoint was refused")
	}
}
