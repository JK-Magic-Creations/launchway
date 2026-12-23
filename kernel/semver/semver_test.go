package semver_test

import (
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/semver"
)

func TestVersionsAreOrderedAsTheSpecificationOrdersThem(t *testing.T) {
	ordered := []string{"1.0.0-1", "1.0.0-2", "1.0.0-10", "1.0.0-99999999999999999999", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta",
		"1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "v1.0.0", "1.9.0", "1.10.0", "2.0.0"}
	for i := 1; i < len(ordered); i++ {
		a, errA := semver.Parse(ordered[i-1])
		b, errB := semver.Parse(ordered[i])
		if errA != nil || errB != nil || a.Compare(b) != -1 || b.Compare(a) != 1 || a.Compare(a) != 0 {
			t.Errorf("%s before %s: %d %v %v", ordered[i-1], ordered[i], a.Compare(b), errA, errB)
		}
	}
}

func TestWhatIsNotAVersion(t *testing.T) {
	for _, bad := range []string{"", "v", "1.2", "1.2.3.4", "1.2.", "1..3", "01.2.3", "-1.2.3", "1.2.x", "1.2.3-", "1.2.3+", "1.0.0-01", "1.0.0-a..b", "1.0.0-.a", "1.0.0+a_b"} {
		if _, err := semver.Parse(bad); !errors.Is(err, semver.ErrNotVersion) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := semver.Parse("99999999999999999999.0.0"); !errors.Is(err, semver.ErrTooLarge) {
		t.Errorf("a number past 63 bits: %v", err)
	}
	if v, err := semver.Parse("v1.2.3-rc.1+b-5.007"); err != nil || v != (semver.Version{Major: 1, Minor: 2, Patch: 3, Pre: "rc.1", Build: "b-5.007"}) {
		t.Errorf("parts: %+v %v", v, err)
	}
}
