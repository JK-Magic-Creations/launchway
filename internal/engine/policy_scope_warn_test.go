package engine

import (
	"errors"
	"github.com/jk-magic-creations/launchway/internal/policy"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// A policy whose scope names an environment that is not configured governs nothing there; a misspelled name is warned about when
// the policies are loaded, naming the policy and the name, and a pattern that matches a configured one is not.
func TestPolicyScopeNamingAnUnknownEnvironmentIsWarnedAbout(t *testing.T) {
	text := `policies:
  - name: only-push
    mode: enforce
    scope: { environments: [shop-prod, shop-prd, "shop-d*"] }
    rules:
      refs: { events: [push] }
`
	var buf syncBuffer
	clk := &clock{t: time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)}
	e, err := Open(Options{Database: testdb.New(t), LeaseTTL: ttl, Now: clk.Now, Environments: shopEnvs, Policy: PolicyOptions{Inline: mustPolicies(t, text)},
		Logger: slog.New(slog.NewTextHandler(&buf, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	log := buf.String()
	if !strings.Contains(log, "names an environment that is not configured") || !strings.Contains(log, "shop-prd") || !strings.Contains(log, "only-push") {
		t.Fatalf("no warning about the misspelled environment:\n%s", log)
	}
	if strings.Contains(log, "environment=shop-prod") || strings.Contains(log, "environment=shop-d*") {
		t.Fatalf("a warning about an environment that exists:\n%s", log)
	}
}

// A policy that says waivers: none is not waived by anyone, an administrator included; any other policy still is.
func TestNoWaiversPolicyRefusesEveryWaiver(t *testing.T) {
	text := `policies:
  - name: sealed
    mode: enforce
    waivers: none
    scope: { environments: [shop-prod] }
    rules: { tests: { min: 2 } }
  - name: open
    mode: enforce
    scope: { environments: [shop-prod] }
    rules: { tests: { min: 2 } }
`
	e, clk, _ := newPolicyEngine(t, shopEnvs, text)
	grant := func(name string) error {
		_, err := e.GrantWaiver(WaiverRequest{Project: "shop", Policy: name, Rule: policy.RuleTests, Reason: "hotfix",
			ExpiresAt: clk.Now().Add(time.Hour).UnixMilli(), Actor: "admin-ann"})
		return err
	}
	if err := grant("sealed"); !errors.Is(err, ErrForbidden) || !strings.Contains(err.Error(), "waivers: none") {
		t.Fatalf("a waiver of a policy that says waivers: none: %v", err)
	}
	if err := grant("open"); err != nil {
		t.Fatalf("a waiver of an ordinary policy: %v", err)
	}
}
