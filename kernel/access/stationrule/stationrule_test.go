package stationrule_test

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationrule"
)

func TestAPoolNameAndALabelAreHeldToTheirPatterns(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n) }
	for _, c := range []struct {
		text        string
		pool, label bool
	}{
		{"linux", true, true},
		{"build-2", true, true},
		{long(stationrule.MaxPool), true, true},
		{long(stationrule.MaxPool + 1), false, true},
		{long(stationrule.MaxLabel), false, true},
		{long(stationrule.MaxLabel + 1), false, false},
		{"2build", false, true},
		{"os=linux", false, true},
		{"gpu.v_2", false, true},
		{"-a", false, false},
		{"Linux", false, false},
		{"a b", false, false},
		{"a\nb", false, false},
		{"", false, false},
	} {
		if got := stationrule.Pool(c.text); got != c.pool {
			t.Errorf("Pool(%q) = %t, want %t", c.text, got, c.pool)
		}
		if got := stationrule.Label(c.text); got != c.label {
			t.Errorf("Label(%q) = %t, want %t", c.text, got, c.label)
		}
	}
}

// A listing made of a source ends when any of its four parts changes, so each part must change the text and come back from it.
func TestASourceHoldsEachOfItsFourPartsApart(t *testing.T) {
	base := [4]string{"https://git.example.test/a.git", "repository-1", ".launchway/pipeline.yaml", "main"}
	source := func(p [4]string) string { return stationrule.Source(p[0], p[1], p[2], p[3]) }
	for i, name := range []string{"address", "repository", "path", "branch"} {
		changed := base
		changed[i] = ""
		if source(changed) == source(base) {
			t.Errorf("another %s gives the same source", name)
		}
		var got [4]string
		got[0], got[1], got[2], got[3] = stationrule.SourceParts(source(changed))
		if got != changed {
			t.Errorf("parts %q, want %q", got, changed)
		}
	}
	// What was never a source gives empty parts for what it does not hold.
	address, repository, path, branch := stationrule.SourceParts("only-an-address")
	if address != "only-an-address" || repository != "" || path != "" || branch != "" {
		t.Errorf("parts %q %q %q %q", address, repository, path, branch)
	}
}
