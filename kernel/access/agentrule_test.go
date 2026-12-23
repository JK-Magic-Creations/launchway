package access_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// decisionWorld is an installation behind the door with one Organization, a pool, and a maintainer's real API token for an agent and
// for a service account, each made as a person would make them; the server has the agent rule on or off.
type decisionWorld struct {
	f              *apiWorld
	org            uuid.UUID
	agent, service access.Minted
}

func newDecisionWorld(t *testing.T, rule bool) *decisionWorld {
	t.Helper()
	w := newWorldWith(t, wall.Pool{})
	w.bareAuthorizer = !rule
	s := w.server()
	f := &apiWorld{t: t, w: w, s: s, ts: httptest.NewServer(s.srv), slug: "acme"}
	t.Cleanup(f.ts.Close)
	f.scope, f.owner, _ = s.owner(f.slug, webauthntest.New(origin, "launchway.test"))
	f.pool = f.makePool(f.owner, f.slug, "builders")
	org := f.scope.Organization().ID()
	maker, err := s.svc.AddBareMemberForTest(asOperator(t), org, "owner")
	if err != nil {
		t.Fatal(err)
	}
	d := &decisionWorld{f: f, org: org}
	mint := func(kind, name string) access.Minted {
		var id uuid.UUID
		write(t, f.scope, func(ctx context.Context, tx tenancy.Tx) error {
			var err error
			id, err = s.svc.AddServiceAccountForTest(ctx, tx, f.scope, kind, name, "maintainer")
			return err
		})
		var m access.Minted
		making := access.NewToken{Holder: access.TokenHolder{Kind: access.HolderService, ID: id}, Name: name, Role: "maintainer", Life: access.AgentLife, CreatedByKind: access.MadeByMember, CreatedBy: maker}
		err := wall.InOrg(asMemberOf(t), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			var err error
			m, err = s.svc.MintToken(ctx, tx, f.scope, making)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	d.agent, d.service = mint("agent", "an-agent"), mint("service", "a-service")
	return d
}

// station joins a new Station and returns its id.
func (d *decisionWorld) station() uuid.UUID {
	d.f.t.Helper()
	code := d.f.issue(d.f.owner, d.f.slug, d.f.pool.ID, nil, 1)
	return d.f.join(code.Code).joined.Station
}

// revoke asks, with the token, to revoke a Station: a decision, since revoking one ends a credential.
func (d *decisionWorld) revoke(m access.Minted, station uuid.UUID) int {
	d.f.t.Helper()
	r := d.f.s.do(newBrowser("203.0.113.9"), http.MethodDelete, "/v1/organizations/acme/stations/"+station.String(), nil, as(m)...)
	return r.status
}

func TestARealAgentTokenIsRefusedARealDecisionAtTheDoor(t *testing.T) {
	d := newDecisionWorld(t, true)
	st := d.station()
	if got := d.revoke(d.agent, st); got != http.StatusNotFound {
		t.Errorf("an agent's token revoking a Station: %d", got)
	}
	if got := d.revoke(d.service, st); got != http.StatusNoContent {
		t.Errorf("a service account's token, with the same role, revoking it: %d", got)
	}
}

// The test above is only worth something if it fails without the rule: the same agent, the same role and the same request are let
// through when the server is made without it.
func TestWithoutTheRuleTheSameAgentTokenGetsThroughTheDoor(t *testing.T) {
	d := newDecisionWorld(t, false)
	if got := d.revoke(d.agent, d.station()); got != http.StatusNoContent {
		t.Errorf("an agent's token revoking a Station with the rule off: %d", got)
	}
}

func TestAnAgentTokenMayStillDoWhatIsNotADecision(t *testing.T) {
	d := newDecisionWorld(t, true)
	r := d.f.s.do(newBrowser("203.0.113.10"), http.MethodPost, "/v1/organizations/acme/station-pools", map[string]string{"name": "other"}, as(d.agent)...)
	var p access.Pool
	if err := json.Unmarshal(r.body, &p); r.status != http.StatusCreated || err != nil {
		t.Errorf("an agent making a pool: %d %s", r.status, r.body)
	}
}
