package main

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// withTokens is the authenticator and authorizer of these tests: the real identity part's for a request that carries an API token,
// and the test's own bearer for any other.
type withTokens struct{ ids *access.Service }

func (w withTokens) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	if text, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && (strings.HasPrefix(text, access.PrefixPersonal) || strings.HasPrefix(text, access.PrefixService)) {
		return w.ids.Authenticate(ctx, r)
	}
	return bearer{}.Authenticate(ctx, r)
}

func (w withTokens) Authorize(ctx context.Context, req api.AuthzRequest) error {
	if req.Principal.Via == "token" && req.Principal.TokenRef != uuid.Nil {
		return w.ids.Authorize(ctx, req)
	}
	return allowAll{}.Authorize(ctx, req)
}

func (w withTokens) AuthorizeIn(ctx context.Context, u *work.Unit, req api.AuthzRequest) error {
	if req.Principal.Via == "token" && req.Principal.TokenRef != uuid.Nil {
		return w.ids.AuthorizeIn(ctx, u, req)
	}
	return allowAll{}.AuthorizeIn(ctx, u, req)
}

// A token of one Organization used on another's routes is answered as a route of an Organization that does not exist, byte for byte
// but for the request's id: the caller learns nothing of what the other Organization has, nor that it is there. The token is made by
// the identity part of the real server, for a service account it made.
func TestATokenOfAnotherOrganizationAnswersNotFoundOnTheRealServer(t *testing.T) {
	s := newSetup(t)
	clk := clock.NewFake(time.Date(2026, 12, 18, 1, 2, 3, 0, time.UTC))
	scopes := organizations(t, s, clk, "acme", "globex")
	var mu sync.Mutex
	var ids *access.Service
	r := startOn(t, s, wiring{clock: clk, hooksOf: func(svc *access.Service) (api.Authenticator, api.UnitAuthorizer) {
		mu.Lock()
		defer mu.Unlock()
		ids = svc
		return withTokens{svc}, withTokens{svc}
	}})
	mu.Lock()
	svc := ids
	mu.Unlock()
	acme := scopes["acme"]
	var minted access.Minted
	ctx := actortest.User(t.Context(), uuid.New(), uuid.New())
	if err := wall.InOrg(ctx, acme, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		account, err := svc.CreateServiceAccount(ctx, tx, acme, access.AccountService, "deployer", "maintainer")
		if err != nil {
			return err
		}
		minted, err = svc.MintToken(ctx, tx, acme, access.NewToken{
			Holder: access.TokenHolder{Kind: access.HolderService, ID: account.ID}, Name: "ci", Role: "maintainer", Life: access.ServiceLife,
			CreatedByKind: access.MadeByMember, CreatedBy: uuid.New(),
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if status, body, _ := r.call("GET", "/v1/organizations/acme/station-pools", "", "", "Authorization", "Bearer "+minted.Text); status != 200 {
		t.Fatalf("the token on its own Organization: %d %s", status, body)
	}
	otherStatus, other, _ := r.call("GET", "/v1/organizations/globex/station-pools", "", "", "Authorization", "Bearer "+minted.Text)
	noneStatus, none, _ := r.call("GET", "/v1/organizations/nothing-here/station-pools", "", "", "Authorization", "Bearer "+minted.Text)
	if otherStatus != 404 || noneStatus != 404 {
		t.Fatalf("another Organization: %d %s; none: %d %s", otherStatus, other, noneStatus, none)
	}
	sameProblem(t, "the token of another Organization", otherStatus, []byte(other), noneStatus, []byte(none))
	if status, body, _ := r.call("POST", "/v1/organizations/globex/station-pools", "", `{"name":"mine"}`, "Authorization", "Bearer "+minted.Text); status != 404 {
		t.Errorf("a write in another Organization: %d %s", status, body)
	}
	r.stop()
	<-r.done
}
