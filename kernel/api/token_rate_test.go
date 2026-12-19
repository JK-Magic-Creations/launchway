package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// tokenAuthn is a test authenticator for API tokens: "Authorization: Bearer <holder>:<token>" is the holder as the caller, by the token,
// whose id is made from the text after the colon.
type tokenAuthn struct{}

func (tokenAuthn) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	text, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	holder, token, split := strings.Cut(text, ":")
	if !ok || !split {
		return api.Principal{}, api.ErrUnauthenticated
	}
	return api.Principal{ID: pid(holder), Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.NewSHA1(uuid.NameSpaceURL, []byte("test-token:"+token))}, nil
}

// Each token has a bucket of its own: the 121st request in a minute from one token is answered 429 with the headers of the limit, a
// second token of the same holder is not touched by it, and the holder's own bucket (made wide here, so that it is not the one that
// answers) is not what refused the first.
func TestEachTokenHasItsOwnRateBucket(t *testing.T) {
	w := newWorld(t, options{
		tweak: func(_ *world, cfg *api.Config) { cfg.Authenticator = tokenAuthn{} },
		limiterFor: func(w *world) api.RateLimiter {
			cfg := api.DefaultBuckets()
			cfg.Caller = api.Bucket{PerSecond: 1000, Burst: 1000}
			cfg.Organization = api.Bucket{PerSecond: 1000, Burst: 1000}
			return api.NewTokenBucket(w.clk, cfg)
		},
	})
	for i := range 120 {
		if got := w.do("GET", whoamiPath, "alice:one", ""); got.status != 200 {
			t.Fatalf("request %d of the first token: %d %s", i+1, got.status, got.body)
		}
	}
	got := w.do("GET", whoamiPath, "alice:one", "")
	if got.status != 429 || got.code(t) != "rate_limited" || got.header.Get("Retry-After") == "" || got.header.Get("RateLimit-Limit") != "120" {
		t.Fatalf("the 121st request of the first token: %d %s %v", got.status, got.body, got.header)
	}
	if got = w.do("GET", whoamiPath, "alice:two", ""); got.status != 200 {
		t.Errorf("another token of the same holder: %d %s", got.status, got.body)
	}
	w.clk.Advance(time.Second)
	if got = w.do("GET", whoamiPath, "alice:one", ""); got.status != 200 {
		t.Errorf("the first token a second later, when it has earned two more requests: %d %s", got.status, got.body)
	}
}
