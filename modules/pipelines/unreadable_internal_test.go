package pipelines

import (
	"strconv"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
)

// A Flight holds at most one hundred problems, each once, the first ones.
func TestProblemsAreAddedOnceAndTheFirstOneHundredAreKept(t *testing.T) {
	said := func(from, to int) []definition.Problem {
		var out []definition.Problem
		for i := from; i < to; i++ {
			out = append(out, definition.Problem{Severity: definition.SeverityWarning, Code: codeLogNotKept, Message: strconv.Itoa(i)})
		}
		return out
	}
	held := addProblems(addProblems(nil, said(0, 60)), said(30, 150))
	if len(held) != maxFlightProblems || held[0].Message != "0" || held[60].Message != "60" || held[99].Message != "99" {
		t.Errorf("%d problems: %+v", len(held), held)
	}
}
