package api_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// peekContract is a module whose reads are recorded: one names what it read, one does not.
const peekContract = `
tags:
  - name: peek
    description: Reads whose reading is recorded, for the tests of the framework.
x-launchway-permissions:
  peek.read:
    description: "Lets a member peek at the things of the Organization."
    held: organization
    roles: [owner]
paths:
  /v1/organizations/{organization}/peek/{thing}:
    get:
      operationId: peekThing
      summary: Read one thing and record the reading
      description: Returns the thing; the read is recorded in the Organization's ledger, with the thing as what was read.
      tags: [peek]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: read
      x-launchway-permission: peek.read
      x-launchway-recorded-read: windowed
      x-launchway-error-codes: [not_found]
      parameters:
        - $ref: "#/components/parameters/Organization"
        - name: thing
          in: path
          required: true
          description: The id of the thing.
          schema:
            type: string
            format: uuid
      responses:
        "200":
          description: The thing.
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Peeked"
              example:
                id: 0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10
        "404":
          $ref: "#/components/responses/NotFound"
  /v1/organizations/{organization}/peek:
    get:
      operationId: peekAll
      summary: Read everything and record the reading
      description: Returns nothing in particular; the read is recorded against the Organization.
      tags: [peek]
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: read
      x-launchway-permission: peek.read
      x-launchway-recorded-read: windowed
      x-launchway-error-codes: [not_found]
      parameters:
        - $ref: "#/components/parameters/Organization"
      responses:
        "200":
          description: Nothing in particular.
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
      description: What a peek read.
      additionalProperties: false
      required: [id]
      properties:
        id:
          type: string
          description: The id read.
`

type peekModule struct{}

type peeked struct {
	ID string `json:"id"`
}

func (peekModule) Name() string { return "peek" }

func (peekModule) Contract() contract.Fragment {
	return contract.Fragment{Name: "peek", Data: []byte(peekContract)}
}

func (peekModule) Register(r *api.Registry) error {
	return errors.Join(
		api.HandleOrg(r, "peekThing", func(_ context.Context, call *api.OrgCall, _ api.None) (peeked, error) {
			id, err := uuid.Parse(call.Path("thing"))
			if err != nil || id == uuid.Nil {
				return peeked{}, api.NewError("not_found", "No such thing.")
			}
			call.SetReadTarget("peek.thing", id)
			return peeked{ID: id.String()}, nil
		}),
		api.HandlePart(r, "peekAll", func(_ context.Context, call *api.PartCall, _ api.None) (peeked, error) {
			return peeked{ID: call.Scope.Organization().ID().String()}, nil
		}),
	)
}

// permissions records the permissions the server asked the Authorizer about, by operation.
type permissions struct {
	api.Authorizer
	mu   sync.Mutex
	seen map[string]string
}

func (p *permissions) Authorize(ctx context.Context, req api.AuthzRequest) error {
	p.mu.Lock()
	p.seen[req.OperationID] = req.Permission
	p.mu.Unlock()
	return p.Authorizer.Authorize(ctx, req)
}

// failingReads is a Recorder that refuses the entry of a recorded read, and writes the rest.
type failingReads struct{ entry.Recorder }

func (f failingReads) Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error {
	if e.Kind == api.KindRead {
		return errors.New("the ledger refuses")
	}
	return f.Recorder.Record(ctx, tx, scope, e)
}

func reads(w *world) []entry.Row {
	var out []entry.Row
	for _, r := range w.rec.Entries() {
		if r.Kind == api.KindRead {
			out = append(out, r)
		}
	}
	return out
}

