package module_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Until the server sets the authorizer a module's question is an error, never yes; after, it is the authorizer's answer.
func TestTheLateAuthorizerAnswersOnlyOnceItIsSet(t *testing.T) {
	var late module.LateAuthorizer
	if err := late.Authorize(t.Context(), api.AuthzRequest{Permission: "p.read"}); !errors.Is(err, module.ErrAuthorize) {
		t.Fatalf("before it is set: %v", err)
	}
	if err := late.Set(authzFunc(func(_ context.Context, req api.AuthzRequest) error {
		if req.Permission == "p.read" {
			return nil
		}
		return api.ErrDenied
	})); err != nil {
		t.Fatal(err)
	}
	if err := late.Set(authzFunc(func(context.Context, api.AuthzRequest) error { return nil })); !errors.Is(err, module.ErrAuthorize) {
		t.Errorf("the authorizer was replaced: %v", err)
	}
	if err := late.Authorize(t.Context(), api.AuthzRequest{Permission: "p.read"}); err != nil {
		t.Errorf("a permission that is held: %v", err)
	}
	if err := late.Authorize(t.Context(), api.AuthzRequest{Permission: "p.write"}); !errors.Is(err, api.ErrDenied) {
		t.Errorf("a permission that is not: %v", err)
	}
}

type authzFunc func(context.Context, api.AuthzRequest) error

func (f authzFunc) Authorize(ctx context.Context, req api.AuthzRequest) error { return f(ctx, req) }

func (f authzFunc) AuthorizeIn(ctx context.Context, _ *work.Unit, req api.AuthzRequest) error {
	return f.Authorize(ctx, req)
}

