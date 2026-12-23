package api_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// agentContract is a module with one operation of each kind of safety that changes something.
const agentContract = `
tags:
  - name: agentry
    description: Operations of each safety, for the tests of the rule that refuses an agent every decision.
x-launchway-permissions:
  agentry.use:
    description: "Lets a member use the operations of the tests of agents."
    held: organization
    roles: [owner]
paths:
  /v1/organizations/{organization}/agentry/{kind}:
    delete:
      operationId: agentryDo
      summary: Do what the kind says
      description: Does nothing but answer, so that a test sees whether the caller was let through.
      tags: [agentry]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: destructive
      x-launchway-records: []
      x-launchway-records-reason: "a fixture of the tests of agents that writes no entry"
      x-launchway-permission: agentry.use
      x-launchway-error-codes: [not_found, unprocessable]
      parameters:
        - $ref: "#/components/parameters/CSRFWithSession"
        - $ref: "#/components/parameters/Organization"
        - name: kind
          in: path
          required: true
          description: What to do.
          schema:
            type: string
            enum: [change, decide]
      responses:
        "200":
          description: Done.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Peeked"
              example:
                id: 0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10
        "404":
          $ref: "#/components/responses/NotFound"
        "422":
          $ref: "#/components/responses/Unprocessable"
  /v1/organizations/{organization}/agentry/purge:
    delete:
      operationId: agentryPurge
      summary: Purge what the kind says
      description: Does nothing but answer. Its path is the one the kind parameter of agentryDo would take for the value purge, so a test sees which of the two a request reaches.
      tags: [agentry]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: destructive
      x-launchway-records: []
      x-launchway-records-reason: "a fixture of the tests of agents that writes no entry"
      x-launchway-permission: agentry.use
      x-launchway-error-codes: [not_found]
      parameters:
        - $ref: "#/components/parameters/CSRFWithSession"
        - $ref: "#/components/parameters/Organization"
      responses:
        "200":
          description: Done.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Peeked"
              example:
                id: 0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10
        "404":
          $ref: "#/components/responses/NotFound"
  /v1/organizations/{organization}/agentry-decisions:
    delete:
      operationId: agentryDecide
      summary: Decide something
      description: Does nothing but answer, so that a test sees whether the caller was let through; it is a decision.
      tags: [agentry]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: decision
      x-launchway-records: []
      x-launchway-records-reason: "a fixture of the tests of agents that writes no entry"
      x-launchway-permission: agentry.use
      x-launchway-error-codes: [not_found]
      parameters:
        - $ref: "#/components/parameters/CSRFWithSession"
        - $ref: "#/components/parameters/Organization"
      responses:
        "200":
          description: Done.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Peeked"
              example:
                id: 0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10
        "404":
          $ref: "#/components/responses/NotFound"
components:
  schemas:
    Peeked:
      type: object
      description: What an operation answers.
      additionalProperties: false
      required: [id]
      properties:
        id:
          type: string
          format: uuid
          description: The id of the Organization.
`

type agentModule struct{ refuse error }

func (agentModule) Name() string { return "agentry" }

func (agentModule) Contract() contract.Fragment {
	return contract.Fragment{Name: "agentry", Data: []byte(agentContract)}
}

func (m agentModule) Register(r *api.Registry) error {
	answer := func(_ context.Context, call *api.PartCall, _ api.None) (peeked, error) {
		if m.refuse != nil {
			return peeked{}, m.refuse
		}
		return peeked{ID: call.Scope.Organization().ID().String()}, nil
	}
	if err := api.HandlePart(r, "agentryDecide", answer); err != nil {
		return err
	}
	if err := api.HandlePart(r, "agentryPurge", answer); err != nil {
		return err
	}
	return api.HandlePart(r, "agentryDo", answer)
}

// kindOf gives the principals of the names it knows the kind of caller the name says: agent-… is an agent, service-… a service
// account. The rest are people, as the world makes them.
type kindOf struct{ api.Authenticator }

func (k kindOf) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	p, err := k.Authenticator.Authenticate(ctx, r)
	name := nameOf(p.ID)
	switch {
	case strings.HasPrefix(name, "agent-"):
		p.Kind = entry.ActorAgent
	case strings.HasPrefix(name, "service-"):
		p.Kind = entry.ActorService
	}
	return p, err
}

func agentWorld(t *testing.T, rule bool) *world {
	t.Helper()
	w := newWorld(t, options{modules: []api.Module{agentModule{}}, tweak: func(w *world, cfg *api.Config) {
		cfg.Authenticator = kindOf{cfg.Authenticator}
		if rule {
			cfg.Authorizer = api.RefuseAgentDecisions(w.authz)
		}
	}})
	for _, name := range []string{"agent-ann", "service-ann"} {
		w.creds.Store(name, true)
		w.authz.of[name] = []string{"acme"}
	}
	return w
}

const decide = "/v1/organizations/acme/agentry-decisions"

// An agent is refused every operation whose safety is a decision, whatever its role holds, by the Authorizer below the door; what it
// may do besides is for the role alone.
func TestAnAgentIsRefusedEveryDecision(t *testing.T) {
	w := agentWorld(t, true)
	if r := w.do(http.MethodDelete, decide, "agent-ann", ""); r.status != http.StatusNotFound {
		t.Errorf("an agent asking for a decision: %d %s", r.status, r.body)
	}
	if r := w.do(http.MethodDelete, "/v1/organizations/acme/agentry/change", "agent-ann", ""); r.status != http.StatusOK {
		t.Errorf("an agent asking for a destructive call: %d %s", r.status, r.body)
	}
}

