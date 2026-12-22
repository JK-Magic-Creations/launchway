package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// A call says whether its caller may go on by asking the Authorizer again, for the same caller and the right that let them in. One that
// rests on no right, as of a repository anyone may read, has nothing to ask.
func TestATransportCallAsksAgainWhetherItsCallerMayGoOn(t *testing.T) {
	w := newTransportWorld(t)
	principal := api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.New()}
	var call api.TransportCall
	member, signIns := true, 0
	cfg := w.config(transportBackendFunc(func(_ http.ResponseWriter, _ *http.Request, c api.TransportCall) { call = c.Resolve(t.Context()) }))
	cfg.Authenticator = transportAuthnFunc(func(context.Context, string) (api.Principal, error) {
		signIns++
		return principal, nil
	})
	cfg.Authorizer = transportAuthzFunc(func(_ context.Context, req api.AuthzRequest) error {
		if !member || req.Principal != principal || req.Permission != "git.read" || req.Organization.ID() != w.scope.Organization().ID() {
			return api.ErrDenied
		}
		return nil
	})
	cfg.Decide = func(context.Context, *work.Unit, string, string, func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
		return uuid.New(), 1, true, nil
	}
	handler, err := api.NewTransport(cfg)
	if err != nil {
		t.Fatal(err)
	}
	fetch := func() {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/git/acme/open.git/info/refs?service=git-upload-pack", nil))
	}
	fetch()
	if call.Still == nil {
		t.Fatal("the call of a member has nothing to ask")
	}
	if err = call.Still(t.Context()); err != nil {
		t.Errorf("a member may not go on: %v", err)
	}
	member = false
	if err = call.Still(t.Context()); !errors.Is(err, api.ErrDenied) {
		t.Errorf("who is no member any more may go on: %v", err)
	}
	if signIns != 1 {
		t.Errorf("the credential was read %d times, want once: asking again must spend nothing of the caller's limit", signIns)
	}
	if fetch(); !call.Allowed || call.Still != nil {
		t.Errorf("a fetch that rests on no right: allowed %v, asks again %v", call.Allowed, call.Still != nil)
	}
}
