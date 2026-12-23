package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// askContract is a module whose read asks what its caller may do: a change that takes no token, and a read that takes one.
const askContract = `
tags:
  - name: ask
    description: Reads that say what their caller may do, for the tests of the framework.
x-launchway-permissions:
  ask.read:
    description: "Lets a member look at what there is."
    held: organization
    roles: [owner]
  ask.more:
    description: "Lets a member be shown more of what there is."
    held: organization
    roles: [owner]
paths:
  /v1/organizations/{organization}/ask:
    get:
      operationId: askLook
      summary: Look, and say what the caller may do
      description: Says whether the caller could act and could look again.
      tags: [ask]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-bearer: true
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: read
      x-launchway-permission: ask.read
      x-launchway-error-codes: [not_found]
      parameters:
        - $ref: "#/components/parameters/Organization"
      responses:
        "200":
          description: What the caller may do.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Asked"
              example:
                act: true
                look: true
                other: false
        "404":
          $ref: "#/components/responses/NotFound"
    post:
      operationId: askAct
      summary: Act
      description: Changes nothing; it is what the look asks about.
      tags: [ask]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-idempotency: optional
      x-launchway-concurrency: none
      x-launchway-safety: change
      x-launchway-records: []
      x-launchway-records-reason: "a fixture that writes no entry"
      x-launchway-permission: ask.read
      x-launchway-step-up: 300
      x-launchway-error-codes: [not_found, organization_suspended, step_up_required]
      parameters:
        - $ref: "#/components/parameters/Organization"
        - $ref: "#/components/parameters/IdempotencyKey"
        - $ref: "#/components/parameters/CSRFWithSession"
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Nothing"
            example: {}
      responses:
        "200":
          description: Done.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Asked"
              example:
                act: true
                look: true
                other: false
        "401":
          $ref: "#/components/responses/Unauthenticated"
        "403":
          $ref: "#/components/responses/Suspended"
        "404":
          $ref: "#/components/responses/NotFound"
components:
  schemas:
    Nothing:
      type: object
      description: Nothing.
      additionalProperties: false
    Asked:
      type: object
      description: What the caller may do.
      additionalProperties: false
      required: [act, look, other]
      properties:
        act:
          type: boolean
          description: Whether the caller could act.
        look:
          type: boolean
          description: Whether the caller could look.
        other:
          type: boolean
          description: Whether the caller could do what was never asked.
`

type askModule struct {
	// asks, when set, replaces what is declared.
	asks func(*api.Registry) error
	// holds, when set, is the permission the look's Other says the caller holds.
	holds string
	// note, when set, sees the look's call.
	note func(*api.Call)
}

type asked struct {
	Act   bool `json:"act"`
	Look  bool `json:"look"`
	Other bool `json:"other"`
}

func (askModule) Name() string { return "ask" }

func (askModule) Contract() contract.Fragment {
	return contract.Fragment{Name: "ask", Data: []byte(askContract)}
}

func answerAsked(_ context.Context, call *api.OrgCall, _ api.None) (asked, error) {
	return asked{Act: api.May(call.Call, "askAct"), Look: api.May(call.Call, "askLook"), Other: api.May(call.Call, "createThing")}, nil
}

func (m askModule) answerHeld(ctx context.Context, call *api.OrgCall, in api.None) (asked, error) {
	if m.note != nil {
		m.note(call.Call)
	}
	out, err := answerAsked(ctx, call, in)
	out.Other = out.Other || api.Holds(call.Call, m.holds)
	return out, err
}

func (m askModule) Register(r *api.Registry) error {
	declare := m.asks
	if declare == nil {
		declare = func(r *api.Registry) error { return api.AlsoAsks(r, "askLook", "askAct", "askLook") }
	}
	return errors.Join(api.HandleOrg(r, "askLook", m.answerHeld), api.HandleOrg(r, "askAct", answerAsked), declare(r))
}

// sessionOr is the bearer authenticator, but a request with X-Session came in with a session, not a token.
type sessionOr struct{ api.Authenticator }

func (s sessionOr) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	p, err := s.Authenticator.Authenticate(ctx, r)
	if r.Header.Get("X-Session") != "" {
		p.Via = "session"
	}
	return p, err
}

