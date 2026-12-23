package pipelines

import (
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
)

// A run of a pull request takes the inputs' defaults only: no variable is read and no value of a start is taken, so what a
// pull request proposes is run with nothing of the Organization's.
func TestARunOfAPullRequestTakesTheDefaultsOnly(t *testing.T) {
	region, needed := "eu", definition.Input{Name: "token", Type: "string", From: "token", Required: true}
	def := &definition.Definition{Inputs: []definition.Input{{Name: "region", Type: "string", From: "region", Default: &region}, needed}}
	values, problems, err := (&Flights{}).resolveInputs(t.Context(), nil, uuid.Nil, []byte(`{"region":"us","token":"x"}`), def, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(values) != 1 || values[0].Value != region || values[0].Source != definition.FromDefault {
		t.Errorf("values %+v, want the default of region alone", values)
	}
	if len(problems) != 1 || problems[0].Path != "inputs.token" {
		t.Errorf("problems %+v, want the required input with no default refused", problems)
	}
}
