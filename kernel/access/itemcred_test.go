package access_test

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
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
	f, st, item, claim, repo, units, station, cred := mintedCredential(t)
	who, err := f.s.svc.AuthenticateTransport(t.Context(), "Bearer "+cred.Text)
	if err != nil || who.Kind != entry.ActorItem || who.ID != item || who.OnBehalfOf != st.joined.Station || who.Organization != f.scope.Organization().ID().String() ||
		who.Repositories == nil || !who.Repositories.Contains(repo) || who.Repositories.Contains(uuid.New()) {
		t.Fatalf("the caller of a read credential: %+v %v", who, err)
	}
	if basic, berr := f.s.svc.AuthenticateTransport(t.Context(), "Basic dXNlcjo"+"="); berr == nil && !basic.IsZero() {
		t.Errorf("a Basic header that carries no credential made a caller: %+v", basic)
	}
	// It may fetch in the Git transport of its own Organization and do nothing else.
	checkOnlyFetching(t, f.s.svc, who, f.scope.Organization())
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
	// A text that looks like one but names nothing is refused as any wrong credential is, and so is one of the right shape that names an
	// Organization that is not there, an item that is not there or a made-up MAC: the answer says nothing of what exists.
	forged := []string{stations.ReadPrefix + "nothing", forgedText(uuid.New()), forgedText(f.scope.Organization().ID())}
	for _, text := range forged {
		if _, err = f.s.svc.AuthenticateTransport(t.Context(), "Bearer "+text); !errors.Is(err, api.ErrUnauthenticated) {
			t.Errorf("a made-up text %.20s: %v, want ErrUnauthenticated", text, err)
		}
	}
}

// forgedText is a text of the shape of a read credential for the Organization, an item and a repository that do not exist, and a MAC made up.
func forgedText(org uuid.UUID) string {
	id := func(u uuid.UUID) string { return hex.EncodeToString(u[:]) }
	return stations.ReadPrefix + id(org) + id(uuid.New()) + id(uuid.New()) + "0000000000000001" + "01" + strings.Repeat("ab", 32)
}

// checkOnlyFetching checks that the caller may fetch in the Git transport of its own Organization and do nothing else.
func checkOnlyFetching(t *testing.T, svc *access.Service, who api.Principal, org tenancy.Organization) {
	t.Helper()
	req := func(permission, operation string, o tenancy.Organization) api.AuthzRequest {
		return api.AuthzRequest{Principal: who, OperationID: operation, Method: "GET", Permission: permission, Safety: "read", Organization: o}
	}
	if err := svc.Authorize(t.Context(), req("git.read", "gitTransport", org)); err != nil {
		t.Errorf("the fetch of its own Organization: %v", err)
	}
	for name, r := range map[string]api.AuthzRequest{
		"a push":                  req("git.push", "gitTransport", org),
		"an operation of the API": req("git.read", "gitListRefs", org),
		"a permission of the API": req("git.admin", "gitTransport", org),
		"no Organization":         req("git.read", "gitTransport", tenancy.Organization{}),
	} {
		if err := svc.Authorize(t.Context(), r); !errors.Is(err, api.ErrDenied) {
			t.Errorf("%s: %v, want ErrDenied", name, err)
		}
	}
}

// mintedCredential is a world with a Station that holds an item of a module's kind, and the read credential that module made for it.
func mintedCredential(t *testing.T) (f *apiWorld, st *station, item uuid.UUID, claim stations.Claim, repo uuid.UUID, units worktest.Units, station context.Context, cred stations.ReadCredential) {
	t.Helper()
	f = newAPIWorld(t, wall.Pool{})
	st = f.join(f.issue(f.owner, f.slug, f.pool.ID, nil, 1).Code)
	write(t, f.scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		item, err = f.s.queue.Enqueue(ctx, tx, f.scope, stations.Item{Pool: f.pool.ID, Kind: "test.read", Subject: uuid.New()}, func(func()) error { return nil })
		return err
	})
	write(t, f.scope, func(ctx context.Context, tx tenancy.Tx) error {
		got, err := f.s.queue.Claim(ctx, tx, f.scope, stations.Claimer{Station: st.joined.Station}, 1)
		if err == nil && len(got) == 1 {
			claim = got[0]
		}
		return err
	})
	repo = uuid.New()
	units = worktest.Units{Module: "git", Recorder: f.w.rec, Checker: wall.Checker(t, f.w.cell)}
	station = actortest.Station(t.Context(), st.joined.Station, access.StationKeyRefForTest(st.joined.Station, st.joined.KeyVersion).String(), uuid.New())
	if err := units.Do(station, f.scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		cred, err = f.s.queue.Units(access.HoldStation).MintReadIn(ctx, u, st.joined.Station, item, claim.Fence, repo)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return f, st, item, claim, repo, units, station, cred
}
