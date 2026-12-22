package module_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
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
	m := named("asker")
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
