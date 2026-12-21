package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/examplemodule"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

type doorAuthn struct{}

func (doorAuthn) AuthenticateTransport(_ context.Context, header string) (api.Principal, error) {
	if header == "Bearer x" {
		return api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
	}
	return api.Principal{}, api.ErrUnauthenticated
}

type doorAuthz struct{}

func (doorAuthz) Authorize(context.Context, api.AuthzRequest) error { return nil }

// The server makes the door of every protocol a started module declared, from the same parts the Git door is made from, and a module that
// declared none adds none.
func TestTheServerMakesAndMountsTheDoorOfEveryProtocolAModuleDeclared(t *testing.T) {
	started := moduletest.Start(t, examplemodule.Module{})
	keys := crypttest.New(t)
	participants := append([]tenancy.Participant{keys.Participant()}, started.Set.Participants(clock.NewFake(time.Now()))...)
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: participants}, wall.SourceOf(example.Name, example.Migrations()))
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	rec := recordtest.Memory()
	if err := errors.Join(api.DeclareKinds(rec.Registry()), started.Set.DeclareKinds(rec.Registry())); err != nil {
		t.Fatal(err)
	}
	var bookkeeping []work.Bookkeeping
	for _, m := range started.Set.Manifests() {
		bookkeeping = append(bookkeeping, m.Bookkeeping...)
	}
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	deps := protocolDeps{cell: cell, authn: doorAuthn{}, authz: doorAuthz{}, rec: rec, units: wall.Checker(t, cell, bookkeeping...), clock: clk,
		log: slog.New(slog.NewTextHandler(io.Discard, nil)), limiter: api.NewTokenBucket(clk, api.DefaultBuckets())}
	mounts, err := protocolMounts(started.Started, deps)
	if err != nil || len(mounts) != 1 || mounts[0].Prefix != examplemodule.ProtocolPrefix {
		t.Fatalf("the mounts: %+v, %v", mounts, err)
	}
	post := func(auth, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://server.test/v2/acme/notes", strings.NewReader(body))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		res := httptest.NewRecorder()
		mounts[0].Handler.ServeHTTP(res, req)
		return res
	}
	if res := post("Bearer x", "one note"); res.Code != http.StatusCreated {
		t.Errorf("a note through the mounted door: %d %q", res.Code, res.Body.String())
	}
	if res := post("", "one note"); res.Code != http.StatusUnauthorized {
		t.Errorf("a note with no credential: %d", res.Code)
	}
	none, err := protocolMounts(moduletest.Start(t).Started, deps)
	if err != nil || len(none) != 0 {
		t.Errorf("a set of modules with no protocol: %+v, %v", none, err)
	}
	bad := deps
	bad.rec = nil
	if _, err = protocolMounts(started.Started, bad); err == nil {
		t.Error("a door was made with no recorder")
	}
}