func TestARecordedReadIsInTheLedgerBeforeItIsAnswered(t *testing.T) {
	perms := &permissions{seen: map[string]string{}}
	w := newWorld(t, options{modules: []api.Module{peekModule{}}, tweak: func(w *world, cfg *api.Config) {
		perms.Authorizer = w.authz
		cfg.Authorizer = perms
	}})
	thing := uuid.New()
	if r := w.do(http.MethodGet, "/v1/organizations/acme/peek/"+thing.String(), "alice", ""); r.status != http.StatusOK {
		t.Fatalf("peek: %d %s", r.status, r.body)
	}
	if r := w.do(http.MethodGet, "/v1/organizations/acme/peek", "alice", ""); r.status != http.StatusOK {
		t.Fatalf("peek all: %d %s", r.status, r.body)
	}
	got := reads(w)
	if len(got) != 2 {
		t.Fatalf("%d reads recorded", len(got))
	}
	acme := got[1].OrgID
	if got[0].Target != (entry.Ref{Kind: "peek.thing", ID: thing}) || got[0].Operation != "peekThing" || got[0].Actor.Ref != pid("alice") || got[0].Request == "" {
		t.Errorf("the read of a thing was recorded as %+v", got[0])
	}
	if got[1].Target != entry.TargetOfCall(acme) || got[1].Operation != "peekAll" {
		t.Errorf("the read of everything was recorded as %+v", got[1])
	}
	perms.mu.Lock()
	if perms.seen["peekThing"] != "peek.read" || perms.seen["peekAll"] != "peek.read" {
		t.Errorf("the Authorizer was asked about %v", perms.seen)
	}
	perms.mu.Unlock()

	// A read that is refused, or that fails, is no read: nothing is recorded of it as one.
	for _, c := range []struct {
		path, who string
		status    int
	}{
		{"/v1/organizations/globex/peek/" + thing.String(), "alice", http.StatusNotFound},
		{"/v1/organizations/acme/peek/" + uuid.Nil.String(), "alice", http.StatusNotFound},
	} {
		if r := w.do(http.MethodGet, c.path, c.who, ""); r.status != c.status {
			t.Errorf("%s: %d", c.path, r.status)
		}
	}
	if n := len(reads(w)); n != 2 {
		t.Errorf("%d reads recorded after a refusal and a failure", n)
	}
}

func TestARecordedReadThatCannotBeRecordedIsNotAnswered(t *testing.T) {
	w := newWorld(t, options{modules: []api.Module{peekModule{}}, tweak: func(w *world, cfg *api.Config) {
		cfg.Recorder = failingReads{w.rec}
	}})
	thing := uuid.New()
	r := w.do(http.MethodGet, "/v1/organizations/acme/peek/"+thing.String(), "alice", "")
	if r.status != http.StatusInternalServerError || r.code(t) != "internal_error" {
		t.Fatalf("got %d %s", r.status, r.body)
	}
	if bytes.Contains(r.body, []byte(thing.String())) {
		t.Errorf("the answer holds what was read: %s", r.body)
	}
}

// sameTx is the memory ledger with one more thing: it keeps the transaction the entry of a recorded read was written in.
type sameTx struct {
	*recordtest.MemoryRecorder
	mu  sync.Mutex
	got tenancy.Tx
}

func (s *sameTx) Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error {
	if e.Kind == api.KindRead {
		s.mu.Lock()
		s.got = tx
		s.mu.Unlock()
	}
	return s.MemoryRecorder.Record(ctx, tx, scope, e)
}

// txPeek is the peek module that keeps a way to ask whether a transaction is the one its handler's unit of work runs in: the
// handler holds the unit's guarded handle, never the transaction itself, so the question is the kernel's (tenancy.CheckedUnit).
type txPeek struct {
	peekModule
	mu   *sync.Mutex
	same *func(tenancy.Tx) bool
}

func (m txPeek) Register(r *api.Registry) error {
	keep := func(ctx context.Context, call *api.PartCall, _ api.None) (peeked, error) {
		m.mu.Lock()
		*m.same = func(tx tenancy.Tx) bool { return tenancy.CheckedUnit(ctx, tx) }
		m.mu.Unlock()
		return peeked{ID: call.Scope.Organization().ID().String()}, nil
	}
	return errors.Join(api.HandlePart(r, "peekThing", keep), api.HandlePart(r, "peekAll", keep))
}

func TestTheEntryOfARecordedReadIsWrittenInTheReadsOwnTransaction(t *testing.T) {
	var same func(tenancy.Tx) bool
	mod := txPeek{mu: &sync.Mutex{}, same: &same}
	rec := &sameTx{}
	w := newWorld(t, options{modules: []api.Module{mod}, tweak: func(w *world, cfg *api.Config) {
		rec.MemoryRecorder = w.rec
		cfg.Recorder = rec
	}})
	if r := w.do(http.MethodGet, "/v1/organizations/acme/peek", "alice", ""); r.status != http.StatusOK {
		t.Fatalf("peek all: %d %s", r.status, r.body)
	}
	mod.mu.Lock()
	rec.mu.Lock()
	defer rec.mu.Unlock()
	defer mod.mu.Unlock()
	if same == nil || rec.got == nil || !same(rec.got) {
		t.Errorf("the entry of the read was written in %p, not in the transaction the read ran in", rec.got)
	}
}