// A module that was given no way to ask, or whose unit acts as the system, cannot ask: the question is an error and not an answer.
func TestAModuleWithNoAuthorizerOrASystemActorCannotAsk(t *testing.T) {
	var kit *module.Kit
	m := with("asker", func(m *module.Manifest) { m.Asks = []string{"p.read"} })
	m.start = func(_ context.Context, k *module.Kit) error { kit = k; return nil }
	set, err := module.Load(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = set.Start(t.Context(), deps()); err != nil {
		t.Fatal(err)
	}
	if _, err = kit.Authorize(t.Context(), (*work.Unit)(nil), "p.read"); !errors.Is(err, module.ErrAuthorize) {
		t.Errorf("no authorizer: %v", err)
	}
	d := deps()
	d.Authorizer = authzFunc(func(context.Context, api.AuthzRequest) error { return nil })
	set, err = module.Load(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = set.Start(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	if held, err := kit.Authorize(t.Context(), (*work.Unit)(nil), "p.read"); held || !errors.Is(err, module.ErrAuthorize) {
		t.Errorf("a unit with no actor: %v %v", held, err)
	}
}

type membersToo struct{ authzFunc }

func (membersToo) MemberHolds(_ context.Context, _ *work.Unit, _ uuid.UUID, permission string) (bool, error) {
	return permission == "p.read", nil
}

// What another member holds is asked of the server's authorizer. With none set, or one that cannot say, the question is an error, never no.
func TestAModuleAsksWhatAnotherMemberHolds(t *testing.T) {
	yes := authzFunc(func(context.Context, api.AuthzRequest) error { return nil })
	start := func(a api.UnitAuthorizer) *module.Kit {
		t.Helper()
		var kit *module.Kit
		m := named("asker")
		m.start = func(_ context.Context, k *module.Kit) error { kit = k; return nil }
		set, err := module.Load(m)
		if err != nil {
			t.Fatal(err)
		}
		d := deps()
		d.Authorizer = a
		if _, err = set.Start(t.Context(), d); err != nil {
			t.Fatal(err)
		}
		return kit
	}
	var unset, given, cannot module.LateAuthorizer
	if err := errors.Join(given.Set(membersToo{yes}), cannot.Set(yes)); err != nil {
		t.Fatal(err)
	}
	for name, a := range map[string]api.UnitAuthorizer{"none": nil, "one that is not set": &unset, "one that cannot say": &cannot, "one that cannot say, directly": yes} {
		if held, err := start(a).MemberHolds(t.Context(), nil, uuid.New(), "p.read"); held || !errors.Is(err, module.ErrAuthorize) {
			t.Errorf("%s: %v %v", name, held, err)
		}
	}
	for permission, want := range map[string]bool{"p.read": true, "p.write": false} {
		if held, err := start(&given).MemberHolds(t.Context(), nil, uuid.New(), permission); held != want || err != nil {
			t.Errorf("%s: %v %v", permission, held, err)
		}
	}
}

// A module is answered about the permissions its manifest names and about no other, whatever the Authorizer would say.
func TestAModuleAsksOnlyForWhatItsManifestNames(t *testing.T) {
	var kit *module.Kit
	m := with("asker", func(m *module.Manifest) { m.Asks = []string{"p.read"} })
	m.start = func(_ context.Context, k *module.Kit) error { kit = k; return nil }
	set, err := module.Load(m)
	if err != nil {
		t.Fatal(err)
	}
	d := deps()
	d.Authorizer = authzFunc(func(context.Context, api.AuthzRequest) error { return nil })
	d.Organizations = noOrganizations{}
	if _, err = set.Start(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	who := entry.Actor{Kind: entry.ActorPerson, Ref: uuid.New(), Via: entry.ViaToken}
	if _, err = kit.AuthorizeFor(t.Context(), who, "acme", "p.write"); !errors.Is(err, module.ErrAuthorize) || !strings.Contains(err.Error(), "p.write") {
		t.Errorf("a permission the manifest does not name: %v", err)
	}
	if _, err = kit.AuthorizeFor(t.Context(), who, "acme", "p.read"); !errors.Is(err, errNoOrganization) {
		t.Errorf("one it names comes to the Organization: %v", err)
	}
}

var errNoOrganization = errors.New("no such Organization")

type noOrganizations struct{}

func (noOrganizations) Organization(context.Context, string) (tenancy.Organization, error) {
	return tenancy.Organization{}, errNoOrganization
}

func (noOrganizations) Scope(tenancy.Organization) tenancy.Scope { return tenancy.Scope{} }

// notesContract is a contract with one permission and one operation that names it and carries the safety given.
func notesContract(safety string) []byte {
	return []byte(`x-launchway-permissions:
  notes.keep:
    description: Keeps notes.
    held: organization
    roles: [owner]
paths:
  /v1/organizations/{organization}/notes:
    post:
      operationId: notesKeep
      summary: Keep a note
      x-launchway-class: default
      x-launchway-scope: organization
      x-launchway-auth: required
      x-launchway-permission: notes.keep
      x-launchway-idempotency: none
      x-launchway-concurrency: none
      x-launchway-safety: ` + safety + `
      parameters:
        - $ref: "#/components/parameters/Organization"
      responses:
        "204":
          description: Kept.
`)
}

// There is one answer to whether something is a decision. An operation whose permission is one is marked so, or the endpoint for agents would
// offer it as a tool; and a permission that guards a decision is not asked for inside other work unless it is declared as one, or a tool
// would come to the decision that way. Each is found when the modules are loaded, which every build and every start does.
func TestAModuleDoesNotLoadWhenItsMarksAndItsQuestionsDisagree(t *testing.T) {
	keep := []string{"notes.keep"}
	for name, c := range map[string]struct {
		safety          string
		decisions, asks []string
		loads           bool
	}{
		"a decision that is marked":                        {"decision", keep, nil, true},
		"a decision that is marked and asked for":          {"decision", keep, keep, true},
		"no decision, asked for":                           {"change", nil, keep, true},
		"a decision whose operation is marked change":      {"change", keep, nil, false},
		"a decision whose operation is marked destructive": {"destructive", keep, nil, false},
		"a guard of a decision, asked for":                 {"decision", nil, keep, false},
		"a permission of its own it does not declare":      {"change", nil, []string{"notes.lose"}, false},
		"a permission of a module that is not here":        {"change", nil, []string{"billing.pay"}, true},
	} {
		_, err := module.Load(with("notes", func(m *module.Manifest) {
			m.Contract, m.Decisions, m.Asks = notesContract(c.safety), c.decisions, c.asks
		}))
		if c.loads && err != nil || !c.loads && !errors.Is(err, module.ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The one who asks may be another module than the one the permission is of.
	if _, err := module.Load(with("notes", func(m *module.Manifest) { m.Contract = notesContract("decision") }),
		with("other", func(m *module.Manifest) { m.Asks = keep })); !errors.Is(err, module.ErrManifest) {
		t.Errorf("another module asks for the guard of a decision: %v", err)
	}
}
