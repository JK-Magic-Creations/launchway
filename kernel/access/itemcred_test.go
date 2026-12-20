package access_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The read credential of an item at the Git door: it is a caller of kind item, bound to its Organization and limited to the one repository,
// that may fetch and nothing else, until the item ends.
func TestAnItemReadCredentialIsAReadOnlyCallerOfOneRepositoryUntilTheItemEnds(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	code := f.issue(f.owner, f.slug, f.pool.ID, nil, 1)
	st := f.join(code.Code)
	var item uuid.UUID
	write(t, f.scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		item, err = f.s.queue.Enqueue(ctx, tx, f.scope, stations.Item{Pool: f.pool.ID, Kind: "test.read", Subject: uuid.New()}, func(func()) error { return nil })
		return err
	})
	var claim stations.Claim
	write(t, f.scope, func(ctx context.Context, tx tenancy.Tx) error {
		got, err := f.s.queue.Claim(ctx, tx, f.scope, st.joined.Station, 1)
		if err == nil && len(got) == 1 {
			claim = got[0]
		}
		return err
	})
	repo := uuid.New()
	units := worktest.Units{Module: "git", Recorder: f.w.rec, Checker: wall.Checker(t, f.w.cell)}
	station := actortest.Station(t.Context(), st.joined.Station, access.StationKeyRefForTest(st.joined.Station, st.joined.KeyVersion).String(), uuid.New())
	var cred stations.ReadCredential
	if err := units.Do(station, f.scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		cred, err = f.s.queue.Units(access.HoldStation).MintReadIn(ctx, u, st.joined.Station, item, claim.Fence, repo)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	who, err := f.s.svc.AuthenticateTransport(t.Context(), "Bearer "+cred.Text)
	if err != nil || who.Kind != entry.ActorItem || who.ID != item || who.OnBehalfOf != st.joined.Station || who.Organization != f.scope.Organization().ID().String() ||
		who.Repositories == nil || !who.Repositories.Contains(repo) || who.Repositories.Contains(uuid.New()) {
		t.Fatalf("the caller of a read credential: %+v %v", who, err)
	}
	if basic, berr := f.s.svc.AuthenticateTransport(t.Context(), "Basic dXNlcjo"+"="); berr == nil && !basic.IsZero() {
		t.Errorf("a Basic header that carries no credential made a caller: %+v", basic)
	}
	// It may fetch in the Git transport of its own Organization and do nothing else.
	req := func(permission, operation string, org tenancy.Organization) api.AuthzRequest {
		return api.AuthzRequest{Principal: who, OperationID: operation, Method: "GET", Permission: permission, Safety: "read", Organization: org}
	}
	scope := f.scope.Organization()
	if err = f.s.svc.Authorize(t.Context(), req("git.read", "gitTransport", scope)); err != nil {
		t.Errorf("the fetch of its own Organization: %v", err)
	}
	for name, r := range map[string]api.AuthzRequest{
		"a push":                  req("git.push", "gitTransport", scope),
		"an operation of the API": req("git.read", "gitListRefs", scope),
		"a permission of the API": req("git.admin", "gitTransport", scope),
		"no Organization":         req("git.read", "gitTransport", tenancy.Organization{}),
	} {
		if err = f.s.svc.Authorize(t.Context(), r); !errors.Is(err, api.ErrDenied) {
			t.Errorf("%s: %v, want ErrDenied", name, err)
		}
	}
	// The end of the item is the end of the credential: the very next request is refused.
	if err = units.Do(station, f.scope, false, func(ctx context.Context, u *work.Unit) error {
		_, ferr := f.s.queue.Units(access.HoldStation).FinishIn(ctx, u, st.joined.Station, item, claim.Fence, stations.OutcomeSucceeded, "done")
		return ferr
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.svc.AuthenticateTransport(t.Context(), "Bearer "+cred.Text); !errors.Is(err, api.ErrUnauthenticated) {
		t.Errorf("after the item finished: %v, want ErrUnauthenticated", err)
	}
	// A text that looks like one but names nothing is refused as any wrong credential is.
	if _, err = f.s.svc.AuthenticateTransport(t.Context(), "Bearer "+stations.ReadPrefix+"nothing"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Errorf("a made-up text: %v, want ErrUnauthenticated", err)
	}
}
