package admin_test

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// A word no Organization can hold is one that breaks the slug grammar or that the kernel reserves; any other word could be taken.
func TestAWordNoOrganizationCanHoldIsOneThatBreaksTheGrammarOrIsReserved(t *testing.T) {
	for word, want := range map[string]bool{"git": true, "ready": true, "v1": true, "Git": true, "a/b": true, "acme": false, "acme-co": false} {
		if got := admin.CannotBeSlug(word); got != want {
			t.Errorf("%q: %v, want %v", word, got, want)
		}
	}
}
