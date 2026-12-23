package deal

import (
	"fmt"
	"slices"
	"testing"
)

// numbers are the same mixed numbers in every run of the test (the multiplier and the addend are Knuth's for 64 bits).
type numbers uint64

func (n *numbers) below(limit int) int {
	*n = *n*6364136223846793005 + 1442695040888963407
	return int(uint32(*n>>33)) % limit
}

func timed(ms ...int64) []Item {
	out := make([]Item, 0, len(ms))
	for i, m := range ms {
		out = append(out, Item{Name: fmt.Sprintf("p%02d", i), Ms: m, Known: m >= 0})
	}
	return out
}

func TestTheLongestItemsAreDealtFirst(t *testing.T) {
	parts, byTime := Deal(timed(10, 90, 50, 40, 30, 20), 3)
	if got := fmt.Sprint(parts, byTime); got != "[{[p01] 90} {[p00 p02 p05] 80} {[p03 p04] 70}] true" {
		t.Errorf("dealt %s", got)
	}
}

// Every item is in exactly one part, whatever the number of items and parts, and the order of the list changes nothing.
func TestNoItemIsLostOrDealtTwice(t *testing.T) {
	r := numbers(1)
	for range 300 {
		items := make([]Item, r.below(60))
		for i := range items {
			items[i] = Item{Name: fmt.Sprintf("i%03d", i), Ms: int64(r.below(5000)), Known: r.below(3) > 0}
		}
		n := 1 + r.below(12)
		parts, _ := Deal(items, n)
		var got []string
		for _, p := range parts {
			got = append(got, p.Items...)
		}
		slices.Sort(got)
		want := make([]string, 0, len(items))
		for _, i := range items {
			want = append(want, i.Name)
		}
		if len(parts) != n || !slices.Equal(got, want) {
			t.Fatalf("%d parts hold %v, want %v", len(parts), got, want)
		}
		for a := range items {
			b := r.below(len(items))
			items[a], items[b] = items[b], items[a]
		}
		if again, _ := Deal(items, n); fmt.Sprint(again) != fmt.Sprint(parts) {
			t.Fatalf("another order of the list deals %v, not %v", again, parts)
		}
	}
}

// The longest part is within a third of the best division, which is never shorter than the average part or the longest item.
func TestThePartsAreAboutAsLong(t *testing.T) {
	r := numbers(3)
	for range 200 {
		items := make([]Item, 40)
		var sum, longest int64
		for i := range items {
			items[i] = Item{Name: fmt.Sprintf("i%03d", i), Ms: 1 + int64(r.below(1000)), Known: true}
			sum, longest = sum+items[i].Ms, max(longest, items[i].Ms)
		}
		parts, _ := Deal(items, 6)
		best := max(sum/6, longest)
		if got := slices.MaxFunc(parts, func(a, b Part) int { return int(a.ExpectedMs - b.ExpectedMs) }).ExpectedMs; got > best+best/3+longest {
			t.Fatalf("the longest part takes %d, and the best is at least %d", got, best)
		}
	}
}

func TestAnItemNobodyTimedCountsAsTheAverage(t *testing.T) {
	got, known := Estimate(timed(100, -1, 300, 0))
	if fmt.Sprint(got) != "[{p00 100 true} {p01 133 false} {p02 300 true} {p03 1 true}]" || !known {
		t.Errorf("estimated %v %v", got, known)
	}
}

func TestWithNoTimesTheItemsAreDealtEvenlyByName(t *testing.T) {
	parts, byTime := Deal(timed(-1, -1, -1, -1, -1), 2)
	if got := fmt.Sprint(parts, byTime); got != "[{[p00 p02 p04] 0} {[p01 p03] 0}] false" {
		t.Errorf("dealt %s", got)
	}
}

func TestTheTimeDecidesHowManyParts(t *testing.T) {
	for name, c := range map[string]struct {
		items []Item
		limit int64
		most  int
		want  int
	}{
		"exactly":            {timed(60, 60, 60), 60, 9, 3},
		"a little more":      {timed(60, 60, 61), 60, 9, 3},
		"rounded up":         {timed(60, 60, 1, 1), 60, 9, 3},
		"at most":            {timed(60, 60, 60, 60), 60, 2, 2},
		"no more than items": {timed(600, 600), 60, 9, 2},
		"short":              {timed(1, 1), 60, 9, 1},
		"nothing to do":      {nil, 60, 9, 9},
		"never timed":        {timed(-1, -1), 60, 9, 9},
	} {
		if got := Parts(c.items, c.limit, c.most); got != c.want {
			t.Errorf("%s: %d parts, want %d", name, got, c.want)
		}
	}
}
