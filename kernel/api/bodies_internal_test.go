package api

import (
	"fmt"
	"testing"
)

// A full pool takes every newcomer in and drops the longest waiting of whoever holds most: an address over its share loses its
// own, a site over its share its own, and a full pool the site with most. What one holder does never costs a newcomer.
func TestAFullPoolOfBodiesDropsTheOldestOfWhoeverHoldsMost(t *testing.T) {
	b := newBodyPool(6, 3, 4)
	var dropped []string
	enter := func(name, address string) func() {
		return b.enter(address, func() { dropped = append(dropped, name) })
	}
	want := func(names ...string) {
		t.Helper()
		if fmt.Sprint(dropped) != fmt.Sprint(names) {
			t.Fatalf("dropped %v, want %v", dropped, names)
		}
		dropped = nil
	}
	first := enter("a1", "192.0.2.1")
	enter("a2", "192.0.2.1")
	enter("a3", "192.0.2.1")
	want()
	enter("a4", "192.0.2.1")
	want("a1")
	first()
	first()
	enter("s1", "2001:db8:1:1::/64")
	enter("s2", "2001:db8:1:2::/64")
	enter("s3", "2001:db8:1:3::/64")
	want()
	// The pool is full (three of an address, three of a site): a stranger still comes in.
	enter("b1", "198.51.100.1")
	if len(dropped) != 1 || (dropped[0] != "a2" && dropped[0] != "s1") {
		t.Fatalf("dropped %v, want the oldest of one that holds most", dropped)
	}
	dropped = nil
	fresh := newBodyPool(100, 100, 2)
	fresh.enter("2001:db8:2:1::/64", func() { dropped = append(dropped, "t1") })
	fresh.enter("2001:db8:2:2::/64", func() { dropped = append(dropped, "t2") })
	fresh.enter("2001:db8:2:3::/64", func() { dropped = append(dropped, "t3") })
	want("t1")
}
