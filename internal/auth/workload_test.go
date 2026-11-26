package auth

import (
	"strings"
	"testing"
	"time"
)

func mustWorkload(t *testing.T, gs []WorkloadGrant, l WorkloadLimits) *WorkloadPolicy {
	t.Helper()
	p, err := NewWorkloadPolicy(gs, l)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWorkloadOffByDefault(t *testing.T) {
	for _, p := range []*WorkloadPolicy{nil, mustWorkload(t, nil, WorkloadLimits{})} {
		for _, perm := range WorkloadPermissions {
			for _, af := range []string{"dev", "staging", "production"} {
				if d := p.Allow("ann", []string{"devs"}, "shop", af, false, perm); d.Allowed || d.Why == "" {
					t.Errorf("%s on %s allowed or unexplained with no grants: %+v", perm, af, d)
				}
			}
		}
	}
}

func TestWorkloadMatrix(t *testing.T) {
	p := mustWorkload(t, []WorkloadGrant{
		{Group: "devs", Permissions: []string{AccessView, AccessForward, AccessShell, AccessDebug}, Airfields: []string{"dev-*"}},
		{Group: "watchers", Permissions: []string{AccessShell}, Airfields: []string{"dev-*"}, ReadOnly: true},
		{Group: "sre", Permissions: []string{AccessView, AccessShell}, Airfields: []string{"*"}},
		{User: "root", Permissions: []string{AccessShell, AccessForward}, Airfields: []string{"production"}, Projects: []string{"shop"}},
		{Group: "auditors", Permissions: []string{AccessView}, Airfields: []string{"production"}},
	}, WorkloadLimits{})
	type tc struct {
		user   string
		groups []string
		proj   string
		af     string
		prot   bool
		perm   string
		want   bool
		ro     bool
	}
	for i, c := range []tc{
		{"ann", []string{"devs"}, "shop", "dev-1", false, AccessShell, true, false},
		{"ann", []string{"devs"}, "shop", "dev-1", false, AccessDebug, true, false},
		{"ann", []string{"devs"}, "shop", "staging", false, AccessShell, false, false},
		{"ann", []string{"devs"}, "shop", "dev-1", false, "access.files", false, false},
		{"bob", []string{"watchers"}, "shop", "dev-1", false, AccessShell, true, true},
		{"bob", []string{"watchers"}, "shop", "dev-1", false, AccessForward, false, false},
		{"bob", []string{"watchers", "devs"}, "shop", "dev-1", false, AccessShell, true, false}, // a writable grant wins
		// a production Airfield: a wide pattern never reaches it
		{"cy", []string{"sre"}, "shop", "production", true, AccessShell, false, false},
		{"cy", []string{"sre"}, "shop", "production", true, AccessView, true, false},
		{"cy", []string{"sre"}, "shop", "staging", true, AccessShell, false, false}, // protected counts as production too
		{"root", nil, "shop", "production", true, AccessShell, true, false},
		{"root", nil, "other", "production", true, AccessShell, false, false}, // another project
		{"root", nil, "shop", "production", true, AccessDebug, false, false},
		{"root", nil, "shop", "production", true, AccessForward, true, false},
		{"dee", []string{"auditors"}, "shop", "production", true, AccessView, true, false},
		{"dee", []string{"auditors"}, "shop", "production", true, AccessShell, false, false},
		// a name that says production is treated so even when not marked protected
		{"cy", []string{"sre"}, "shop", "eu-prod", false, AccessShell, false, false},
		{"", nil, "shop", "dev-1", false, AccessShell, false, false},
	} {
		d := p.Allow(c.user, c.groups, c.proj, c.af, c.prot, c.perm)
		if d.Allowed != c.want || d.Allowed && d.ReadOnly != c.ro {
			t.Errorf("case %d %+v: got %+v", i, c, d)
		}
		if !d.Allowed && d.Why == "" {
			t.Errorf("case %d: refusal without words", i)
		}
	}
}

func TestWorkloadProductionNeedsAName(t *testing.T) {
	p := mustWorkload(t, []WorkloadGrant{{Group: "g", Permissions: []string{AccessShell}, Airfields: []string{"prod*"}}}, WorkloadLimits{})
	d := p.Allow("u", []string{"g"}, "x", "production", true, AccessShell)
	if d.Allowed || !strings.Contains(d.Why, "names production exactly") {
		t.Fatalf("a pattern reached production: %+v", d)
	}
}

func TestWorkloadValidation(t *testing.T) {
	for name, g := range map[string]WorkloadGrant{
		"both":    {Group: "a", User: "b", Permissions: []string{AccessView}, Airfields: []string{"x"}},
		"neither": {Permissions: []string{AccessView}, Airfields: []string{"x"}},
		"noperm":  {Group: "a", Airfields: []string{"x"}},
		"badperm": {Group: "a", Permissions: []string{"access.root"}, Airfields: []string{"x"}},
		"noaf":    {Group: "a", Permissions: []string{AccessView}},
		"badpat":  {Group: "a", Permissions: []string{AccessView}, Airfields: []string{"[x"}},
	} {
		if _, err := NewWorkloadPolicy([]WorkloadGrant{g}, WorkloadLimits{}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := NewWorkloadPolicy(nil, WorkloadLimits{Max: 9 * time.Hour}); err == nil {
		t.Error("a nine hour session was accepted")
	}
}

func TestWorkloadLimitsDefaults(t *testing.T) {
	l := (*WorkloadPolicy)(nil).LimitsOrDefault()
	if !l.Record || l.Idle != DefaultSessionIdle || l.Max != DefaultSessionMax || l.SessionsPerUser != DefaultUserSessions || l.ForwardBytes != DefaultForwardBytes {
		t.Fatalf("defaults: %+v", l)
	}
	p := mustWorkload(t, nil, WorkloadLimits{Idle: 3 * time.Hour, Max: time.Hour})
	if p.Limits.Idle != time.Hour {
		t.Fatalf("idle may not outlast the session: %+v", p.Limits)
	}
}
