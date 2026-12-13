package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// fixedCaller is an authenticator that names every request with the same principal, whatever it is.
type fixedCaller struct{ who api.Principal }

func (f fixedCaller) Authenticate(context.Context, *http.Request) (api.Principal, error) {
	return f.who, nil
}

// The ledger names every caller by kind, way in and id (a principal with no id is no caller, and is refused as unauthenticated). An authenticator that hands over a principal the ledger cannot name has
// failed: the request is not served in a name nobody could read, and the caller is asked to try again.
func TestAPrincipalTheLedgerCannotNameIsNotServed(t *testing.T) {
	alice := pid("alice")
	cases := map[string]api.Principal{
		"no kind":         {ID: alice, Via: entry.ViaToken},
		"an unknown kind": {ID: alice, Kind: "robot", Via: entry.ViaToken},
		"the system":      {ID: alice, Kind: entry.ActorSystem, Via: entry.ViaToken},
		"no way in":       {ID: alice, Kind: entry.ActorPerson},
		"an unknown way":  {ID: alice, Kind: entry.ActorPerson, Via: "pigeon"},
	}
	for name, who := range cases {
		w := newWorld(t, options{tweak: func(_ *world, cfg *api.Config) { cfg.Authenticator = fixedCaller{who: who} }})
		got := w.do("POST", thingsPath, "alice", `{"name":"x"}`)
		if got.status != 503 || got.code(t) != "unavailable" {
			t.Errorf("%s: %d %s", name, got.status, got.body)
		}
		if n := w.things.created.Load(); n != 0 || len(w.rec.Entries()) != 0 {
			t.Errorf("%s: the handler ran %d times and %d entries were written", name, n, len(w.rec.Entries()))
		}
	}
	w := newWorld(t, options{tweak: func(_ *world, cfg *api.Config) {
		cfg.Authenticator = fixedCaller{who: api.Principal{ID: alice, Kind: entry.ActorPerson, Via: entry.ViaToken}}
	}})
	if got := w.do("POST", thingsPath, "alice", `{"name":"x"}`); got.status != 201 {
		t.Errorf("a principal the ledger can name: %d %s", got.status, got.body)
	}
}

// The stored answer of an idempotency key is the Organization's content: what the handler answered, and the fingerprint of the
// request, are sealed under the Organization's key, and no column holds them in the clear. The answer is still replayed whole.
func TestTheStoredAnswerOfAKeyIsSealed(t *testing.T) {
	const marker = "a-name-only-the-answer-holds"
	w := newWorld(t, options{markers: []string{marker}})
	first := w.do("POST", thingsPath, "alice", `{"name":"`+marker+`"}`, keyHeader, "key-sealed-1")
	again := w.do("POST", thingsPath, "alice", `{"name":"`+marker+`"}`, keyHeader, "key-sealed-1")
	if first.status != 201 || again.status != 201 || again.header.Get("Idempotency-Replayed") != "true" || string(again.body) != string(first.body) {
		t.Fatalf("first %d %s, again %d %s", first.status, first.body, again.status, again.body)
	}
	if first.header.Get("ETag") != again.header.Get("ETag") || first.header.Get("Location") != again.header.Get("Location") {
		t.Errorf("the replay lost a header: %v, %v", first.header, again.header)
	}
	// A different request with the same key is still told apart, though its fingerprint is sealed.
	if other := w.do("POST", thingsPath, "alice", `{"name":"another"}`, keyHeader, "key-sealed-1"); other.status != 422 || other.code(t) != "idempotency_key_reuse" {
		t.Errorf("a different request with the key: %d %s", other.status, other.body)
	}
}
