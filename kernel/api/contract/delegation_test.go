package contract_test

import (
	"os"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// Every decision and every destructive operation of the product says whether a delegation may stand in for the person it asks: a new one
// that says nothing fails here.
func TestEveryDecisionSaysWhetherADelegationMayStandInForIt(t *testing.T) {
	data, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := contract.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	for _, op := range doc.Operations() {
		if op.Safety != contract.SafetyDecision && op.Safety != contract.SafetyDestructive {
			continue
		}
		asked++
		if op.Delegation == nil {
			t.Errorf("%s says nothing of delegations: x-launchway-delegation: {area: ...} or {person: the reason}", op.ID)
		}
	}
	if asked == 0 {
		t.Fatal("no decision was found: the test reads the wrong document")
	}
}
