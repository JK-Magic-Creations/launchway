package api

import "testing"

// The memory of uploads is bounded for the server and for each Organization: one Organization takes two uploads of 16 MiB, the
// server three, and room that is given back is taken again.
func TestTheRoomOfUploadsIsBoundedForTheServerAndForEachOrganization(t *testing.T) {
	const file = 16 << 20
	r := newByteRoom()
	enter := func(org string, want bool) func() {
		t.Helper()
		release, ok := r.enter(org, file)
		if ok != want {
			t.Fatalf("an upload of %s: %v, want %v", org, ok, want)
		}
		return release
	}
	first := enter("a", true)
	enter("a", true)
	enter("a", false)
	enter("b", true)
	enter("c", false) // the server is full
	first()
	first() // given back once
	enter("c", true)
	enter("d", false)
}
