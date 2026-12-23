package api_test

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// The networks of one IPv6 /48 share a limit for requests of nobody known, several times an address's own, so one machine
// that holds a /48 is not 65,536 addresses; another /48, an IPv4 address and a network that used up only its own limit are
// not held up.
func TestOneSitesNetworksShareALimit(t *testing.T) {
	buckets := api.DefaultBuckets()
	w, _, _ := addressWorld(t, buckets)
	ask := func(address string) int { return w.from(address, "").Code }
	served := 0
	for i := range 2 * buckets.Site.Burst {
		if ask(fmt.Sprintf("[2001:db8:7:%x::1]:1", i)) != 429 {
			served++
		}
	}
	if served != buckets.Site.Burst {
		t.Errorf("%d served of one site at once, want %d", served, buckets.Site.Burst)
	}
	for _, other := range []string{"[2001:db8:8::1]:1", "192.0.2.1:1"} {
		if got := ask(other); got == 429 {
			t.Errorf("%s was held up: %d", other, got)
		}
	}
	health := func(address string) int {
		req := httptest.NewRequestWithContext(t.Context(), "GET", "/v1/health", nil)
		req.RemoteAddr = address
		rec := httptest.NewRecorder()
		w.srv.ServeHTTP(rec, req)
		return rec.Code
	}
	served = 0
	for range 3 * buckets.Site.Burst {
		if health("[2001:db8:9:1::1]:1") != 429 {
			served++
		}
	}
	if got := health("[2001:db8:9:2::1]:1"); served != buckets.Address.Burst || got == 429 {
		t.Errorf("one network used up its neighbour's: %d served of its own, its neighbour %d", served, got)
	}
}
