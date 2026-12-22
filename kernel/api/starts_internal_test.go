package api

import "testing"

func TestTheCeremoniesOfASiteAndOfTheServerHaveLimits(t *testing.T) {
	if site, ok := siteOf("2001:db8:1:2::/64"); !ok || site != "2001:db8:1::/48" {
		t.Errorf("the site of a /64: %q %v", site, ok)
	}
	for _, not := range []string{"192.0.2.1", "unknown"} {
		if _, ok := siteOf(not); ok {
			t.Errorf("%s has no site", not)
		}
	}
	d := DefaultBuckets()
	// The most ceremonies that can be open: what one server can start in a ceremony's life.
	if open := float64(d.StartAll.Burst) + d.StartAll.PerSecond*300; open > 10000 {
		t.Errorf("%v ceremonies could be open at once", open)
	}
}
