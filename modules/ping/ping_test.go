package ping

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// user7 is the uuid of the caller of these tests.
var user7 = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60")

func orgCall(who uuid.UUID) *api.OrgCall {
	return &api.OrgCall{Call: &api.Call{Principal: api.Principal{ID: who}}, Scope: tenancy.Scope{}}
}

func TestTheHandlersAnswerFromTheCallAndTheScope(t *testing.T) {
	call := orgCall(user7)
	who, err := whoami(t.Context(), call, api.None{})
	if err != nil || who.Principal != user7.String() {
		t.Errorf("whoami: %+v, %v", who, err)
	}
	echoed, err := echo(t.Context(), call, EchoRequest{Message: "hi"})
	if err != nil || echoed.Message != "hi" || echoed.Principal != user7.String() {
		t.Errorf("echo: %+v, %v", echoed, err)
	}
}

func TestTheModuleBindsEachOperationOnceAndNamesItself(t *testing.T) {
	r := api.NewRegistry()
	if err := (Module{}).Register(r); err != nil {
		t.Fatal(err)
	}
	if err := (Module{}).Register(r); !errors.Is(err, api.ErrRegistry) {
		t.Errorf("a second registration: %v", err)
	}
	if (Module{}).Name() != "ping" || len((Module{}).Contract().Data) == 0 {
		t.Error("the module does not name itself or carry its contract")
	}
}
