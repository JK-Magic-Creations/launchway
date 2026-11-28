package main

import (
	"slices"
	"testing"
)

func TestParsePortSpec(t *testing.T) {
	for in, want := range map[string][2]int{"8080": {8080, 8080}, "9000:80": {9000, 80}} {
		l, r, err := parsePortSpec(in)
		if err != nil || l != want[0] || r != want[1] {
			t.Errorf("%s: %d %d %v", in, l, r, err)
		}
	}
	for _, bad := range []string{"", "0", "70000", "a", "1:2:3", "080", "-1", "80:"} {
		if _, _, err := parsePortSpec(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestSplitDashes(t *testing.T) {
	f, c := splitDashes([]string{"RUN", "DEP", "--pod", "p", "--", "ls", "-la", "--color"})
	if !slices.Equal(f, []string{"RUN", "DEP", "--pod", "p"}) || !slices.Equal(c, []string{"ls", "-la", "--color"}) {
		t.Fatalf("%v %v", f, c)
	}
	if f, c = splitDashes([]string{"a"}); len(f) != 1 || c != nil {
		t.Fatalf("%v %v", f, c)
	}
}

func TestPodsUsageErrors(t *testing.T) {
	cl := &client{}
	if err := cl.pods([]string{"shell"}); err == nil {
		t.Fatal("an unknown pods command was accepted")
	}
	if err := cl.pods([]string{"describe", "run_x", "dep_x"}); err == nil {
		t.Fatal("describe without a pod was accepted")
	}
	if err := cl.execSession("exec", []string{"run_x", "dep_x"}); err == nil {
		t.Fatal("exec without a pod was accepted")
	}
	if err := cl.portForward([]string{"run_x", "dep_x", "--pod", "p", "bad"}); err == nil {
		t.Fatal("a bad port was accepted")
	}
}
