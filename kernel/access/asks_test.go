package access_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// probeContract is a module with a read that says whether its caller may do what another operation of it does.
const probeContract = `
tags:
  - name: probe
    description: A read that asks what its caller may do, for the tests of the identity part.
x-launchway-permissions:
  probe.read:
    description: "Lets a member look at what there is."
    held: organization
    roles: [viewer, owner]
  probe.run:
    description: "Lets a member run what there is to run."
    held: organization
    roles: [owner]
paths:
  /v1/organizations/{organization}/probe:
    get:
      operationId: probeLook
      summary: Look
      description: Says whether the caller could run.
      tags: [probe]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: read
      x-launchway-permission: probe.read
      x-launchway-error-codes: [not_found]
      parameters:
        - $ref: "#/components/parameters/Organization"
      responses:
        "200":
          description: What the caller may do.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Probed"
              example:
                run: true
        "404":
          $ref: "#/components/responses/NotFound"
    post:
      operationId: probeRun
      summary: Run
      description: What the look asks about.
      tags: [probe]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-idempotency: optional
      x-launchway-concurrency: none
      x-launchway-safety: change
      x-launchway-records: []
      x-launchway-records-reason: "a fixture that writes no entry"
      x-launchway-permission: probe.run
      x-launchway-error-codes: [not_found, organization_suspended]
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
                $ref: "#/components/schemas/Probed"
              example:
                run: true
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
    Probed:
      type: object
      description: What the caller may do.
      additionalProperties: false
      required: [run]
      properties:
        run:
          type: boolean
          description: Whether the caller could run.
`

type probeModule struct{}

type probed struct {
	Run bool `json:"run"`
}

func (probeModule) Name() string { return "probe" }

func (probeModule) Contract() contract.Fragment {
	return contract.Fragment{Name: "probe", Data: []byte(probeContract)}
}

func (probeModule) Register(r *api.Registry) error {
	answer := func(_ context.Context, call *api.OrgCall, _ api.None) (probed, error) {
		return probed{Run: api.May(call.Call, "probeRun")}, nil
	}
	return errors.Join(api.HandleOrg(r, "probeLook", answer), api.HandleOrg(r, "probeRun", answer), api.AlsoAsks(r, "probeLook", "probeRun"))
}

// The identity part reads the database itself while its memory of the rights is not trusted, as it is before it has read the feed. A
// read that says what its caller may do is answered all the same when the pool has one connection, because it is asked before the
// unit of the request opens; asked inside it, the two would wait for each other.
func TestWhatTheCallerMayDoIsAskedOfTheRealIdentityPartOutsideTheUnit(t *testing.T) {
	for name, size := range map[string]wall.Pool{
		"a pool of one connection":     {MaxConns: 1, AcquireTimeout: 2 * time.Second},
		"a memory that is not trusted": {},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorldWith(t, size)
			w.modules = []api.Module{probeModule{}}
			s := w.server()
			_, b, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
			got := s.do(b, "GET", "/v1/organizations/acme/probe", nil)
			if got.status != 200 || strings.TrimSpace(string(got.body)) != `{"run":true}` {
				t.Errorf("the look: %d %s", got.status, got.body)
			}
		})
	}
}