// denying refuses one operation, or fails on it.
type denying struct {
	api.Authorizer
	operation string
	err       error
}

func (d *denying) Authorize(ctx context.Context, req api.AuthzRequest) error {
	if req.OperationID == d.operation && d.err != nil {
		return d.err
	}
	return d.Authorizer.Authorize(ctx, req)
}

// What an operation asks about is answered from the asked operation's own rules: whether it takes a token, whether the Organization
// takes changes, and what the Authorizer says of it. What was not asked about is answered no.
func TestAnOperationIsToldWhatItsCallerCouldDo(t *testing.T) {
	deny := &denying{operation: "askAct"}
	w := newWorld(t, options{modules: []api.Module{askModule{}}, tweak: func(w *world, cfg *api.Config) {
		deny.Authorizer = w.authz
		cfg.Authorizer, cfg.Authenticator = deny, sessionOr{cfg.Authenticator}
	}})
	ask := func(headers ...string) (int, asked) {
		r := w.do(http.MethodGet, "/v1/organizations/acme/ask", "alice", "", headers...)
		var got asked
		if r.status == http.StatusOK {
			if err := json.Unmarshal(r.body, &got); err != nil {
				t.Fatal(err)
			}
		}
		return r.status, got
	}
	if status, got := ask(); status != 200 || got != (asked{Look: true}) {
		t.Errorf("a token: %d %+v, want it told it may look and not act, the act taking no token", status, got)
	}
	if status, got := ask("X-Session", "1"); status != 200 || got != (asked{Act: true, Look: true}) {
		t.Errorf("a session: %d %+v", status, got)
	}
	deny.err = api.ErrDenied
	if status, got := ask("X-Session", "1"); status != 200 || got != (asked{Look: true}) {
		t.Errorf("a caller the Authorizer refuses the act: %d %+v", status, got)
	}
	deny.err = errors.New("the rights cannot be read")
	if status, _ := ask("X-Session", "1"); status != 503 {
		t.Errorf("an Authorizer that cannot answer: %d, want 503", status)
	}
	deny.err = nil
	org, err := w.orgs.Organization(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.cell.Suspend(t.Context(), org.ID()); err != nil {
		t.Fatal(err)
	}
	if status, got := ask("X-Session", "1"); status != 200 || got != (asked{Look: true}) {
		t.Errorf("a suspended Organization: %d %+v", status, got)
	}
}

// A server is not made for a question it could not answer: about an operation that is not one of the module's inside an Organization,
// or asked by an operation that has no handler.
func TestAQuestionThatCannotBeAnsweredIsRefusedWhenTheServerIsMade(t *testing.T) {
	for name, declare := range map[string]func(*api.Registry) error{
		"nothing asked":                          func(r *api.Registry) error { return api.AlsoAsks(r, "askLook") },
		"asked before bound":                     func(r *api.Registry) error { return api.AlsoAsks(r, "askNothing", "askAct") },
		"an unknown operation":                   func(r *api.Registry) error { return api.AlsoAsks(r, "askLook", "askNothing") },
		"an operation of no Organization":        func(r *api.Registry) error { return api.AlsoAsks(r, "askLook", "getLiveness") },
		"no permission asked":                    func(r *api.Registry) error { return api.AlsoHolds(r, "askLook") },
		"a permission of an operation not bound": func(r *api.Registry) error { return api.AlsoHolds(r, "askNothing", "ask.more") },
		"a permission not in the catalogue":      func(r *api.Registry) error { return api.AlsoHolds(r, "askLook", "ask.nothing") },
	} {
		cfg := baseConfig(askModule{asks: declare})
		cfg.Organizations = (&world{}).orgsOrNil()
		if _, err := api.NewServer(t.Context(), cfg); err == nil {
			t.Errorf("%s: the server was made", name)
		}
	}
}

// lacking refuses one permission, or fails on it.
type lacking struct {
	api.Authorizer
	permission string
	err        error
}

func (l *lacking) Authorize(ctx context.Context, req api.AuthzRequest) error {
	if req.Permission == l.permission && l.err != nil {
		return l.err
	}
	return l.Authorizer.Authorize(ctx, req)
}

// A permission the operation asks about is answered before its unit opens: held, not held, or the request refused when the rights
// cannot be read. It is answered in a suspended Organization too, since the question is about the read that is served.
func TestAnOperationIsToldWhichPermissionsItsCallerHolds(t *testing.T) {
	held := func(r *api.Registry) error { return api.AlsoHolds(r, "askLook", "ask.more") }
	lack := &lacking{permission: "ask.more"}
	w := newWorld(t, options{modules: []api.Module{askModule{asks: held, holds: "ask.more"}}, tweak: func(w *world, cfg *api.Config) {
		lack.Authorizer = w.authz
		cfg.Authorizer = lack
	}})
	look := func() (int, asked) {
		r := w.do(http.MethodGet, "/v1/organizations/acme/ask", "alice", "")
		var got asked
		if r.status == http.StatusOK {
			if err := json.Unmarshal(r.body, &got); err != nil {
				t.Fatal(err)
			}
		}
		return r.status, got
	}
	if status, got := look(); status != 200 || got != (asked{Other: true}) {
		t.Errorf("a caller who holds it: %d %+v", status, got)
	}
	lack.err = api.ErrDenied
	if status, got := look(); status != 200 || got != (asked{}) {
		t.Errorf("a caller who does not: %d %+v", status, got)
	}
	lack.err = errors.New("the rights cannot be read")
	if status, _ := look(); status != 503 {
		t.Errorf("an Authorizer that cannot answer: %d, want 503", status)
	}
	lack.err = nil
	org, err := w.orgs.Organization(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.cell.Suspend(t.Context(), org.ID()); err != nil {
		t.Fatal(err)
	}
	if status, got := look(); status != 200 || got != (asked{Other: true}) {
		t.Errorf("a suspended Organization: %d %+v", status, got)
	}
}

// What a handler asks of the step-up of another operation is what the door would ask of a caller of that operation: a recent proof, of
// a passkey or an identity provider, and no answer for an operation that was not asked about or asks for none.
func TestAHandlerHoldsACallerToTheStepUpOfAnOperationItAskedAbout(t *testing.T) {
	var proved time.Duration
	var provider uuid.UUID
	var got []error
	declare := func(r *api.Registry) error { return api.AlsoAsks(r, "askLook", "askAct") }
	module := askModule{asks: declare, note: func(call *api.Call) {
		got = []error{api.SteppedUp(call, "askAct"), api.SteppedUp(call, "askLook")}
	}}
	w := newWorld(t, options{modules: []api.Module{module}, tweak: func(_ *world, cfg *api.Config) {
		cfg.Authenticator = provedAt{Authenticator: cfg.Authenticator, now: cfg.Clock, ago: &proved, provider: &provider}
	}})
	for _, c := range []struct {
		what     string
		ago      time.Duration
		provider uuid.UUID
		stepped  bool
	}{
		{"a passkey just used", time.Minute, uuid.Nil, true},
		{"an identity provider just asked", time.Minute, uuid.New(), true},
		{"a proof that is too old", 6 * time.Minute, uuid.Nil, false},
		{"no proof", -1, uuid.Nil, false},
	} {
		proved, provider, got = c.ago, c.provider, nil
		if r := w.do(http.MethodGet, "/v1/organizations/acme/ask", "alice", ""); r.status != http.StatusOK || len(got) != 2 {
			t.Fatalf("%s: %d %s", c.what, r.status, r.body)
		}
		var refused *api.Error
		if stepped := got[0] == nil; stepped != c.stepped || !stepped && (!errors.As(got[0], &refused) || refused.Code() != "step_up_required") {
			t.Errorf("%s: %v", c.what, got[0])
		}
		if got[1] == nil {
			t.Errorf("%s: an operation that was not asked about answered that the caller stepped up", c.what)
		}
	}
}

// provedAt says when the caller last proved who they are, and with whose word.
type provedAt struct {
	api.Authenticator
	now      clock.Clock
	ago      *time.Duration
	provider *uuid.UUID
}

func (p provedAt) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	who, err := p.Authenticator.Authenticate(ctx, r)
	who.AuthTime, who.Provider = time.Time{}, *p.provider
	if *p.ago >= 0 {
		who.AuthTime = p.now.Now().Add(-*p.ago)
	}
	return who, err
}
