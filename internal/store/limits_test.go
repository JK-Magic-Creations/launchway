package store

import "testing"

func TestFairShareGivesEachOrganizationItsWeightAndLeavesNothingIdle(t *testing.T) {
	d := func(b string, w, want, ceil int) Demand {
		return Demand{Base: BaseID(b), Weight: w, Wanted: want, Ceiling: ceil}
	}
	for _, c := range []struct {
		name  string
		slots int
		in    []Demand
		want  map[BaseID]int
	}{
		{"one at a hundred times its limit leaves the other its share", 10, []Demand{d("a", 1, 1000, 0), d("b", 1, 5, 0)}, map[BaseID]int{"a": 5, "b": 5}},
		{"weights", 8, []Demand{d("a", 1, 100, 0), d("b", 3, 100, 0)}, map[BaseID]int{"a": 2, "b": 6}},
		{"places an Organization cannot use go to the others", 8, []Demand{d("a", 1, 100, 0), d("b", 3, 2, 0)}, map[BaseID]int{"a": 6, "b": 2}},
		{"a ceiling is a ceiling", 10, []Demand{d("a", 1, 100, 3), d("b", 1, 100, 0)}, map[BaseID]int{"a": 3, "b": 7}},
		{"nothing wanted, nothing given", 4, []Demand{d("a", 1, 0, 0)}, map[BaseID]int{}},
		{"the remainder goes to the heavier, the same every time", 3, []Demand{d("a", 1, 9, 0), d("b", 2, 9, 0)}, map[BaseID]int{"a": 1, "b": 2}},
		{"more places than wanted", 10, []Demand{d("a", 1, 2, 0), d("b", 1, 3, 0)}, map[BaseID]int{"a": 2, "b": 3}},
	} {
		got := FairShare(c.slots, c.in)
		total := 0
		for b, n := range c.want {
			if got[b] != n {
				t.Errorf("%s: %s gets %d, want %d (%v)", c.name, b, got[b], n, got)
			}
			total += n
		}
		sum := 0
		for _, n := range got {
			sum += n
		}
		if sum != total {
			t.Errorf("%s: %d places given, want %d", c.name, sum, total)
		}
	}
}
