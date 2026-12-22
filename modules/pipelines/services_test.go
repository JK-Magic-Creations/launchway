package pipelines_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
)

const withDatabase = `checkout: false
defaults: {image: 'registry.example/tool:1'}
containers:
  db: {service: true, image: 'registry.example/postgres:17', env: {POSTGRES_PASSWORD: test}, ready: {tcp: 5432}, memory: 1Gi}
  queue: {service: true, image: 'registry.example/queue:1'}
steps:
  a: {run: make, services: [db], resources: {memory: 4Gi}}
`

// A Station is given the services a step starts, and no other, with the size it asks for.
func TestAStationIsGivenTheServicesAndTheSizeOfItsStep(t *testing.T) {
	w := newFlightWorld(t)
	w.planFlight(t, "payments", withDatabase)
	got := w.take(t).work
	if len(got.Services) != 1 || got.Services[0].Name != "db" || got.Services[0].Image.Ref != "registry.example/postgres:17" || got.Services[0].MemoryBytes != 1<<30 ||
		got.Services[0].Env["POSTGRES_PASSWORD"] != "test" || got.Services[0].Ready == nil || got.Services[0].Ready.Port != 5432 {
		t.Errorf("services %+v", got.Services)
	}
	if got.Resources == nil || got.Resources.MemoryBytes != 4<<30 || got.Resources.MemoryLimitBytes != 4<<30 {
		t.Errorf("resources %+v", got.Resources)
	}
}

// A Station that does not say it runs what a step needs would leave it out without a word: it is given commands that say so and fail,
// with nothing of the step's own. One that says so, and any Station for a step that needs neither, is given the step.
func TestAnOlderStationIsNotGivenAStepWithoutItsServices(t *testing.T) {
	services := []pipelines.NamedService{{Name: "db"}}
	resources := &definition.Resources{CPUMillis: 1000}
	for name, c := range map[string]struct {
		services  []pipelines.NamedService
		resources *definition.Resources
		runs      []string
		missing   string
	}{
		"needs nothing":              {nil, nil, nil, ""},
		"runs all it needs":          {services, resources, []string{"services", "resources"}, ""},
		"says nothing":               {services, resources, []string{""}, "services and resources"},
		"lacks services":             {services, resources, []string{"resources"}, "services"},
		"lacks resources":            {services, resources, []string{"services"}, "resources"},
		"lacks what is not needed":   {services, nil, []string{"services"}, ""},
		"another word is not enough": {services, nil, []string{"service"}, "services"},
	} {
		w := pipelines.StepWork{Step: "a", Attempt: 2, Run: "deploy", CloneToken: "t", Services: c.services, Resources: c.resources, Env: map[string]string{"A": "1"}, SecretRefs: []string{"x"}}
		got := w.For(c.runs)
		if c.missing == "" {
			if got.Run != "deploy" || len(got.Services) != len(c.services) {
				t.Errorf("%s: %+v", name, got)
			}
			continue
		}
		if !strings.Contains(got.Run, "cannot give the step its "+c.missing+". Update the Station") || !strings.HasSuffix(got.Run, "\nexit 1") {
			t.Errorf("%s: it runs %q", name, got.Run)
		}
		if got.Step != "a" || got.Attempt != 2 || got.CloneToken != "" || got.Env != nil || got.Services != nil || got.Resources != nil || slices.Contains(got.SecretRefs, "x") || got.Checkout.Enabled {
			t.Errorf("%s: something of the step is left: %+v", name, got)
		}
	}
}