// A service account that holds the same role is not refused: only a caller that is an agent is.
func TestAServiceAccountWithTheSameRoleIsNotRefused(t *testing.T) {
	w := agentWorld(t, true)
	for _, who := range []string{"service-ann", "alice"} {
		if r := w.do(http.MethodDelete, decide, who, ""); r.status != http.StatusOK {
			t.Errorf("%s asking for a decision: %d %s", who, r.status, r.body)
		}
	}
}

// The refusal of an agent is a denial like any other: recorded in the Organization's ledger in the agent's name.
func TestTheRefusalOfAnAgentIsRecordedAsADenial(t *testing.T) {
	w := agentWorld(t, true)
	if r := w.do(http.MethodDelete, decide, "agent-ann", ""); r.status != http.StatusNotFound {
		t.Fatalf("an agent asking for a decision: %d", r.status)
	}
	if got := w.awaitDenials(1); got[api.DenialRecorded] != 1 {
		t.Fatalf("what became of the denial: %v", got)
	}
	rows := w.entriesOfKind(api.KindDenied)
	if len(rows) != 1 || rows[0].Actor.Kind != entry.ActorAgent || rows[0].Actor.Ref != pid("agent-ann") {
		t.Errorf("the denials recorded: %+v", rows)
	}
}

// The rule is the Authorizer's: where the Authorizer would have refused anyway, the answer is its own, and where it fails, the
// failure is not turned into an answer.
func TestTheAgentRuleAnswersAfterTheAuthorizerBelowIt(t *testing.T) {
	w := agentWorld(t, true)
	if r := w.do(http.MethodDelete, decide, "bob", ""); r.status != http.StatusOK {
		t.Errorf("a member the Authorizer allows: %d", r.status)
	}
	if r := w.do(http.MethodDelete, "/v1/organizations/globex/agentry/change", "agent-ann", ""); r.status != http.StatusNotFound {
		t.Errorf("an agent of another Organization: %d", r.status)
	}
}

type allowAny struct{}

func (allowAny) Authorize(context.Context, api.AuthzRequest) error { return nil }

func (a allowAny) AuthorizeIn(ctx context.Context, _ *work.Unit, req api.AuthzRequest) error {
	return a.Authorize(ctx, req)
}

func (allowAny) MemberHolds(_ context.Context, _ *work.Unit, member uuid.UUID, _ string) (bool, error) {
	return member == pid("alice"), nil
}

type onlyCallers struct{ api.UnitAuthorizer }

// What a member holds is no question about the caller, so the rule for agents passes it on, and an authorizer that cannot say is an error.
func TestTheAgentRulePassesOnWhatAMemberHolds(t *testing.T) {
	ask := func(a api.UnitAuthorizer, who string) (bool, error) {
		m, ok := api.RefuseAgentDecisions(a).(api.MemberAuthorizer)
		if !ok {
			t.Fatal("the rule does not say what a member holds")
		}
		return m.MemberHolds(t.Context(), nil, pid(who), "p.read")
	}
	if held, err := ask(allowAny{}, "alice"); !held || err != nil {
		t.Errorf("a member who holds it: %v %v", held, err)
	}
	if held, err := ask(allowAny{}, "bob"); held || err != nil {
		t.Errorf("one who does not: %v %v", held, err)
	}
	if held, err := ask(onlyCallers{allowAny{}}, "alice"); held || err == nil {
		t.Errorf("an authorizer that cannot say: %v %v", held, err)
	}
}

// The rule fails closed: an agent, and any caller that came in through the agents' endpoint, is let do only what is read, a change or
// a destructive call; a safety that is missing or that nobody knows is refused like a decision. A person over the plain API is not
// held to it.
func TestTheAgentRuleFailsClosed(t *testing.T) {
	rule := api.RefuseAgentDecisions(allowAny{})
	agent := api.Principal{ID: pid("agent-ann"), Kind: entry.ActorAgent, Via: entry.ViaToken}
	viaMCP := api.Principal{ID: pid("alice"), Kind: entry.ActorPerson, Via: entry.ViaMCP}
	person := api.Principal{ID: pid("alice"), Kind: entry.ActorPerson, Via: entry.ViaToken}
	for _, safety := range []string{"read", "change", "destructive"} {
		for name, p := range map[string]api.Principal{"an agent": agent, "a person through the endpoint": viaMCP} {
			if err := errors.Join(rule.Authorize(t.Context(), api.AuthzRequest{Principal: p, Safety: safety}), rule.AuthorizeIn(t.Context(), nil, api.AuthzRequest{Principal: p, Safety: safety})); err != nil {
				t.Errorf("%s asking for %s: %v", name, safety, err)
			}
		}
	}
	for _, safety := range []string{"decision", "", "unknown", "Read", "decision "} {
		for name, p := range map[string]api.Principal{"an agent": agent, "a person through the endpoint": viaMCP} {
			if err := rule.Authorize(t.Context(), api.AuthzRequest{Principal: p, Safety: safety}); !errors.Is(err, api.ErrDenied) {
				t.Errorf("%s asking for the safety %q: %v", name, safety, err)
			}
			if err := rule.AuthorizeIn(t.Context(), nil, api.AuthzRequest{Principal: p, Safety: safety}); !errors.Is(err, api.ErrDenied) {
				t.Errorf("%s asking for the safety %q inside a unit: %v", name, safety, err)
			}
		}
		if err := rule.Authorize(t.Context(), api.AuthzRequest{Principal: person, Safety: safety}); err != nil {
			t.Errorf("a person over the plain API asking for the safety %q: %v", safety, err)
		}
	}
}
