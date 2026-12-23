// Package deal divides the items of a step among its parts, so that the parts take about as long as each other.
package deal

import (
	"cmp"
	"slices"
)

// Item is one thing to do, and how long it took in the runs before. Known is false for one that no run has timed.
type Item struct {
	Name  string
	Ms    int64
	Known bool
}

// Part is what one part does: its items by name, and how long they should take together, 0 when no item was ever timed.
type Part struct {
	Items      []string `json:"items"`
	ExpectedMs int64    `json:"expected_ms"`
}

// Estimate gives each item nobody has timed the average of the others. known is false when none was timed: the items then all count the same.
func Estimate(items []Item) (out []Item, known bool) {
	var sum, timed int64
	for _, t := range items {
		if t.Known {
			sum += max(t.Ms, 0)
			timed++
		}
	}
	average := int64(1)
	if timed > 0 {
		average = max(sum/timed, 1)
	}
	out = slices.Clone(items)
	for i := range out {
		if !out[i].Known {
			out[i].Ms = average
		}
		out[i].Ms = max(out[i].Ms, 1) // so that items which take no time are spread as well
	}
	return out, timed > 0
}

// Parts says how many parts let the items end within limitMs: enough for their time together, never more than there are items or than most, and
// one at least. It is most when no item was ever timed.
func Parts(items []Item, limitMs int64, most int) int {
	estimated, known := Estimate(items)
	if !known {
		return most
	}
	var sum int64
	for _, t := range estimated {
		sum += t.Ms
	}
	limitMs = max(limitMs, 1)
	return int(max(min((sum+limitMs-1)/limitMs, int64(len(items)), int64(most)), 1))
}

// Deal puts every item in exactly one of n parts: the longest first, each to the part with the least to do so far, which leaves the longest part
// within a third of the best there is. The same items give the same parts, whatever order they come in. byTime is false when no item was ever
// timed: the items are then dealt evenly, in the order of their names.
func Deal(items []Item, n int) (parts []Part, byTime bool) {
	estimated, known := Estimate(items)
	slices.SortFunc(estimated, func(a, b Item) int { return cmp.Or(cmp.Compare(b.Ms, a.Ms), cmp.Compare(a.Name, b.Name)) })
	parts = make([]Part, max(n, 1))
	for i := range parts {
		parts[i].Items = []string{}
	}
	for _, t := range estimated {
		least := 0
		for i := range parts {
			if parts[i].ExpectedMs < parts[least].ExpectedMs {
				least = i
			}
		}
		parts[least].Items, parts[least].ExpectedMs = append(parts[least].Items, t.Name), parts[least].ExpectedMs+t.Ms
	}
	for i := range parts {
		slices.Sort(parts[i].Items)
		if !known {
			parts[i].ExpectedMs = 0
		}
	}
	return parts, known
}
