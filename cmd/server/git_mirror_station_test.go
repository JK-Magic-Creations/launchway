package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// startStationsWithGit is the Stations world of startStations with the platform's Git transport on, and Alice holding what makes a
// repository and a mirror of it. The authorizer is the one the server is made with: the identity part's for a Station, wrapped in
// the rule that refuses an agent every decision.
//
// publicURL is the public address of the server's Git, a path prefix included.
func startStationsWithGit(t *testing.T, publicURL string) (*stationWorld, *running) {
	t.Helper()
	s := newSetup(t)
	s.args = append(slices.Clone(s.args), "-git-listen", freeAddress(t), "-git-public-url", publicURL, "-git-root", privateRoot(t), "-git-binary", testlib.NeedTool(t, "git"))
	w := &stationWorld{t: t, setup: s, clk: clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC))}
	w.scopes = organizations(t, s, w.clk, "acme")
	var asked []string
	var mu sync.Mutex
	r := startOn(t, s, wiring{
		clock:     w.clk,
		gitRunner: versionRunner{},
		hooksOf: func(svc *access.Service) (api.Authenticator, api.UnitAuthorizer) {
			mu.Lock()
			defer mu.Unlock()
			w.ids = append(w.ids, svc)
			roles := holds{asked: &asked, byCaller: map[string][]string{alice: {"stations.manage", "stations.read", "git.read", "git.create", "git.admin"}}}
			return peopleAndStations{svc}, stationsOrRoles{ids: svc, roles: roles}
		},
		composed: func(p *parts) {
			mu.Lock()
			defer mu.Unlock()
			w.queues = append(w.queues, p.stations.queue)
			w.waiting = append(w.waiting, p.stations.waiters)
		},
	})
	mu.Lock()
	defer mu.Unlock()
	return w, r
}

// A Station that holds a mirror push fetches what it needs to push it (the credential's reference, the address and the minted token
// that reads the repository) through the real server and the real chain of authorizers, now that the answer is a decision; a person's
// call of the same route is refused, an agent is refused the decision by the rule below every face, and the tools endpoint does not
// list the route.
func TestAJoinedStationFetchesItsHeldMirrorPushThroughTheRealAuthorizers(t *testing.T) {
	for _, public := range []string{"https://git.example.com", "https://example.com/git"} {
		t.Run(public, func(t *testing.T) { heldMirrorPushAt(t, public) })
	}
}

func heldMirrorPushAt(t *testing.T, public string) {
	w, r := startStationsWithGit(t, public)
	st, pool := w.joined(r, "acme")
	base := "/v1/organizations/acme/git/repositories"
	status, text, _ := r.call("POST", base, alice, `{"name":"payments"}`, "Idempotency-Key", uuid.NewString())
	if status != 201 {
		t.Fatalf("make the repository: %d %s", status, text)
	}
	mirror := `{"url":"https://github.com/example/payments.git","credential_ref":{"store":"vault","key":"mirrors/github"},"pool":"` + pool.String() + `"}`
	if status, text, _ = r.call("POST", base+"/payments/mirrors", alice, mirror, "Idempotency-Key", uuid.NewString()); status != 201 {
		t.Fatalf("make the mirror: %d %s", status, text)
	}
	status, claimed := st.claim(r, "?wait=0")
	if status != 200 || len(claimed) != 1 || claimed[0].Kind != "git.mirror_push" {
		t.Fatalf("the Station claimed %d %v", status, claimed)
	}
	route := "/v1/organizations/acme/git/mirror-pushes/" + claimed[0].Item.String() + "/held"
	status, body := st.do(r, "PUT", route, map[string]int64{"fence": claimed[0].Fence})
	var held struct {
		Repository  string `json:"repository"`
		SourceURL   string `json:"source_url"`
		SourceToken string `json:"source_token"`
		Credential  struct {
			Store, Key string
		} `json:"credential_ref"`
	}
	if err := json.Unmarshal(body, &held); status != 200 || err != nil || held.Repository != "payments" || held.SourceToken == "" || held.Credential.Key != "mirrors/github" {
		t.Fatalf("the Station's fetch of its held push: %d %s", status, body)
	}
	if want := public + "/acme/payments.git"; held.SourceURL != want {
		t.Errorf("the source address the Station is given is %q, want %q", held.SourceURL, want)
	}
	if status, _, _ = r.call("PUT", route, alice, `{"fence":1}`); status == 200 {
		t.Errorf("a person fetched the token a Station holds: %d", status)
	}
	decisionIsRefusedToDrivenCallers(t, r)
}

// decisionIsRefusedToDrivenCallers asks the rule below every face for the decision of the held-push route as an agent and as a person
// driven through the tools endpoint, and looks for the route in the tools list.
func decisionIsRefusedToDrivenCallers(t *testing.T, r *running) {
	t.Helper()
	// Whatever the identity part would say, the rule below every face refuses a driven caller the decision: ask it with an inner authorizer that allows all.
	_, authz := wiring{authorizer: allowAll{}}.hooks(nil)
	ask := func(kind entry.ActorKind, via string) error {
		return authz.Authorize(t.Context(), api.AuthzRequest{
			Principal:   api.Principal{ID: uuid.New(), Kind: kind, Via: via, TokenRef: uuid.New()},
			OperationID: "gitGetMirrorPush", Method: "PUT", Permission: "stations.work", Safety: "decision",
			MCP: via == entry.ViaMCP,
		})
	}
	if err := ask(entry.ActorAgent, entry.ViaToken); !errors.Is(err, api.ErrDenied) {
		t.Errorf("an agent asking for the decision: %v", err)
	}
	if err := ask(entry.ActorPerson, entry.ViaMCP); !errors.Is(err, api.ErrDenied) {
		t.Errorf("a person driven through the tools endpoint asking for the decision: %v", err)
	}
	_, list, _ := r.call("POST", toolsEndpoint, alice, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "MCP-Protocol-Version", "2025-06-18")
	if strings.Contains(list, "mirror_push") {
		t.Errorf("a route of a Station is a tool: %s", list)
	}
}
