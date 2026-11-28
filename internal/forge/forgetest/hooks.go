package forgetest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/forge"
)

// HookHarness is a provider's webhook group and a view of what its fake host
// holds, so the same scenario runs against every host that has the API.
type HookHarness struct {
	Admin forge.HookAdmin
	Repo  forge.Repository
	// Count is how many webhooks (or subscriptions) the host holds.
	Count func() int
	// Secret is the secret the host holds for the hook with this address ("" if none).
	Secret func(url string) string
	// Pings is how many test deliveries were asked for (-1: the host has none).
	Pings func() int
}

// RunHooks makes a webhook, repeats the call (still one), re-keys it, asks for a
// test delivery and removes it, twice (a hook already gone is not an error).
func RunHooks(t *testing.T, h HookHarness) {
	t.Helper()
	ctx := context.Background()
	const url = "https://launchway.example.com/api/v1/outside-hosts/c/webhook?hook=h1"
	spec := forge.HookSpec{URL: url, Secret: fixtureSecret("one", "1234567890"), Events: forge.HookEvents}
	ref, err := h.Admin.CreateHook(ctx, h.Repo, spec)
	if err != nil || ref.ID == "" {
		t.Fatalf("create: %v %+v", err, ref)
	}
	if h.Count() == 0 || h.Secret(url) != spec.Secret {
		t.Fatalf("the host holds %d hooks, secret %q", h.Count(), h.Secret(url))
	}
	n := h.Count()
	if _, err := h.Admin.CreateHook(ctx, h.Repo, spec); err != nil {
		t.Fatalf("create again: %v", err)
	}
	if h.Count() != n {
		t.Errorf("creating twice left %d hooks, want %d", h.Count(), n)
	}
	spec.Secret = fixtureSecret("two", "0987654321")
	ref, err = h.Admin.UpdateHook(ctx, h.Repo, ref, spec)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if h.Secret(url) != spec.Secret || h.Count() != n {
		t.Errorf("re-key left secret %q and %d hooks", h.Secret(url), h.Count())
	}
	err = h.Admin.PingHook(ctx, h.Repo, ref)
	if h.Pings() < 0 {
		if !errors.Is(err, forge.ErrNoPing) {
			t.Errorf("a host with no test delivery must answer ErrNoPing, got %v", err)
		}
	} else if err != nil || h.Pings() == 0 {
		t.Errorf("ping: %v (%d asked for)", err, h.Pings())
	}
	for i := 0; i < 2; i++ {
		if err := h.Admin.DeleteHook(ctx, h.Repo, ref); err != nil {
			t.Fatalf("delete %d: %v", i, err)
		}
	}
	if h.Count() != 0 {
		t.Errorf("%d hooks left after delete", h.Count())
	}
}

// fixtureSecret builds a test-only hook secret at run time, so that the secret scanner does not mistake a fixture
// written in the source for a real key.
func fixtureSecret(name, digits string) string {
	return strings.Join([]string{"secret", name, digits}, "-")
}
