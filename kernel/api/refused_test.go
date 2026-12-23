package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// signing takes alice, and every name that starts with "forged-", for one who signs each request afresh, as a Station does.
type signing struct{ api.Authenticator }

func (signing) Signer(r *http.Request) (string, bool) {
	name := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	return name, name == "alice" || strings.HasPrefix(name, "forged-")
}

// The credentials an address had refused do not stop one that signs its requests. Forged signatures under ever new names are
// bounded by their own count, which does not stop a signer lately accepted.
func TestRefusedCredentialsOfAnAddressDoNotStopASignedRequest(t *testing.T) {
	buckets := api.BucketConfig{Caller: generous(), Organization: generous(), Address: generous(), AuthFailure: api.Bucket{PerSecond: 1, Burst: 2}, AuthFailureAddress: api.Bucket{PerSecond: 1, Burst: 3}, MaxKeys: 100}
	w := newWorld(t, options{tweak: func(w *world, cfg *api.Config) {
		cfg.Limiter = api.NewTokenBucket(w.clk, buckets)
		cfg.Authenticator = signing{cfg.Authenticator}
	}})
	for _, guess := range []string{"guess-a", "guess-b", "guess-c"} {
		w.from("192.0.2.1:1", guess)
	}
	if got := w.from("192.0.2.1:2", "bob"); got.Code != 429 {
		t.Fatalf("a token not seen lately, from an address with that many refused: %d", got.Code)
	}
	if got := w.from("192.0.2.1:3", "alice"); got.Code != 200 {
		t.Errorf("a signed request from that address: %d", got.Code)
	}
	for _, forged := range []string{"forged-a", "forged-b", "forged-c"} {
		w.from("192.0.2.1:4", forged)
	}
	if got := w.from("192.0.2.1:5", "forged-d"); got.Code != 429 {
		t.Errorf("a fourth forged signer from that address: %d", got.Code)
	}
	if got := w.from("192.0.2.1:6", "alice"); got.Code != 200 {
		t.Errorf("a signer lately accepted, after the forged ones: %d", got.Code)
	}
}

// Nor do they stop a step of a passkey ceremony, which is held to the ceremonies that failed.
func TestRefusedCredentialsOfAnAddressDoNotStopACeremony(t *testing.T) {
	w, _, _ := gateWorld(t, func(w *world) api.RateLimiter {
		b := api.DefaultBuckets()
		b.AuthFailureAddress = api.Bucket{PerSecond: 1, Burst: 3}
		return api.NewTokenBucket(w.clk, b)
	})
	for _, guess := range []string{"guess-a", "guess-b", "guess-c", "guess-d"} {
		w.do("DELETE", "/v1/test-access/danger", guess, "")
	}
	if got := signIn(w, "__Host-test-ceremony=ok", "good"); got.status != 204 {
		t.Errorf("a ceremony from an address that had other credentials refused: %d %s", got.status, got.body)
	}
}

// A signer's own count is the larger one: forged signatures in its name do not stop it as soon as a client's bad token stops that client.
func TestForgedSignaturesInASignersNameDoNotStopItAtTheSmallLimit(t *testing.T) {
	buckets := api.BucketConfig{Caller: generous(), Organization: generous(), Address: generous(), AuthFailure: api.Bucket{PerSecond: 1, Burst: 2}, AuthFailureAddress: api.Bucket{PerSecond: 1, Burst: 20}, MaxKeys: 100}
	w := newWorld(t, options{tweak: func(w *world, cfg *api.Config) {
		cfg.Limiter = api.NewTokenBucket(w.clk, buckets)
		cfg.Authenticator = signing{cfg.Authenticator}
	}})
	for range 5 {
		w.from("192.0.2.1:1", "forged-alice")
	}
	if got := w.from("192.0.2.1:2", "forged-alice"); got.Code != 401 {
		t.Errorf("a signer refused five times at the address: %d", got.Code)
	}
}
