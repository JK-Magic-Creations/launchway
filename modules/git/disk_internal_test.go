package git

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// A disk job that finds the module has no disk is told to try again, never a nil dereference.
func TestADiskJobWithNoDiskTriesAgainInsteadOfFailingOnNil(t *testing.T) {
	h, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{wantPresent, wantAbsent} {
		payload := []byte(`{"repository":"` + uuid.NewString() + `","wanted":"` + wanted + `"}`)
		if _, err = h.diskSync(t.Context(), work.Ref{}, payload); !errors.Is(err, ErrDiskNotReady) {
			t.Errorf("%s with no disk: %v, want ErrDiskNotReady", wanted, err)
		}
	}
	if _, err = h.reconcile(t.Context(), work.Ref{}, []byte(`{}`)); !errors.Is(err, ErrDiskNotReady) {
		t.Errorf("reconcile with no disk: %v, want ErrDiskNotReady", err)
	}
}
