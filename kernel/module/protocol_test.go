package module_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
)

func serveNothing(http.ResponseWriter, *http.Request, *api.ProtocolCall) {}

func refuseNothing(http.ResponseWriter, *http.Request, api.ProtocolRefusal) {}

func door(prefix string) api.ProtocolDecl {
	return api.ProtocolDecl{Prefix: prefix, Handle: serveNothing, Refuse: refuseNothing,
		Routes: []api.ProtocolRoute{{Name: "version", Pattern: "", Methods: []string{http.MethodGet}, Anonymous: true}}}
}

func protocolModule(name, prefix string) plain {
	return plain{man: named(name).man, start: func(_ context.Context, k *module.Kit) error { return k.Protocol(door(prefix)) }}
}

func TestAModuleThatDeclaredAProtocolDoorHasItGivenToTheWiringAndOthersHaveNone(t *testing.T) {
	set, err := module.Load(protocolModule("notes", "/v2"), named("other"))
	if err != nil {
		t.Fatal(err)
	}
	started, err := set.Start(t.Context(), deps())
	if err != nil {
		t.Fatal(err)
	}
	doors := started.Protocols()
	if len(doors) != 1 || doors[0].Module != "notes" || doors[0].Decl.Prefix != "/v2" || len(doors[0].Decl.Routes) != 1 {
		t.Fatalf("the doors: %+v, want the one of notes", doors)
	}
}

func TestTwoModulesThatDeclareDoorsThatAnswerTheSameAddressesDoNotStart(t *testing.T) {
	for name, try := range map[string][2]string{
		"the same prefix":           {"/v2", "/v2"},
		"a prefix inside the other": {"/v2", "/v2/x"},
		"the other way round":       {"/v2/x", "/v2"},
	} {
		set, err := module.Load(protocolModule("notes", try[0]), protocolModule("other", try[1]))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = set.Start(t.Context(), deps()); !errors.Is(err, module.ErrStart) {
			t.Errorf("%s: start = %v, want ErrStart", name, err)
		}
	}
}

func TestAModuleCannotTakeAPrefixThatIsNotOnTheKernelsList(t *testing.T) {
	for _, prefix := range []string{"/oci", "/v3", "/v1", "/", "", "v2"} {
		set, err := module.Load(protocolModule("notes", prefix))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = set.Start(t.Context(), deps()); !errors.Is(err, module.ErrStart) {
			t.Errorf("a door at %q: start = %v, want ErrStart", prefix, err)
		}
	}
}

func TestADoorThatIsNotBoundWhereItBelongsRefusesTheStart(t *testing.T) {
	var kept *module.Kit
	cases := map[string]func(k *module.Kit) error{
		"a door twice":           func(k *module.Kit) error { return errors.Join(k.Protocol(door("/v2")), k.Protocol(door("/v2"))) },
		"the API's prefix":       func(k *module.Kit) error { return k.Protocol(door("/v1")) },
		"no handler":             func(k *module.Kit) error { d := door("/v2"); d.Handle = nil; return k.Protocol(d) },
		"a route that cannot be": func(k *module.Kit) error { d := door("/v2"); d.Routes[0].Methods = nil; return k.Protocol(d) },
		"a door after the start": func(k *module.Kit) error { kept = k; return nil },
	}
	for name, fn := range cases {
		if _, err := bind(t, fn); name != "a door after the start" && !errors.Is(err, module.ErrStart) {
			t.Errorf("%s: start = %v, want ErrStart", name, err)
		}
	}
	if err := kept.Protocol(door("/v2")); !errors.Is(err, module.ErrStart) {
		t.Errorf("a door bound after the start: %v", err)
	}
}

func TestARouteMayNameOnlyThePermissionsItsOwnModulesContractDeclares(t *testing.T) {
	const own = `x-launchway-permissions:
  notes.read:
    description: "Lets a member read the notes of the Organization."
    held: organization
    roles: [developer, owner]
`
	for name, try := range map[string]struct {
		route    api.ProtocolRoute
		contract string
		refused  bool
	}{
		"its own":                     {api.ProtocolRoute{Permission: "notes.read"}, own, false},
		"one borrowed from the core":  {api.ProtocolRoute{Permission: "organization.read"}, own, true},
		"one borrowed as a further":   {api.ProtocolRoute{Permission: "notes.read", Permissions: []string{"vault.read"}}, own, true},
		"one of a module of no words": {api.ProtocolRoute{Permission: "notes.read"}, "", true},
		"a contract that is no tree":  {api.ProtocolRoute{Permission: "notes.read"}, "\t:", true},
	} {
		decl := door("/v2")
		route := try.route
		route.Name, route.Pattern, route.Methods = "notes", "{org}/notes", []string{http.MethodGet}
		decl.Routes = []api.ProtocolRoute{route}
		var got error
		m := with("notes", func(m *module.Manifest) { m.Contract = []byte(try.contract) })
		m.start = func(_ context.Context, k *module.Kit) error {
			got = k.Protocol(decl)
			return got
		}
		set, err := module.Load(m)
		if err != nil {
			continue // a contract that is refused when the set is loaded never reaches the door
		}
		if _, err = set.Start(t.Context(), deps()); err != nil && !errors.Is(err, module.ErrStart) {
			t.Errorf("%s: %v", name, err)
		}
		if errors.Is(got, module.ErrStart) != try.refused || (!try.refused && got != nil) {
			t.Errorf("%s: %v, want refused %v", name, got, try.refused)
		}
	}
}
