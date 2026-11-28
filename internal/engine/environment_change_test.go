package engine

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/change"
)

func envNamed(name string, f func(*Environment)) []Environment {
	e := Environment{Name: name, Target: "t", Projects: []string{"*"}}
	if f != nil {
		f(&e)
	}
	return []Environment{e}
}

func TestEnvironmentTierAndChangeDefaults(t *testing.T) {
	m, err := checkEnvironments(append(envNamed("production", nil), envNamed("staging", nil)...))
	if err != nil {
		t.Fatal(err)
	}
	prod, stg := m["production"], m["staging"]
	if prod.tier() != change.TierProduction || prod.changeSetting() != change.ModeRequired {
		t.Errorf("production: %s %s", prod.tier(), prod.changeSetting())
	}
	if stg.tier() != change.TierStaging || stg.changeSetting() != change.ModeNone {
		t.Errorf("staging: %s %s", stg.tier(), stg.changeSetting())
	}
	if prod.changeMode(true) != change.ModeRequired {
		t.Errorf("a Project in card-data scope must be required in production, got %s", prod.changeMode(true))
	}
	if stg.changeMode(true) != change.ModeNone {
		t.Errorf("only the production tier is forced, got %s", stg.changeMode(true))
	}
}

func TestEnvironmentChangeSettingsAreChecked(t *testing.T) {
	for want, f := range map[string]func(*Environment){
		"tier":      func(e *Environment) { e.Tier = "moon" },
		"change":    func(e *Environment) { e.Change = "sometimes" },
		"window":    func(e *Environment) { e.Window = &change.Window{From: "noonish"} },
		"time zone": func(e *Environment) { e.Window = &change.Window{Zone: "Mars/Base"} },
	} {
		_, err := checkEnvironments(envNamed("x", f))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if _, err := checkEnvironments(envNamed("x", func(e *Environment) {
		e.Tier, e.Change, e.Window = change.TierStaging, change.ModeRequired, &change.Window{Days: []string{"mon"}, From: "09:00", To: "17:00", Zone: "UTC"}
	})); err != nil {
		t.Fatal(err)
	}
}
