package blob_test

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
)

// Every kind the platform keeps by default is customer content, and every one is sealed: a log carries what a customer's pipeline
// printed, so it is no less the customer's than a source tree.
func TestEveryDefaultKindIsCustomerContentAndSealed(t *testing.T) {
	kinds := blob.DefaultKinds()
	if len(kinds) != 6 {
		t.Fatalf("%d default kinds, want the six the platform keeps", len(kinds))
	}
	for _, d := range kinds {
		if d.Class != blob.ClassCustomerContent || !d.Encrypted {
			t.Errorf("%s is %s, sealed %v", d.Kind, d.Class, d.Encrypted)
		}
	}
}
