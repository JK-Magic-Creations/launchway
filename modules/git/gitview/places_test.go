package gitview_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// A place that frees goes to the Organizations in the order in which they asked while there was none, so that those that ask again
// at once do not keep the places among themselves; a turn that is not asked for again lapses.
func TestPlacesAreGivenInTurn(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_800_000_000, 0))
	places := gitview.NewPlaces(2, 1, clk)
	one, two, third := uuid.New(), uuid.New(), uuid.New()
	take := func(what string, org uuid.UUID, want bool) func() {
		t.Helper()
		return takePlace(t, places, what, org, want)
	}
	first := takePlace(t, places, "a place is free", one, true)
	second := take("and another", two, true)
	take("a third while both are taken", third, false)
	take("one that holds its place asks for more", one, false)
	first()
	first()
	take("the first again while the third waits", one, false)
	take("the one that waited", third, true)()
	second()
	take("then the one that asked after it", one, true)()

	keep := take("both are taken again", one, true)
	other := take("by two", two, true)
	take("the third waits", third, false)
	other()
	clk.Advance(gitview.TurnKept + time.Second)
	take("a turn that was not asked for again lapses", two, true)()
	keep()
}

// takePlace asks for a place for the Organization and holds the answer to want.
func takePlace(t *testing.T, places *gitview.Places, what string, org uuid.UUID, want bool) func() {
	t.Helper()
	leave, ok := places.Enter(org)
	if ok != want {
		t.Errorf("%s: %v, want %v", what, ok, want)
	}
	return leave
}
