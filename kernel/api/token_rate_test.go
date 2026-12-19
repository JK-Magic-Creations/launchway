package api_test

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/observe"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// tokenAuthn is a test authenticator for API tokens: "Authorization: Bearer <holder>:<token>" is the holder as the caller, by the token,
// whose id is made from the text after the colon; the text "session" there is the holder's browser session.
type tokenAuthn struct{}

func (tokenAuthn) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	text, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	holder, token, split := strings.Cut(text, ":")
	if !ok || !split {
		return api.Principal{}, api.ErrUnauthenticated
	}
	if token == "session" {
		return api.Principal{ID: pid(holder), Kind: entry.ActorPerson, Via: entry.ViaSession, TokenRef: uuid.NewSHA1(uuid.NameSpaceURL, []byte("test-session:"+holder))}, nil
	}
	return api.Principal{ID: pid(holder), Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.NewSHA1(uuid.NameSpaceURL, []byte("test-token:"+token))}, nil
}

// Each token has a bucket of its own, with the limits as they ship: the 121st request in a minute from one token is answered 429 with
// the headers of the limit (the holder's bucket does not answer first, since it is wider in what it earns), a second token of the same
// holder is not touched by it, and one token that loops far above its rate, second after second, spends nothing of its holder's
// allowance with the requests it is refused, so the holder's other token and their browser session are served all the while.
func TestEachTokenHasItsOwnRateBucket(t *testing.T) {
	w := newWorld(t, options{
		tweak:      func(_ *world, cfg *api.Config) { cfg.Authenticator = tokenAuthn{} },
		limiterFor: func(w *world) api.RateLimiter { return api.NewTokenBucket(w.clk, api.DefaultBuckets()) },
	})
	refused := 0
	for second := range 8 {
		for range 100 {
			if got := w.do("GET", whoamiPath, "alice:one", ""); got.status == 429 {
				refused++
				if got.code(t) != "rate_limited" || got.header.Get("Retry-After") == "" {
					t.Fatalf("a refusal in second %d: %s %v", second, got.body, got.header)
				}
			}
		}
		if second < 3 {
			// The first seconds are the token's burst, which is its holder's to spend; the others are served once it is spent.
			w.clk.Advance(time.Second)
			continue
		}
		for _, who := range []string{"alice:two", "alice:session"} {
			if got := w.do("GET", whoamiPath, who, ""); got.status != 200 {
				t.Fatalf("%s in second %d while another token of the holder loops: %d %s", who, second, got.status, got.body)
			}
		}
		w.clk.Advance(time.Second)
	}
	if refused < 400 {
		t.Fatalf("the looping token was refused %d times: its bucket did not answer", refused)
	}
	if got := w.do("GET", whoamiPath, "alice:one", ""); got.header.Get("RateLimit-Limit") != "120" {
		t.Errorf("the headers of the token's own limit: %v", got.header)
	}
}

// The server's own http.Server writes its complaints to the structured log, so a handler that hides a credential hides it from them
// too: a line it writes through the server's error log with a token in it shows none.
func TestTheHTTPServersOwnComplaintsGoThroughTheLogHandler(t *testing.T) {
	var out strings.Builder
	w := newWorld(t, options{tweak: func(_ *world, cfg *api.Config) {
		cfg.Logger = slog.New(observe.Scrub(slog.NewTextHandler(&out, nil)))
	}})
	w.srv.ErrorLogForTest().Printf("http: could not read from a connection that sent lwp_0123456789abcdefABCDEF")
	if got := out.String(); got == "" || strings.Contains(got, "0123456789") {
		t.Errorf("the server's complaint: %q", got)
	}
}
