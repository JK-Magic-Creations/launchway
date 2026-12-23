package flight

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

// A Station that was killed in the middle of a step leaves the step's checkout. It need not get that step again, so the start
// removes it, and leaves what is not a workspace.
func TestTheStartRemovesTheCheckoutsAnEarlierRunLeft(t *testing.T) {
	r := newRig(t, nil, nil)
	left := filepath.Join(r.dirs.ws, uuid.NewString(), "src")
	other := filepath.Join(r.dirs.ws, "not-a-workspace")
	for _, dir := range []string{left, other} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(left, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.h.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(left)); !os.IsNotExist(err) {
		t.Errorf("the checkout stayed: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("what is not a workspace: %v", err)
	}
}
