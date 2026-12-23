package registry

import (
	"testing"

	"github.com/google/uuid"
)

// One credential has at most half of its Organization's room for manifests, so another of the same Organization still gets in,
// and no Organization or number of them takes more than there is.
func TestOneCredentialHasAtMostHalfOfItsOrganizationsRoomForManifests(t *testing.T) {
	r := newRoom()
	first, second := sender{"acme", uuid.New()}, sender{"acme", uuid.New()}
	enter := func(who sender, n int64, want bool) func() {
		t.Helper()
		return enterRoom(t, r, who, n, want)
	}
	leave := enterRoom(t, r, first, manifestRoomPerCredential, true)
	enter(first, 1, false)
	enter(second, manifestRoomPerCredential, true)
	enter(sender{"acme", uuid.New()}, 1, false)
	enter(sender{"globex", first.credential}, manifestRoomPerCredential, true)
	leave()
	enter(first, manifestRoomPerCredential, true)
}

// enterRoom asks for room for n and holds the answer to want.
func enterRoom(t *testing.T, r *room, who sender, n int64, want bool) func() {
	t.Helper()
	leave, ok := r.enter(who, n)
	if ok != want {
		t.Errorf("room for %d: %v, not %v", n, ok, want)
	}
	return leave
}
