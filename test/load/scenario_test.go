package load

import (
	"strings"
	"testing"
)

func TestPresetsAreValid(t *testing.T) {
	for name, s := range Presets() {
		if s.Name != name {
			t.Errorf("%s is named %s", name, s.Name)
		}
		if err := s.Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidateRefusesNonsense(t *testing.T) {
	b := Presets()["burst"]
	b.Runs = 0
	if b.Validate() == nil {
		t.Error("a burst of no runs")
	}
	b = Presets()["steady"]
	b.Rate = 0
	if b.Validate() == nil {
		t.Error("steady with no rate")
	}
	b = Presets()["idle-stations"]
	b.Stations = 0
	if b.Validate() == nil {
		t.Error("no stations")
	}
}

func TestPipelineChainsTheSteps(t *testing.T) {
	p := Scenario{Steps: 3}.Pipeline()
	if strings.Count(p, "image:") != 3 || !strings.Contains(p, "needs: step2") || strings.Contains(p, "needs: step3") || strings.Contains(p, "needs: step0") {
		t.Fatalf("%s", p)
	}
}
