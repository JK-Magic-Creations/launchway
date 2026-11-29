package pulls

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/forge/signing"
)

// A refusal to sign for another Organization is a decision, not a failure of the installation's key: it must not become
// the "last error from signing" that the merges of every Organization report.
func TestASigningRefusalForAnotherOrganizationIsNotTheServicesSignError(t *testing.T) {
	s := NewService(nil, nil, nil)
	t.Cleanup(s.Stop)
	last := func() string { v, _ := s.signErr.Load().(string); return v }
	s.noteSignError(nil)
	s.noteSignError(fmt.Errorf("wrapped: %w", signing.ErrNotInOrganization))
	if last() != "" {
		t.Errorf("a refusal for one Organization was kept as the service's error: %q", last())
	}
	s.noteSignError(errors.New("the key is gone"))
	s.noteSignError(signing.ErrNotInOrganization)
	if last() != "the key is gone" {
		t.Errorf("a refusal for one Organization replaced the real error: %q", last())
	}
}
