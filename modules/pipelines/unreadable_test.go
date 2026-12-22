package pipelines_test

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// A step whose checkout cannot read the repository says so on the Flight, where an operator looks.
func TestAStepThatCannotReadTheRepositorySaysSoOnTheFlight(t *testing.T) {
	for code, want := range map[string]string{
		pipelines.CodeAccessRefused: "the Git server refused the credential",
		pipelines.CodeUnreachable:   "the Git server could not be reached",
	} {
		t.Run(code, func(t *testing.T) {
			w := newFlightWorld(t)
			f := w.planFlight(t, "p", "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n")
			h := w.take(t)
			w.mustEnd(t, h, failResult(h, code))
			got := w.flightOf(t, f.ID)
			if len(got.Problems) != 1 || string(got.Problems[0].Code) != code || !strings.Contains(got.Problems[0].Message, want) {
				t.Errorf("the problems of the Flight: %+v", got.Problems)
			}
		})
	}
}
