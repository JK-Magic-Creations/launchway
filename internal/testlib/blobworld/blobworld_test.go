package blobworld_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/blobworld"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/examplemodule"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// writer is the one caller of the test, who may do everything.
type writer struct{ id uuid.UUID }

func (w writer) AuthenticateTransport(context.Context, string) (api.Principal, error) {
	return api.Principal{ID: w.id, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
}

func (writer) Authorize(context.Context, api.AuthzRequest) error { return nil }

func (writer) AuthorizeIn(context.Context, *work.Unit, api.AuthzRequest) error { return nil }

// A module that keeps bytes is started on a cell that keeps them: what a caller sends through the module's door is stored and reads
// back, the world's clock stands at the time asked for, the caller's change to the configuration of blob storage is made, and the
// deletion of an Organization goes through blob storage's part in it to its end.
func TestAModuleStartedInTheWorldKeepsBytesAndItsOrganizationCanBeDeleted(t *testing.T) {
	now := time.Now()
	caller := writer{uuid.New()}
	var stores string
	world := blobworld.New(t, examplemodule.Module{}, caller, now, func(c *blob.Config) { stores = c.DefaultStore })
	if !world.Clock.Now().Equal(now) || stores == "" || world.Queue == nil {
		t.Fatalf("the world's clock says %v (asked for %v), the change to the configuration saw the store %q", world.Clock.Now(), now, stores)
	}
	scope := world.Organization(t, "acme")
	keepAndReadBack(t, doorOf(t, world, caller), "bytes a module keeps")
	deleteToTheEnd(t, world, scope.Organization().ID())
}

// request asks the module's door and answers what it said.
type request func(method, path string, headers map[string]string, body string) *httptest.ResponseRecorder

// doorOf is the module's door as the server makes it, asked by the caller.
func doorOf(t *testing.T, world *blobworld.World, caller writer) request {
	t.Helper()
	doors := world.Started.Protocols()
	if len(doors) != 1 {
		t.Fatalf("%d doors", len(doors))
	}
	door, err := api.NewProtocol(api.ProtocolConfig{Module: doors[0].Module, ProtocolDecl: doors[0].Decl, Organizations: api.CellOrganizations(world.Cell),
		Authenticator: caller, Authorizer: caller, Recorder: world.Recorder, Units: world.Units, Clock: world.Clock,
		// The door's prefix is a word no Organization can hold, which the server is asked of tenancy.
		Reserved: func(string) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	return func(method, path string, headers map[string]string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, "https://registry.example.com"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer x")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res := httptest.NewRecorder()
		door.ServeHTTP(res, req)
		return res
	}
}

// keepAndReadBack uploads the data through the door and reads it back.
func keepAndReadBack(t *testing.T, do request, data string) {
	t.Helper()
	begun := do(http.MethodPost, "/v2/acme/uploads", nil, "")
	path, lease := begun.Header().Get("Location"), begun.Header().Get(examplemodule.HeaderLease)
	if begun.Code != http.StatusAccepted || path == "" {
		t.Fatalf("start an upload: %d %q", begun.Code, begun.Body.String())
	}
	if res := do(http.MethodPatch, path, map[string]string{examplemodule.HeaderLease: lease, examplemodule.HeaderOffset: "0"}, data); res.Code != http.StatusAccepted {
		t.Fatalf("send the bytes: %d %q", res.Code, res.Body.String())
	}
	sum := sha256.Sum256([]byte(data))
	commit := map[string]string{examplemodule.HeaderLease: lease, examplemodule.HeaderSize: strconv.Itoa(len(data)), examplemodule.HeaderDigest: hex.EncodeToString(sum[:])}
	if res := do(http.MethodPut, path, commit, ""); res.Code != http.StatusCreated {
		t.Fatalf("commit: %d %q", res.Code, res.Body.String())
	}
	if res := do(http.MethodGet, path+"/content", nil, ""); res.Code != http.StatusOK || res.Body.String() != data {
		t.Fatalf("read back: %d %q", res.Code, res.Body.String())
	}
}

// deleteToTheEnd deletes the Organization and sweeps it until there is nothing left, past the wait before stored bytes are erased.
func deleteToTheEnd(t *testing.T, world *blobworld.World, id uuid.UUID) {
	t.Helper()
	op := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	if _, err := world.Cell.BeginDeletion(op, id); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		done, err := wall.SweepBatches(op, world.Cell, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		if done {
			return
		}
		world.Clock.Advance(world.Blobs.ErasureFence())
	}
	t.Error("the deletion did not end")
}
