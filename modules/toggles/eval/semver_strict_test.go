package eval

import "testing"

// A version is read as the specification writes it: a pre-release number has no leading zero, and a pre-release or build part holds
// only letters, digits and dashes, none empty.
func TestAVersionTheSpecificationRefusesIsNotAVersion(t *testing.T) {
	for _, bad := range []string{"1.0.0-01", "1.0.0-a_b", "1.0.0+", "1.0.0+a..b", "1.0.0+a_b"} {
		if _, ok := CompareSemver(bad, "1.0.0"); ok {
			t.Errorf("%q was read as a version", bad)
		}
	}
}
