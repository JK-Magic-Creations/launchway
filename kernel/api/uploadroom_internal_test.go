package api

import (
	"errors"
	"testing"
	"time"
)

// The memory of uploads is bounded for the server and for each Organization: one Organization takes two uploads of 16 MiB, the
// server three, and room that is given back is taken again.
func TestTheRoomOfUploadsIsBoundedForTheServerAndForEachOrganization(t *testing.T) {
	r := newByteRoom()
	first := enterRoom(t, r, "a", true)
	enterRoom(t, r, "a", true)
	enterRoom(t, r, "a", false)
	enterRoom(t, r, "b", true)
	enterRoom(t, r, "c", false) // the server is full
	first()
	first() // given back once
	enterRoom(t, r, "c", true)
	enterRoom(t, r, "d", false)
}

// enterRoom asks for the room of one file of the largest size and checks whether it was given.
func enterRoom(t *testing.T, r *byteRoom, org string, want bool) func() {
	t.Helper()
	release, ok := r.enter(org, 16<<20)
	if ok != want {
		t.Errorf("an upload of %s: %v, want %v", org, ok, want)
	}
	return release
}

// The time of a slow file is bounded by the server: a module that asks for more is not registered.
func TestTheTimeOfASlowFileIsBoundedByTheServer(t *testing.T) {
	for _, within := range []time.Duration{0, -time.Second, maxSlowFileTime + time.Second} {
		if err := HandleOrgSlowFile[None](nil, "getIt", within, nil); !errors.Is(err, ErrRegistry) {
			t.Errorf("%s: %v", within, err)
		}
	}
}
