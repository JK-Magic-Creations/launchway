package api_test

import (
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// The requests a token makes to move content are counted apart: they neither spend the limit of its other requests nor are
// held to it, and they have a limit of their own.
func TestTheTransfersOfATokenAreLimitedApartFromItsOtherRequests(t *testing.T) {
	cfg := api.DefaultBuckets()
	l := api.NewTokenBucket(clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), cfg)
	allowed := func(key api.RateKey, most int) (n int) {
		for range most {
			if l.Allow(t.Context(), key).Allowed {
				n++
			}
		}
		return n
	}
	transfer := api.RateKey{Token: "one", Transfer: true}
	if got := allowed(transfer, cfg.Transfer.Burst+10); got != cfg.Transfer.Burst {
		t.Errorf("transfers allowed at once: %d, want %d", got, cfg.Transfer.Burst)
	}
	if got := allowed(api.RateKey{Token: "one"}, cfg.Token.Burst+10); got != cfg.Token.Burst {
		t.Errorf("other requests allowed after the transfers: %d, want the whole %d", got, cfg.Token.Burst)
	}
	if got := allowed(api.RateKey{Token: "two", Transfer: true}, 1); got != 1 {
		t.Error("another token's transfers were held by the first's")
	}
}
