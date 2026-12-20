package main

import (
	"errors"
	"testing"
)

// The readiness of Git over SSH reads the server's own state (proved in gitssh), and before the Git role has started the server there is
// nothing to read, which is not ready.
func TestTheSSHReadinessCheckIsNotReadyUntilTheServerStarted(t *testing.T) {
	r := &sshReadiness{}
	if err := r.check(t.Context()); !errors.Is(err, errSSHNotStarted) {
		t.Errorf("before the Git role started the server: %v, want errSSHNotStarted", err)
	}
	r.set(nil)
	if err := r.check(t.Context()); !errors.Is(err, errSSHNotStarted) {
		t.Errorf("a server that was not given: %v, want errSSHNotStarted", err)
	}
}
