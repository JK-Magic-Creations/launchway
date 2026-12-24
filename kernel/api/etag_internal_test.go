package api

import "testing"

func TestAnETagNamesAVersionWhetherItIsStrongOrWeak(t *testing.T) {
	const current = `"abc"`
	for header, want := range map[string]bool{
		`"abc"`:            true,
		`W/"abc"`:          true,
		`"abd"`:            false,
		`W/"abd"`:          false,
		`"old", "abc"`:     true,
		`"old", W/"abc"`:   true,
		`"old", W/"older"`: false,
		`*`:                true,
		``:                 false,
		`abc`:              false,
		`W/`:               false,
		`w/"abc"`:          false,
		`W/W/"abc"`:        false,
		`"abc`:             false,
	} {
		if got := matchesETag(header, current); got != want {
			t.Errorf("%q against %q: %v, want %v", header, current, got, want)
		}
	}
}
