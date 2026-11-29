package api

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/runner"
)

// The wall, stage S5 (schema 90): an Organization's cache policy and its Runners' roster are its own. Organizations A (acme)
// and B (bravo) each set a policy and enrol a runner of the same name; an empty control (empty) has neither.

func TestTheCachePolicyAndRosterOfOneOrganizationAreNotVisibleToAnother(t *testing.T) {
	e := newWallEnv(t)
	// A and B set different defaults; each reads its own back, the control reads the built-in one.
	e.mustAs(t, "acme", "PUT", "/api/v1/cache-policy", `{"enabled":true,"max_project_gib":3,"max_entry_gib":1,"idle_days":11,"max_age_days":9}`)
	e.mustAs(t, "bravo", "PUT", "/api/v1/cache-policy", `{"enabled":false,"max_project_gib":7,"max_entry_gib":2,"idle_days":22,"max_age_days":8}`)
	type policy struct {
		Enabled       bool    `json:"enabled"`
		MaxProjectGiB float64 `json:"max_project_gib"`
		IdleDays      int     `json:"idle_days"`
		Source        string  `json:"source"`
	}
	read := func(base string) policy {
		var p policy
		if err := json.Unmarshal([]byte(e.mustAs(t, base, "GET", "/api/v1/cache-policy", "")), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := read("acme"); !p.Enabled || p.MaxProjectGiB != 3 || p.IdleDays != 11 || p.Source != "installation" {
		t.Errorf("A's policy: %+v", p)
	}
	if p := read("bravo"); p.Enabled || p.MaxProjectGiB != 7 || p.IdleDays != 22 {
		t.Errorf("B's policy: %+v", p)
	}
	if p := read("empty"); p.Source != "default" || p.IdleDays == 11 || p.IdleDays == 22 {
		t.Errorf("the control's policy: %+v", p)
	}
	// The default Organization's own policy is another row again: A's change did not reach it.
	if v, err := e.eng.CachePolicyInstallation(); err != nil || v.Source != "default" {
		t.Errorf("the default Organization's policy after A and B set theirs: %+v %v", v, err)
	}

	// A runner enrolled in A and one in B; each Organization lists its own, the control none.
	for _, base := range []string{"acme", "bravo"} {
		_, secret := e.joinTokenOf(t, base)
		hc := e.runnerHTTP(base)
		if _, err := runner.Join(t.Context(), hc, e.runnerURL(base), secret, filepath.Join(t.TempDir(), base), base, runner.JoinFacts{Name: base, OS: "linux", Arch: "amd64", Version: "t", Executor: "host"}); err != nil {
			t.Fatalf("enrolling in %s: %v", base, err)
		}
	}
	list := func(base string) []engine.RunnerView {
		var out []engine.RunnerView
		if err := json.Unmarshal([]byte(e.mustAs(t, base, "GET", "/api/v1/runners", "")), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	la, lb, lc := list("acme"), list("bravo"), list("empty")
	if len(la) != 1 || len(lb) != 1 || len(lc) != 0 {
		t.Fatalf("runners listed: A %d, B %d, control %d", len(la), len(lb), len(lc))
	}
	if la[0].ID == lb[0].ID || la[0].Name != "acme" || lb[0].Name != "bravo" {
		t.Errorf("the lists: A %+v B %+v", la[0], lb[0])
	}
	body := e.mustAs(t, "bravo", "GET", "/api/v1/runners", "")
	if strings.Contains(body, la[0].ID) || strings.Contains(body, "acme") {
		t.Errorf("B's list names A's runner: %s", body)
	}
	if body := e.mustAs(t, "empty", "GET", "/api/v1/runners", ""); strings.TrimSpace(body) != "[]" {
		t.Errorf("the control's list: %s", body)
	}
}
