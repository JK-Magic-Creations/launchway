package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The kinds of stored object that a module declares reach the blob part the server composes: an upload of the module's kind is
// made, and an upload of a kind nobody declared is refused as an unknown kind.
func TestAModulesBlobKindsReachTheBlobPart(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC))
	p, err := composePartsOf(t, clk, slog.New(slog.NewTextHandler(io.Discard, nil)), participants, append(modules(nil, "", ""), kindsModule{}))
	if err != nil {
		t.Fatal(err)
	}
	created, err := p.orgs.Create(actortest.Operator(t.Context(), uuid.New(), uuid.New()), uuid.New(), "kinds", "Kinds", "kinds-key")
	if err != nil {
		t.Fatal(err)
	}
	scope := admin.OrgScope(created.Organization)
	// Whether the store has a placement for the kind is the operator's to set; the part knows the kind or it does not.
	for kind, unknown := range map[string]bool{kindsModuleKind: false, "kinds-nobody-declared": true} {
		_, err = p.blob.CreateSession(actortest.User(t.Context(), uuid.New(), uuid.New()), scope, blob.SessionParams{Kind: kind, PlainSize: 10, Holder: blob.Holder{Name: "kinds", ID: uuid.New()}})
		if got := errors.Is(err, blob.ErrUnknownKind); got != unknown {
			t.Errorf("an upload of kind %s: %v, unknown kind is %t, want %t", kind, err, got, unknown)
		}
	}
}

// kindsModuleKind is the one kind of stored object the test module declares.
const kindsModuleKind = "kinds-note"

// kindsModule is a module that declares a kind of stored object and nothing else.
type kindsModule struct{}

func (kindsModule) Manifest() module.Manifest {
	return module.Manifest{
		Name:    "kinds",
		Explain: "Declares one kind of stored object, for the test that the kinds of a module reach the blob part.",
		Blobs:   []blob.KindDecl{{Kind: kindsModuleKind, Class: blob.ClassOperational, LifetimeDays: 30}},
		// It keeps nothing of its own, so it has nothing to refuse or erase.
		Participant: kindsParticipant{},
	}
}

type kindsParticipant struct{}

func (kindsParticipant) Refuse(context.Context, *work.Unit) error { return nil }

func (kindsParticipant) Erase(context.Context, *work.Erasure) (bool, error) { return true, nil }

func (kindsModule) Start(context.Context, *module.Kit) error { return nil }
