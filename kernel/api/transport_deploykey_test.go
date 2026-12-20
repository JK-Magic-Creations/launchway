package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// A deploy key reaches the repositories it names and no other: every other repository, a public one too, and a push to it, is answered as
// a repository that is not there, and a push to a repository it names is the Authorizer's to decide.
func TestADeployKeyReachesOnlyTheRepositoriesItNamesAtTheTransportDoor(t *testing.T) {
	w := newTransportWorld(t)
	named, other, public := uuid.New(), uuid.New(), uuid.New()
	ids := map[string]uuid.UUID{"named": named, "other": other, "public": public}
	key := api.Principal{ID: uuid.New(), Kind: entry.ActorDeployKey, Via: entry.ViaToken, Organization: w.scope.Organization().ID().String(), Repositories: &api.RepositoryScope{IDs: []uuid.UUID{named}}}
	key.TokenRef = key.ID
	for name, c := range map[string]struct {
		repo, operation string
		allowed, denied bool
	}{
		"fetch of a named repository":     {"named", "git-upload-pack", true, false},
		"fetch of another repository":     {"other", "git-upload-pack", false, false},
		"fetch of a public one not named": {"public", "git-upload-pack", false, false},
		"push to a named repository":      {"named", "git-receive-pack", true, false},
		"push to another repository":      {"other", "git-receive-pack", false, false},
		"push to a public one not named":  {"public", "git-receive-pack", false, false},
		"a repository that is not there":  {"nothing", "git-upload-pack", false, false},
	} {
		var got api.TransportCall
		backend := transportBackendFunc(func(out http.ResponseWriter, _ *http.Request, call api.TransportCall) {
			got = call.Resolve(t.Context())
			out.WriteHeader(http.StatusOK)
		})
		cfg := w.config(backend)
		cfg.PushEnabled = true
		cfg.Authenticator = transportAuthnFunc(func(context.Context, string) (api.Principal, error) { return key, nil })
		cfg.Authorizer = transportAuthzFunc(func(context.Context, api.AuthzRequest) error { return nil })
		cfg.Decide = func(ctx context.Context, _ *work.Unit, repo, operation string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
			id, ok := ids[repo]
			if !ok {
				return uuid.Nil, 0, false, nil
			}
			if repo == "public" {
				return id, 1, true, nil
			}
			// What the module does for a caller that holds the right on a private repository.
			permission := "git.read"
			if operation == api.TransportReceive {
				permission = "git.push"
			}
			return id, 1, authorize(ctx, permission) == nil, nil
		}
		handler, err := api.NewTransport(cfg)
		if err != nil {
			t.Fatal(err)
		}
		method, path := http.MethodGet, "/git/acme/"+c.repo+".git/info/refs?service="+c.operation
		if c.operation == "git-receive-pack" {
			method, path = http.MethodPost, "/git/acme/"+c.repo+".git/git-receive-pack"
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequestWithContext(t.Context(), method, path, nil))
		if got.Allowed != c.allowed || got.Denied != c.denied || !c.allowed && got.Repository != uuid.Nil && got.Repository != uuid.NameSpaceOID {
			t.Errorf("%s: allowed %v denied %v repository %v", name, got.Allowed, got.Denied, got.Repository)
		}
	}
}

// A deploy key in an Organization it was not made for has the empty set: a public repository there is answered as a missing one, not
// served as it would be to the anonymous caller.
func TestADeployKeyOfAnotherOrganizationIsNotTheAnonymousCaller(t *testing.T) {
	w := newTransportWorld(t)
	public := uuid.New()
	key := api.Principal{ID: uuid.New(), Kind: entry.ActorDeployKey, Via: entry.ViaToken, Organization: w.scope.Organization().ID().String(), Repositories: &api.RepositoryScope{}}
	key.TokenRef = key.ID
	for name, who := range map[string]api.Principal{"a deploy key with no repository here": key, "no one": {}} {
		var got api.TransportCall
		cfg := w.config(transportBackendFunc(func(out http.ResponseWriter, _ *http.Request, call api.TransportCall) {
			got = call.Resolve(t.Context())
			out.WriteHeader(http.StatusOK)
		}))
		cfg.Authenticator = transportAuthnFunc(func(context.Context, string) (api.Principal, error) { return who, nil })
		cfg.Authorizer = transportAuthzFunc(func(context.Context, api.AuthzRequest) error { return api.ErrDenied })
		cfg.Decide = func(context.Context, *work.Unit, string, string, func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
			return public, 1, true, nil // a public repository: allowed to anyone
		}
		handler, err := api.NewTransport(cfg)
		if err != nil {
			t.Fatal(err)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/git/acme/open.git/info/refs?service=git-upload-pack", nil))
		want := name == "no one" // the anonymous caller reads a public repository; a deploy key with no repository here does not
		if got.Allowed != want {
			t.Errorf("%s: allowed %v, want %v", name, got.Allowed, want)
		}
	}
}
