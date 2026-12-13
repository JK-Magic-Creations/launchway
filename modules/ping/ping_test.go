package ping

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// user7 is the uuid of the caller of these tests.
var user7 = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60")

func TestTheHandlersAnswerFromTheCallAndTheUnit(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "acme")
	units := worktest.Units{Module: "ping", Recorder: recordtest.Memory(), Checker: worktest.Checker(t, cell)}
	err := units.Do(t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error {
		call := &api.OrgCall{Call: &api.Call{Principal: api.Principal{ID: user7}}, Unit: u}
		who, err := whoami(ctx, call, api.None{})
		if err != nil || who.Principal != user7.String() || who.Organization.Slug != "acme" || who.Organization.ID != scope.Organization().ID().String() {
			t.Errorf("whoami: %+v, %v", who, err)
		}
		echoed, err := echo(ctx, call, EchoRequest{Message: "hi"})
		if err != nil || echoed.Message != "hi" || echoed.Principal != user7.String() || echoed.Organization != "acme" {
			t.Errorf("echo: %+v, %v", echoed, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheModuleBindsEachOperationOnceAndNamesItself(t *testing.T) {
	started := moduletest.Start(t, Module{})
	mods := started.API()
	if len(mods) != 1 || mods[0].Name() != "ping" || len(mods[0].Contract().Data) == 0 {
		t.Fatalf("the module does not name itself or carry its contract: %+v", mods)
	}
	r := api.NewRegistry()
	if err := mods[0].Register(r); err != nil {
		t.Fatal(err)
	}
	if err := mods[0].Register(r); !errors.Is(err, api.ErrRegistry) {
		t.Errorf("a second registration: %v", err)
	}
	for _, op := range []string{"ping", "whoami", "echo", "watch"} {
		if api.Owners(r)[op] != "ping" {
			t.Errorf("operation %s is bound by %q", op, api.Owners(r)[op])
		}
	}
}
