package eval

import "testing"

func TestCompareSemverEdgeCases(t *testing.T) {
	cases := []struct {
		a, b string
		cmp  int
		ok   bool
	}{
		{"1.2.3", "1.2.3", 0, true},
		{"1.2.3", "1.2.4", -1, true},
		{"1.10.0", "1.9.0", 1, true},
		{"2.0.0", "10.0.0", -1, true},
		{"v1.2.3", "1.2.3", 0, true},
		{"1.2.3+build.5", "1.2.3+other", 0, true},
		{"1.0.0-alpha", "1.0.0", -1, true},
		{"1.0.0", "1.0.0-alpha", 1, true},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1, true},
		{"1.0.0-alpha.1", "1.0.0-alpha.beta", -1, true},
		{"1.0.0-alpha.beta", "1.0.0-beta", -1, true},
		{"1.0.0-beta.2", "1.0.0-beta.11", -1, true},
		{"1.0.0-beta.11", "1.0.0-rc.1", -1, true},
		{"1.0.0-rc.1", "1.0.0-rc.1", 0, true},
		{"1.0.0-1", "1.0.0-alpha", -1, true},
		{"1.0.0-alpha", "1.0.0-1", 1, true},
		{"1.0.0-alpha", "1.0.0-beta", -1, true},
		{"1.0.0-beta", "1.0.0-alpha", 1, true},
		{"1.0.0-alpha.1", "1.0.0-alpha", 1, true},
		{"1.0.0-2", "1.0.0-10", -1, true},
		{"1.0.0-10", "1.0.0-2", 1, true},
		{"18446744073709551615.0.0", "18446744073709551614.0.0", 1, true},
		{"1.0.0-99999999999999999999", "1.0.0-1", 1, true}, // does not fit 64 bits: a word, which sorts after a number
		{"1.2", "1.2.3", 0, false},
		{"1.2.3.4", "1.2.3", 0, false},
		{"1.2.", "1.2.3", 0, false},
		{"1..3", "1.2.3", 0, false},
		{"01.2.3", "1.2.3", 0, false},
		{"1.2.3", "1.02.3", 0, false},
		{"1.2.3-", "1.2.3", 0, false},
		{"1.2.3.", "1.2.3", 0, false},
		{".1.2.3", "1.2.3", 0, false},
		{"1.0.0-01", "1.0.0-1", 0, true},
		{"1.2.3-a..b", "1.2.3", 0, false},
		{"1.2.3-.a", "1.2.3", 0, false},
		{"1.2.3-a.", "1.2.3", 0, false},
		{"latest", "1.2.3", 0, false},
		{"", "1.2.3", 0, false},
		{"1.2.x", "1.2.3", 0, false},
		{"-1.2.3", "1.2.3", 0, false},
		{"99999999999999999999.0.0", "1.2.3", 0, false},
		{"1.2.3", "v", 0, false},
	}
	for _, c := range cases {
		cmp, ok := CompareSemver(c.a, c.b)
		if ok != c.ok || cmp != c.cmp {
			t.Errorf("CompareSemver(%q, %q) = %d, %v; want %d, %v", c.a, c.b, cmp, ok, c.cmp, c.ok)
		}
		if c.ok && c.cmp != 0 {
			if back, ok := CompareSemver(c.b, c.a); !ok || back != -c.cmp {
				t.Errorf("CompareSemver is not antisymmetric for %q, %q: %d", c.a, c.b, back)
			}
		}
	}
}

func TestAVersionPastTheLengthBoundIsNotAVersion(t *testing.T) {
	long := "1.0.0-"
	for len(long) <= MaxVersionBytes {
		long += "a"
	}
	if _, ok := CompareSemver(long, "1.0.0"); ok {
		t.Errorf("a version of %d bytes was read", len(long))
	}
	if _, ok := CompareSemver(long[:MaxVersionBytes], "1.0.0"); !ok {
		t.Errorf("a version of exactly %d bytes was refused", MaxVersionBytes)
	}
}

func TestParseUintBounds(t *testing.T) {
	for s, want := range map[string]bool{"0": true, "18446744073709551615": true, "18446744073709551616": false, "": false, "1a": false, "-1": false} {
		if _, ok := parseUint(s); ok != want {
			t.Errorf("parseUint(%q) ok = %v, want %v", s, ok, want)
		}
	}
}
