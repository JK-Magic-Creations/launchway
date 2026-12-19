package mcp_test

import (
	"context"
	"sync/atomic"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// toolboxContract is a module with one operation of each kind a tool can be made of, and the ones that are none.
const toolboxContract = `
tags:
  - name: toolbox
    description: Operations of each safety, for the tests of the tools endpoint.
x-launchway-permissions:
  toolbox.read:
    description: "Lets a member read the items of the toolbox."
    held: organization
    roles: [viewer, developer, maintainer, owner]
  toolbox.write:
    description: "Lets a member make and change the items of the toolbox."
    held: organization
    roles: [developer, maintainer, owner]
  toolbox.admin:
    description: "Lets a member remove items and settle the policy of the toolbox."
    held: organization
    roles: [owner]
paths:
  /v1/organizations/{organization}/toolbox/items:
    get:
      operationId: listItems
      summary: List the items
      description: Returns the items of the toolbox.
      tags: [toolbox]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-bearer: true
      x-launchway-permission: toolbox.read
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: read
      x-launchway-error-codes: [not_found]
      parameters:
        - $ref: "#/components/parameters/Organization"
        - name: limit
          in: query
          required: false
          description: The most items to return.
          schema:
            type: integer
            minimum: 1
            maximum: 5
        - name: kind
          in: query
          required: false
          description: Only the items of these kinds.
          schema:
            type: string
            enum: [a, b]
      responses:
        "200":
          description: The items.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/ItemList"
              example:
                items:
                  - id: 0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10
                    name: first
        "404":
          $ref: "#/components/responses/NotFound"
    post:
      operationId: createItem
      summary: Make an item
      description: Makes an item. It needs an Idempotency-Key.
      tags: [toolbox]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-bearer: true
      x-launchway-permission: toolbox.write
      x-launchway-idempotency: required
      x-launchway-concurrency: none
      x-launchway-safety: change
      x-launchway-records: []
      x-launchway-records-reason: "a fixture of the tests of the tools endpoint that writes no entry"
      x-launchway-error-codes: [not_found, organization_suspended]
      parameters:
        - $ref: "#/components/parameters/CSRFWithSession"
        - $ref: "#/components/parameters/Organization"
        - name: Idempotency-Key
          in: header
          required: true
          description: A key that names this request.
          schema:
            type: string
            pattern: "^[A-Za-z0-9._~-]+$"
            minLength: 8
            maxLength: 128
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/NewItem"
            example:
              name: first
      responses:
        "200":
          description: The item was made.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Item"
              example:
                id: 0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10
                name: first
        "403":
          $ref: "#/components/responses/Suspended"
        "404":
          $ref: "#/components/responses/NotFound"
        "409":
          $ref: "#/components/responses/Conflict"
  /v1/organizations/{organization}/toolbox/items/{item}:
    put:
      operationId: replaceItem
      summary: Replace an item
      description: Replaces the item when If-Match holds the ETag of the version that was read.
      tags: [toolbox]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-bearer: true
      x-launchway-permission: toolbox.write
      x-launchway-idempotency: none
      x-launchway-concurrency: etag
      x-launchway-safety: change
      x-launchway-records: []
      x-launchway-records-reason: "a fixture of the tests of the tools endpoint that writes no entry"
      x-launchway-error-codes: [precondition_failed, precondition_required, not_found]
      parameters:
        - $ref: "#/components/parameters/CSRFWithSession"
        - $ref: "#/components/parameters/Organization"
        - $ref: "#/components/parameters/Item"
        - $ref: "#/components/parameters/IfMatch"
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/NewItem"
            example:
              name: renamed
      responses:
        "200":
          description: The item was replaced.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Item"
              example:
                id: 0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10
                name: renamed
        "404":
          $ref: "#/components/responses/NotFound"
        "412":
          $ref: "#/components/responses/PreconditionFailed"
        "428":
          $ref: "#/components/responses/PreconditionRequired"
    delete:
      operationId: removeItem
      summary: Remove an item
      description: Removes the item for good.
      tags: [toolbox]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-bearer: true
      x-launchway-permission: toolbox.admin
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: destructive
      x-launchway-records: []
      x-launchway-records-reason: "a fixture of the tests of the tools endpoint that writes no entry"
      x-launchway-error-codes: [not_found]
      parameters:
        - $ref: "#/components/parameters/CSRFWithSession"
        - $ref: "#/components/parameters/Organization"
        - $ref: "#/components/parameters/Item"
      responses:
        "200":
          description: The item was removed.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Item"
              example:
                id: 0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10
                name: gone
        "404":
          $ref: "#/components/responses/NotFound"
  /v1/organizations/{organization}/toolbox/policy:
    delete:
      operationId: setPolicy
      summary: Settle the policy
      description: Settles the policy of the toolbox, which a person does.
      tags: [toolbox]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-bearer: true
      x-launchway-permission: toolbox.admin
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: decision
      x-launchway-records: []
      x-launchway-records-reason: "a fixture of the tests of the tools endpoint that writes no entry"
      x-launchway-error-codes: [not_found]
      parameters:
        - $ref: "#/components/parameters/CSRFWithSession"
        - $ref: "#/components/parameters/Organization"
      responses:
        "200":
          description: The policy was settled.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Item"
              example:
                id: 0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10
                name: policy
        "404":
          $ref: "#/components/responses/NotFound"
  /v1/organizations/{organization}/toolbox/secret:
    get:
      operationId: readSecret
      summary: Read the secret
      description: Reads what no agent is to read.
      tags: [toolbox]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-bearer: true
      x-launchway-permission: toolbox.read
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: read
      x-launchway-mcp:
        expose: false
        reason: This is for a person at a screen, never for an agent.
      x-launchway-error-codes: [not_found]
      parameters:
        - $ref: "#/components/parameters/Organization"
      responses:
        "200":
          description: The secret.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Item"
              example:
                id: 0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10
                name: secret
        "404":
          $ref: "#/components/responses/NotFound"
components:
  parameters:
    Item:
      name: item
      in: path
      required: true
      description: The name of the item.
      schema:
        type: string
        pattern: "^[a-z][a-z0-9-]*$"
        maxLength: 60
  schemas:
    NewItem:
      type: object
      description: What is sent to make or replace an item.
      additionalProperties: false
      required: [name]
      properties:
        name:
          type: string
          description: The name of the item.
          minLength: 1
          maxLength: 80
    Item:
      type: object
      description: An item.
      additionalProperties: false
      required: [id, name]
      properties:
        id:
          type: string
          format: uuid
          description: The id of the item.
        name:
          type: string
          description: The name of the item.
    ItemList:
      type: object
      description: The items.
      additionalProperties: false
      required: [items]
      properties:
        items:
          type: array
          description: The items.
          items:
            $ref: "#/components/schemas/Item"
`

// toolbox is the module: it counts what runs, and a call can be made to wait.
type toolbox struct {
	// text is the contract of the module when a test changes it; the toolbox's own when empty.
	text    string
	ran     map[string]*atomic.Int32
	started chan struct{}
	release chan struct{}
	// held is what the context of a held call said once it was let go: nil while the caller was there, an error once it was gone.
	held atomic.Pointer[error]
	// bound ends the wait of a held call for its context to say that the caller is gone, when it never does.
	bound context.Context
	// heldDone is closed once held has been stored.
	heldDone chan struct{}
}

func newToolbox() *toolbox {
	t := &toolbox{ran: map[string]*atomic.Int32{}, started: make(chan struct{}, 8), release: make(chan struct{})}
	for _, id := range []string{"listItems", "createItem", "replaceItem", "removeItem", "setPolicy", "readSecret"} {
		t.ran[id] = &atomic.Int32{}
	}
	return t
}

func (*toolbox) Name() string { return "toolbox" }

func (t *toolbox) Contract() contract.Fragment {
	if t.text != "" {
		return contract.Fragment{Name: "toolbox", Data: []byte(t.text)}
	}
	return contract.Fragment{Name: "toolbox", Data: []byte(toolboxContract)}
}

type item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type itemList struct {
	Items []item `json:"items"`
}

type newItem struct {
	Name string `json:"name"`
}

const someID = "0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10"

func (t *toolbox) Register(r *api.Registry) error {
	list := func(_ context.Context, _ *api.OrgCall, _ api.None) (itemList, error) {
		t.ran["listItems"].Add(1)
		return itemList{Items: []item{{ID: someID, Name: "first"}, {ID: someID, Name: "\x1b[31mred-marker\u009b"}}}, nil
	}
	create := func(ctx context.Context, _ *api.OrgCall, in newItem) (item, error) {
		t.ran["createItem"].Add(1)
		if in.Name == "hold" {
			t.started <- struct{}{}
			<-t.release
			// A test that watches for the caller going away sets bound; the server learns of it a moment after the client leaves.
			if t.bound != nil {
				select {
				case <-ctx.Done():
				case <-t.bound.Done():
				}
				err := ctx.Err()
				t.held.Store(&err)
				close(t.heldDone)
			}
		}
		return item{ID: someID, Name: in.Name}, nil
	}
	replace := func(_ context.Context, call *api.OrgCall, in newItem) (item, error) {
		t.ran["replaceItem"].Add(1)
		etag := api.ETagOf(call.Path("item"), "v1")
		if err := call.CheckIfMatch(etag); err != nil {
			return item{}, err
		}
		call.SetETag(etag)
		return item{ID: someID, Name: in.Name}, nil
	}
	remove := func(_ context.Context, call *api.OrgCall, _ api.None) (item, error) {
		t.ran["removeItem"].Add(1)
		return item{ID: someID, Name: call.Path("item")}, nil
	}
	policy := func(context.Context, *api.OrgCall, api.None) (item, error) {
		t.ran["setPolicy"].Add(1)
		return item{ID: someID, Name: "policy"}, nil
	}
	secret := func(context.Context, *api.OrgCall, api.None) (item, error) {
		t.ran["readSecret"].Add(1)
		return item{ID: someID, Name: "secret"}, nil
	}
	for _, step := range []error{
		api.HandleOrg(r, "listItems", list), api.HandleOrg(r, "createItem", create), api.HandleOrg(r, "replaceItem", replace),
		api.HandleOrg(r, "removeItem", remove), api.HandleOrg(r, "setPolicy", policy), api.HandleOrg(r, "readSecret", secret),
	} {
		if step != nil {
			return step
		}
	}
	return nil
}
