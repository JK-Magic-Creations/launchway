package api_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// spyContract is a kernel part's reads whose reading is recorded: one recorded each time, one in the minute's window.
const spyContract = `
tags:
  - name: spy
    description: Reads of a kernel part whose reading is recorded, for the tests of the framework.
x-launchway-permissions:
  spy.read:
    description: "Lets a member read the spy's things."
    held: organization
    roles: [owner]
paths:
  /v1/organizations/{organization}/spy/each:
    get:
      operationId: spyEach
      summary: Read and record each reading
      description: Returns the Organization; each read is recorded in its ledger.
      tags: [spy]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: read
      x-launchway-permission: spy.read
      x-launchway-recorded-read: each
      x-launchway-error-codes: [not_found]
      parameters:
        - $ref: "#/components/parameters/Organization"
      responses:
        "200":
          description: The Organization.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Spied"
              example:
                id: 0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10
        "404":
          $ref: "#/components/responses/NotFound"
  /v1/organizations/{organization}/spy/windowed:
    get:
      operationId: spyWindowed
      summary: Read and record the reading in the minute's window
      description: Returns the Organization; past the first reads of a minute, a read is counted rather than recorded on its own.
      tags: [spy]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: read
      x-launchway-permission: spy.read
      x-launchway-recorded-read: windowed
      x-launchway-error-codes: [not_found]
      parameters:
        - $ref: "#/components/parameters/Organization"
      responses:
        "200":
          description: The Organization.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Spied"
              example:
                id: 0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10
        "404":
          $ref: "#/components/responses/NotFound"
components:
  schemas:
    Spied:
      type: object
      description: What a spy read.
      additionalProperties: false
      required: [id]
      properties:
        id:
          type: string
          description: The id of the Organization.
`

// spyPart is a kernel part whose recorded reads are bound with HandlePart; told to, its handler also writes a row behind the wall
// through the transaction it is handed, which a read must never commit.
type spyPart struct {
	mu    *sync.Mutex
	write *bool
	scope *tenancy.Scope
}

func (spyPart) Name() string { return "spy" }

func (spyPart) Contract() contract.Fragment {
	return contract.Fragment{Name: "spy", Data: []byte(spyContract)}
}

func (s spyPart) Register(r *api.Registry) error {
	read := func(ctx context.Context, call *api.PartCall, _ api.None) (peeked, error) {
		s.mu.Lock()
		write := *s.write
		*s.scope = call.Scope
		s.mu.Unlock()
		org := call.Scope.Organization().ID()
		if write {
			if _, err := fixturedb.New(call.Tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: org, ID: uuid.New(), Name: "slipped in"}); err != nil {
				return peeked{}, err
			}
		}
		return peeked{ID: org.String()}, nil
	}
	return errors.Join(api.HandlePart(r, "spyEach", read), api.HandlePart(r, "spyWindowed", read))
}

func (s spyPart) set(write bool) {
	s.mu.Lock()
	*s.write = write
	s.mu.Unlock()
}

// widgets counts the rows of the fixture's table the Organization the spy last read holds.
func (s spyPart) widgets(t *testing.T) int {
	t.Helper()
	s.mu.Lock()
	scope := *s.scope
	s.mu.Unlock()
	var n int
	err := wall.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		rows, err := fixturedb.New(tx).ListWidgets(ctx, scope.Organization().ID())
		n = len(rows)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// A kernel part's recorded read commits with its entry, and only with it: the entry is written in the read's transaction after
// the handler, and a read that wrote a row behind the wall does not commit, whether the door would then write the read's entry
// (which, as a record of the ledger, would otherwise clear the database's check at commit for the row) or not (a windowed read
// past the first of its minute, whose transaction then holds a row and no entry).
func TestAKernelPartsRecordedReadCommitsWithItsEntryAndNotWithout(t *testing.T) {
	spy := spyPart{mu: &sync.Mutex{}, write: new(bool), scope: new(tenancy.Scope)}
	w := newWorld(t, options{modules: []api.Module{spy}})
	if r := w.do(http.MethodGet, "/v1/organizations/acme/spy/each", "alice", ""); r.status != http.StatusOK {
		t.Fatalf("a read: %d %s", r.status, r.body)
	}
	if n := len(reads(w)); n != 1 {
		t.Fatalf("%d reads recorded for one read", n)
	}

	// A read recorded each time that wrote a row: the door would write its entry, and the read is still refused.
	spy.set(true)
	if r := w.do(http.MethodGet, "/v1/organizations/acme/spy/each", "alice", ""); r.status != http.StatusInternalServerError {
		t.Errorf("a read that wrote a row was answered: %d %s", r.status, r.body)
	}
	if n, rows := len(reads(w)), spy.widgets(t); n != 1 || rows != 0 {
		t.Errorf("after a read that wrote: %d reads recorded, %d rows kept", n, rows)
	}

	// A windowed read past the first of its minute writes no entry of its own; one that wrote a row is refused too.
	spy.set(false)
	for range api.ReadIndividually {
		if r := w.do(http.MethodGet, "/v1/organizations/acme/spy/windowed", "alice", ""); r.status != http.StatusOK {
			t.Fatalf("a windowed read: %d %s", r.status, r.body)
		}
	}
	recorded := len(reads(w))
	spy.set(true)
	if r := w.do(http.MethodGet, "/v1/organizations/acme/spy/windowed", "alice", ""); r.status != http.StatusInternalServerError {
		t.Errorf("a counted read that wrote a row was answered: %d %s", r.status, r.body)
	}
	if n, rows := len(reads(w)), spy.widgets(t); n != recorded || rows != 0 {
		t.Errorf("after a counted read that wrote: %d reads recorded (was %d), %d rows kept", n, recorded, rows)
	}
}
